package httpserver

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/pflege-de-labs/teamster/internal/authz"
	"github.com/pflege-de-labs/teamster/internal/models"
	"github.com/pflege-de-labs/teamster/internal/store"
)

const sessionCookie = "teamster_session"

// returnCookie remembers the page a signed-out visitor asked for, so that sign-in lands there.
const returnCookie = "teamster_return"

func newToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// errUserDisabled refuses a sign-in an admin has switched off (ADR 0072).
var errUserDisabled = errors.New("this account is disabled in Teamster")

// startSession returns the session id it generated, alongside the error:
// handleAuthCallback needs it to key the broker_tokens row it persists right
// after, and the id did not exist before this call to hand in.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, subject, name, source string, roles []authz.Role, identity models.Identity) (string, error) {
	ctx := r.Context()
	// The local login is the way back in, so it cannot be disabled.
	if source != sourceLocal {
		if user, err := s.store.GetUser(ctx, subject); err == nil && user.Disabled() {
			return "", errUserDisabled
		} else if err != nil && !isNotFound(err) {
			return "", err
		}
	}

	id, err := newToken()
	if err != nil {
		return "", err
	}

	now := time.Now().UTC()
	if err := s.store.CreateSession(ctx, models.Session{
		ID: id, Subject: subject, Name: name, Source: source, Roles: authz.Encode(roles), Identity: identity,
		CreatedAt: now, ExpiresAt: now.Add(s.sessionTTL()),
	}); err != nil {
		return "", err
	}
	// Best effort: the session is valid either way; the registry catches up next time.
	if err := s.store.RecordSignIn(ctx, models.User{
		Subject: subject, Source: source, Name: name, Email: identity.Email, ObjectID: identity.ObjectID,
		Roles: roleNames(roles), IdPGroups: identity.Groups, LastSeen: now,
	}); err != nil {
		logError(ctx, "record sign-in", err)
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    id,
		Path:     "/",
		HttpOnly: true,
		Secure:   isTLS(r),
		SameSite: http.SameSiteLaxMode,
		Expires:  now.Add(s.sessionTTL()),
	})
	return id, nil
}

// sourceLocal is the local login's session source.
const sourceLocal = "local"

func roleNames(roles []authz.Role) []string {
	names := make([]string, 0, len(roles))
	for _, role := range roles {
		names = append(names, string(role))
	}
	return names
}

func (s *Server) sessionTTL() time.Duration {
	if s.cfg.Auth.SessionTTL > 0 {
		return s.cfg.Auth.SessionTTL
	}
	return 12 * time.Hour
}

// isTLS decides whether the cookie may be marked Secure. A deployment behind a
// terminating proxy only knows from the forwarded header.
func isTLS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (s *Server) currentSession(r *http.Request) (models.Session, bool) {
	ctx := r.Context()
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || cookie.Value == "" {
		return models.Session{}, false
	}

	session, err := s.store.GetSession(ctx, cookie.Value)
	if err != nil {
		return models.Session{}, false
	}
	return session, true
}

func (s *Server) endSession(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if cookie, err := r.Cookie(sessionCookie); err == nil && cookie.Value != "" {
		if err := s.store.DeleteSession(ctx, cookie.Value); err != nil && !isNotFound(err) {
			logError(ctx, "delete session", err)
		}
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   isTLS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func urlQueryEscape(value string) string {
	return url.QueryEscape(value)
}

func isNotFound(err error) bool {
	return errors.Is(err, store.ErrNotFound)
}

// requireSession protects the browser-facing admin pages. The JSON API keeps
// basic auth, because automation cannot complete an authorization code flow.
func (s *Server) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if session, ok := s.currentSession(r); ok {
			next.ServeHTTP(w, r.WithContext(withPrincipal(r.Context(), session.Subject, session.Name, models.ViaSession, rolesOf(session), session.Identity.Groups)))
			return
		}
		// Only a page load: an icon or script fetched without a session would overwrite the page.
		if dest := r.Header.Get("Sec-Fetch-Dest"); r.Method == http.MethodGet && (dest == "" || dest == "document") {
			setReturnCookie(w, r, url.QueryEscape(r.URL.RequestURI()), int(loginFlowTTL.Seconds()))
		}
		http.Redirect(w, r, "/admin/login", http.StatusFound)
	})
}

// afterSignIn is where a new session lands: the page remembered by requireSession, or /admin.
func afterSignIn(w http.ResponseWriter, r *http.Request) string {
	cookie, err := r.Cookie(returnCookie)
	if err != nil {
		return "/admin"
	}
	setReturnCookie(w, r, "", -1)
	if target, ok := localPath(cookie.Value); ok {
		return target
	}
	return "/admin"
}

// localPath unescapes a remembered page and accepts it only as a path on this server, never another host.
func localPath(escaped string) (string, bool) {
	target, err := url.QueryUnescape(escaped)
	// Browsers read "//host" and "/\host" as another host.
	if err != nil || !strings.HasPrefix(target, "/") || (len(target) > 1 && (target[1] == '/' || target[1] == '\\')) {
		return "", false
	}
	// Browsers also drop tabs and newlines and read any backslash as a slash, so "/\t/host" leaves too.
	if strings.ContainsFunc(target, func(c rune) bool { return c == '\\' || c < 0x20 || c == 0x7f }) {
		return "", false
	}
	return target, true
}

func setReturnCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     returnCookie,
		Value:    value,
		Path:     "/admin",
		HttpOnly: true,
		Secure:   isTLS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
}

// claimValues walks a dotted path such as realm_access.roles, because Keycloak
// nests role claims rather than exposing them at the top level.
func claimValues(claims map[string]any, path string) []string {
	var current any = claims
	for _, segment := range strings.Split(path, ".") {
		nested, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		current, ok = nested[segment]
		if !ok {
			return nil
		}
	}

	switch value := current.(type) {
	case string:
		return []string{value}
	case []string:
		return value
	case []any:
		out := make([]string, 0, len(value))
		for _, item := range value {
			if text, ok := item.(string); ok {
				out = append(out, text)
			}
		}
		return out
	default:
		return nil
	}
}

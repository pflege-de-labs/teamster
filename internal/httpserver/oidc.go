package httpserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/pflege-de-labs/teamster/internal/authz"
	"github.com/pflege-de-labs/teamster/internal/logging"
	"github.com/pflege-de-labs/teamster/internal/models"
)

const (
	loginFlowTTL      = 10 * time.Minute
	maxDiscoveryBytes = 1 << 20
)

var discoveryClient = &http.Client{Timeout: 15 * time.Second}

// oidcProvider is discovered lazily so an unreachable identity provider delays
// a login rather than preventing the service from starting.
//
// issuer is cached alongside the provider rather than read back out of it:
// oidc.Provider retains the discovery document's raw claims only when built by
// its own NewProvider(ctx, issuer), and this package instead builds one from a
// ProviderConfig it fetched itself (see fetchProviderConfig, needed because a
// provider is free to publish the document anywhere, not only at
// {issuer}/.well-known/openid-configuration) -- so Provider.Claims has
// nothing to read. broker.go's entraTokenFor is the one caller that needs the
// issuer rather than just the provider.
type oidcProvider struct {
	mu       sync.Mutex
	provider *oidc.Provider
	issuer   string
}

func (s *Server) oidcEnabled() bool {
	return s.cfg.Auth.OIDCDiscoveryURL != ""
}

func (s *Server) discover(ctx context.Context) (*oidc.Provider, error) {
	s.oidc.mu.Lock()
	defer s.oidc.mu.Unlock()

	if s.oidc.provider != nil {
		return s.oidc.provider, nil
	}

	config, err := fetchProviderConfig(ctx, s.cfg.Auth.OIDCDiscoveryURL)
	if err != nil {
		return nil, err
	}

	// The issuer comes from the document rather than from configuration, and id
	// tokens are then verified against it.
	provider := config.NewProvider(ctx)
	s.oidc.provider = provider
	s.oidc.issuer = config.IssuerURL
	return provider, nil
}

// discoveredIssuer returns the issuer discover cached alongside the provider.
// It takes the lock again rather than trusting the caller's own call to
// discover to have made the write visible: the two may run on different
// goroutines.
func (s *Server) discoveredIssuer() string {
	s.oidc.mu.Lock()
	defer s.oidc.mu.Unlock()
	return s.oidc.issuer
}

// fetchProviderConfig reads the document the operator pointed at, rather than
// deriving its location from an issuer, because a provider is free to publish
// it anywhere.
func fetchProviderConfig(ctx context.Context, discoveryURL string) (*oidc.ProviderConfig, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discoveryURL, nil)
	if err != nil {
		return nil, fmt.Errorf("discovery request: %w", err)
	}

	resp, err := discoveryClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", discoveryURL, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("fetch %s: %s", discoveryURL, resp.Status)
	}

	var config oidc.ProviderConfig
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxDiscoveryBytes)).Decode(&config); err != nil {
		return nil, fmt.Errorf("decode %s: %w", discoveryURL, err)
	}

	// Ordered, so a document missing several fields always names the same one.
	required := []struct {
		name  string
		value string
	}{
		{"issuer", config.IssuerURL},
		{"authorization_endpoint", config.AuthURL},
		{"token_endpoint", config.TokenURL},
		{"jwks_uri", config.JWKSURL},
	}
	for _, field := range required {
		if field.value == "" {
			return nil, fmt.Errorf("%s advertises no %s", discoveryURL, field.name)
		}
	}
	return &config, nil
}

func (s *Server) oauthConfig(provider *oidc.Provider) oauth2.Config {
	scopes := append([]string{oidc.ScopeOpenID}, s.cfg.Auth.OIDCScopes...)
	return oauth2.Config{
		ClientID:     s.cfg.Auth.OIDCClientID,
		ClientSecret: s.cfg.Auth.OIDCClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  s.cfg.Auth.OIDCRedirectURL,
		Scopes:       scopes,
	}
}

func (s *Server) handleAuthStart(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !s.oidcEnabled() {
		http.Redirect(w, r, "/admin/login?error=no+identity+provider+configured", http.StatusFound)
		return
	}

	provider, err := s.discover(ctx)
	if err != nil {
		logError(ctx, "oidc discovery", err)
		http.Redirect(w, r, "/admin/login?error=identity+provider+unreachable", http.StatusFound)
		return
	}

	state, err := newToken()
	if err != nil {
		http.Redirect(w, r, "/admin/login?error=could+not+start+login", http.StatusFound)
		return
	}
	nonce, err := newToken()
	if err != nil {
		http.Redirect(w, r, "/admin/login?error=could+not+start+login", http.StatusFound)
		return
	}
	verifier := oauth2.GenerateVerifier()

	if err := s.store.CreateLoginFlow(ctx, models.LoginFlow{
		State: state, Verifier: verifier, Nonce: nonce,
		ExpiresAt: time.Now().UTC().Add(loginFlowTTL),
	}); err != nil {
		logError(ctx, "store login flow", err)
		http.Redirect(w, r, "/admin/login?error=could+not+start+login", http.StatusFound)
		return
	}

	config := s.oauthConfig(provider)
	http.Redirect(w, r, config.AuthCodeURL(state,
		oidc.Nonce(nonce),
		oauth2.S256ChallengeOption(verifier),
	), http.StatusFound)
}

func (s *Server) handleAuthCallback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !s.oidcEnabled() {
		http.NotFound(w, r)
		return
	}

	if authErr := r.URL.Query().Get("error"); authErr != "" {
		loginFailed(w, r, providerError(authErr, r.URL.Query().Get("error_description")))
		return
	}

	// The flow is redeemed here, so a replayed callback finds nothing.
	flow, err := s.store.TakeLoginFlow(ctx, r.URL.Query().Get("state"))
	if err != nil {
		loginFailed(w, r, "this login did not start here, or it expired")
		return
	}

	provider, err := s.discover(ctx)
	if err != nil {
		logError(ctx, "oidc discovery", err)
		loginFailed(w, r, "identity provider unreachable")
		return
	}

	config := s.oauthConfig(provider)
	token, err := config.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(flow.Verifier))
	if err != nil {
		logError(ctx, "oidc exchange", err)
		loginFailed(w, r, "the identity provider rejected the login")
		return
	}

	subject, name, roles, identity, err := s.verifyIDToken(ctx, provider, token, flow.Nonce)
	if err != nil {
		logError(ctx, "oidc verify", err)
		loginFailed(w, r, "the identity provider's answer could not be verified")
		return
	}

	sessionID, err := s.startSession(w, r, subject, name, "oidc", roles, identity)
	if errors.Is(err, errUserDisabled) {
		logging.FromContext(ctx).Warn("sign-in refused: user disabled", "subject", subject)
		loginFailed(w, r, errUserDisabled.Error())
		return
	}
	if err != nil {
		logError(ctx, "start session", err)
		loginFailed(w, r, "could not start a session")
		return
	}

	// Best-effort as well: the chat can be found again from the
	// notifications page (ADR 0065).
	if s.managedChats() {
		session := models.Session{Subject: subject, Name: name, Source: "oidc", Identity: identity}
		if _, _, err := s.bindOwnChat(ctx, session, false); err != nil {
			logError(ctx, "bind own chat", err)
		}
	}

	// Best-effort: the broker token is what makes "my Teams" work, not what
	// makes login work. A failure here must not cost somebody who logged in
	// correctly their session, so it is logged and the login still succeeds --
	// the admin simply sees the delegated picker unavailable until the next
	// login, or the next time the button is used, refreshes it.
	if s.cfg.Auth.Broker.Enabled {
		if err := s.storeBrokerToken(ctx, sessionID, token); err != nil {
			logError(ctx, "store broker token", err)
		}
	}

	http.Redirect(w, r, afterSignIn(w, r), http.StatusFound)
}

func (s *Server) verifyIDToken(ctx context.Context, provider *oidc.Provider, token *oauth2.Token, nonce string) (string, string, []authz.Role, models.Identity, error) {
	raw, ok := token.Extra("id_token").(string)
	if !ok {
		return "", "", nil, models.Identity{}, errors.New("the identity provider returned no id token")
	}

	idToken, err := provider.Verifier(&oidc.Config{ClientID: s.cfg.Auth.OIDCClientID}).Verify(ctx, raw)
	if err != nil {
		return "", "", nil, models.Identity{}, fmt.Errorf("id token rejected: %w", err)
	}
	if idToken.Nonce != nonce {
		return "", "", nil, models.Identity{}, errors.New("id token nonce does not match this login")
	}

	var claims map[string]any
	if err := idToken.Claims(&claims); err != nil {
		return "", "", nil, models.Identity{}, fmt.Errorf("read claims: %w", err)
	}

	// Whether the claim names a role decides what this user may do, not whether
	// they may sign in: a user with no role signs in and is told so, which is a
	// better answer than a login that fails for reasons they cannot see.
	lookup := newClaimLookup(ctx, provider, token, claims)
	values, source := lookup.find(s.cfg.Auth.Claim)
	identity := models.Identity{
		Issuer:      idToken.Issuer,
		Scopes:      s.grantedScopes(token),
		ClaimValues: values,
		ClaimSource: source,
	}
	var oids []string
	if s.cfg.Auth.ObjectIDClaim != "" {
		oids, _ = lookup.find(s.cfg.Auth.ObjectIDClaim)
	}
	applySignInClaims(&identity, claims, oids)
	if s.cfg.Auth.GroupsClaim != "" {
		identity.Groups, identity.GroupsSource = lookup.find(s.cfg.Auth.GroupsClaim)
	}

	name, _ := claims["preferred_username"].(string)
	if name == "" {
		name, _ = claims["name"].(string)
	}
	return idToken.Subject, name, s.rolesFor(values), identity, nil
}

// grantedScopes are what the token response says was granted, which a provider
// may narrow from what was asked; it may also leave the field out when the two
// are the same (RFC 6749 section 5.1).
func (s *Server) grantedScopes(token *oauth2.Token) []string {
	if granted, ok := token.Extra("scope").(string); ok && granted != "" {
		return strings.Fields(granted)
	}
	return append([]string{oidc.ScopeOpenID}, s.cfg.Auth.OIDCScopes...)
}

// rolesFor maps the claim onto roles by name — a provider role called "editor"
// is the editor role here, and one this build has never heard of is handed to
// the policies unchanged — falling back to the configured default.
func (s *Server) rolesFor(values []string) []authz.Role {
	return authz.RolesFor(values, authz.Role(s.cfg.Auth.DefaultRole))
}

// membership looks for the configured role claim; see claimLookup.
func (s *Server) membership(ctx context.Context, provider *oidc.Provider, token *oauth2.Token, claims map[string]any) ([]string, string) {
	return newClaimLookup(ctx, provider, token, claims).find(s.cfg.Auth.Claim)
}

// A claimLookup looks for a claim in the id token, then in userinfo, then in
// the access token. Keycloak's role mappers add roles to the access token by
// default and leave the id token without them, so an id-token-only lookup
// rejects a correctly configured realm. Userinfo is fetched at most once, however
// many claims are looked up.
type claimLookup struct {
	ctx      context.Context
	provider *oidc.Provider
	token    *oauth2.Token
	idToken  map[string]any

	userInfo        map[string]any
	userInfoFetched bool
}

func newClaimLookup(ctx context.Context, provider *oidc.Provider, token *oauth2.Token, idToken map[string]any) *claimLookup {
	return &claimLookup{ctx: ctx, provider: provider, token: token, idToken: idToken}
}

func (l *claimLookup) find(path string) ([]string, string) {
	if values := claimValues(l.idToken, path); len(values) > 0 {
		return values, "the id token"
	}
	if values := claimValues(l.userInfoClaims(), path); len(values) > 0 {
		return values, "userinfo"
	}
	if values := claimValues(accessTokenClaims(l.token.AccessToken), path); len(values) > 0 {
		return values, "the access token"
	}
	return nil, ""
}

func (l *claimLookup) userInfoClaims() map[string]any {
	if l.userInfoFetched {
		return l.userInfo
	}
	l.userInfoFetched = true

	info, err := l.provider.UserInfo(l.ctx, oauth2.StaticTokenSource(l.token))
	if err != nil {
		logError(l.ctx, "userinfo", err)
		return nil
	}
	if err := info.Claims(&l.userInfo); err != nil {
		logError(l.ctx, "userinfo claims", err)
	}
	return l.userInfo
}

// accessTokenClaims reads the payload without verifying it. The token came
// straight from the token endpoint over TLS alongside an id token that was
// verified, and it is only ever read to look up membership.
func accessTokenClaims(accessToken string) map[string]any {
	parts := strings.Split(accessToken, ".")
	if len(parts) != 3 {
		return nil
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil
	}

	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil
	}
	return claims
}

// providerError keeps the description the provider sent. The code alone reads
// as "access_denied" for anything from a declined consent to a broken upstream
// federation, and the description is what distinguishes them.
func providerError(code, description string) string {
	if description == "" {
		return code
	}
	return code + ": " + description
}

func loginFailed(w http.ResponseWriter, r *http.Request, message string) {
	http.Redirect(w, r, "/admin/login?error="+urlQueryEscape(message), http.StatusFound)
}

// applySignInClaims copies what finds a user's own Teams chat from the id token
// claims (ADR 0065). oids is the object-id claim wherever it was found.
func applySignInClaims(identity *models.Identity, claims map[string]any, oids []string) {
	identity.Email, _ = claims["email"].(string)
	identity.EmailVerified, _ = claims["email_verified"].(bool)
	identity.Username, _ = claims["preferred_username"].(string)
	if len(oids) > 0 {
		identity.ObjectID = oids[0]
	}
}

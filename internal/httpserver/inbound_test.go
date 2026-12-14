package httpserver

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	standardwebhooks "github.com/standard-webhooks/standard-webhooks/libraries/go"

	"github.com/pflege-de-labs/teamster/internal/config"
	"github.com/pflege-de-labs/teamster/internal/models"
)

const (
	inboundName   = "anthropic-test"
	inboundSecret = "whsec_c2VjcmV0Cg=="
	inboundPath   = "/webhook/universal/" + inboundName
	inboundBody   = `{"type":"message.created"}`
	// inboundJq keys on the delivery id, as an Anthropic plugin would.
	inboundJq = `{key: .headers["webhook-id"], title: .body.type}`
)

type inboundFixture struct {
	st      *fakeStore
	msg     *fakeMessenger
	handler http.Handler
}

// inboundServer serves ep, and its events reach a channel only through the
// teamster_inbound label: there is no default route.
func inboundServer(t *testing.T, ep models.UniversalEndpoint, secretKey string, selector map[string]string) inboundFixture {
	t.Helper()

	st := seededStore()
	delete(st.routes, "route")
	st.destinations["in"] = models.Destination{ID: "in", TeamID: "team", ChannelID: "inbound-channel"}
	sel := map[string]string{models.InboundLabel: inboundName, models.SourceLabel: models.SourceUniversal}
	for k, v := range selector {
		sel[k] = v
	}
	st.routes["in"] = models.Route{ID: "in", Name: "in", DestinationID: "in", TemplateID: "tmpl", LabelSelector: sel}
	st.endpoints[ep.ID] = ep

	msg := &fakeMessenger{}
	cfg := config.Config{
		Server: config.ServerConfig{Addr: ":0"},
		Webhook: config.WebhookConfig{
			Token: "token", SecretKey: secretKey,
			TransformTimeout: time.Second, MaxTransformOutputs: 20,
		},
		Admin: config.AdminConfig{Username: "admin", Password: "pass"},
	}
	return inboundFixture{st: st, msg: msg, handler: mustServer(t, cfg, st, msg).Handler}
}

func signedEndpoint(t *testing.T, transform string) models.UniversalEndpoint {
	t.Helper()

	sealed, err := secretsServer(t, validSecretKey()).sealSecrets("ep-1", map[string][]string{"signing_secret": {inboundSecret}})
	if err != nil {
		t.Fatalf("sealSecrets: %v", err)
	}
	return models.UniversalEndpoint{
		ID: "ep-1", Name: inboundName, Enabled: true, Transform: transform,
		Verifier: models.VerifierSpec{Type: "standard-webhooks"}, Secrets: sealed, CreatedBy: "admin",
	}
}

// signedRequest signs body exactly as sent, under secret.
func signedRequest(t *testing.T, path, secret, id, body string) *http.Request {
	t.Helper()

	wh, err := standardwebhooks.NewWebhook(secret)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	sig, err := wh.Sign(id, now, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("webhook-id", id)
	req.Header.Set("webhook-timestamp", strconv.FormatInt(now.Unix(), 10))
	req.Header.Set("webhook-signature", sig)
	return req
}

func serve(handler http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func (f inboundFixture) posts() []postCall {
	f.msg.mu.Lock()
	defer f.msg.mu.Unlock()
	return append([]postCall(nil), f.msg.posts...)
}

func TestInboundDeliversASignedEvent(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body string
	}{
		{"compact", inboundBody},
		// The signature covers these exact bytes, not a re-encoding of them.
		{"whitespace and key order", "{ \"id\" :  7,\n\t\"type\":\"message.created\"   }"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := inboundServer(t, signedEndpoint(t, inboundJq), validSecretKey(), nil)
			rec := serve(f.handler, signedRequest(t, inboundPath, inboundSecret, "msg_1", tt.body))
			if rec.Code != http.StatusOK {
				t.Fatalf("POST = %d, want 200 (%s)", rec.Code, rec.Body.String())
			}
			if posts := f.posts(); len(posts) != 1 || posts[0].channelID != "inbound-channel" {
				t.Fatalf("posts = %+v, want one to inbound-channel", posts)
			}
		})
	}
}

func TestInboundRefusals(t *testing.T) {
	t.Parallel()

	big := `{"pad":"` + strings.Repeat("x", 1<<20) + `"}`
	tests := []struct {
		name      string
		path      string
		secret    string
		body      string
		transform string
		secretKey string
		mod       func(*models.UniversalEndpoint)
		user      *models.User
		want      int
		wantBody  string
	}{
		{name: "unknown name", path: "/webhook/universal/nope", want: http.StatusNotFound, wantBody: "unknown endpoint"},
		{name: "invalid name", path: "/webhook/universal/Bad/x", want: http.StatusNotFound, wantBody: "unknown endpoint"},
		{name: "disabled", mod: func(e *models.UniversalEndpoint) { e.Enabled = false }, want: http.StatusNotFound, wantBody: "unknown endpoint"},
		{name: "bad signature", secret: "whsec_c2Vjb25kCg==", want: http.StatusUnauthorized, wantBody: "signature"},
		{
			name: "creator disabled", mod: func(e *models.UniversalEndpoint) { e.CreatedBy = "s-ed" },
			user: &models.User{Subject: "s-ed", Source: "oidc", Roles: []string{"editor"}, DisabledAt: time.Now()},
			want: http.StatusForbidden,
		},
		{
			name: "creator lost the right", mod: func(e *models.UniversalEndpoint) { e.CreatedBy = "s-ed" },
			user: &models.User{Subject: "s-ed", Source: "oidc", Roles: []string{"viewer"}},
			want: http.StatusForbidden,
		},
		{name: "body over 1 MiB", body: big, want: http.StatusRequestEntityTooLarge},
		{name: "not JSON", body: `{"type":`, want: http.StatusBadRequest, wantBody: "invalid JSON"},
		{name: "numeric label", transform: `{labels: {n: 1}}`, want: http.StatusUnprocessableEntity, wantBody: "labels"},
		{name: "unknown state", transform: `{state: "firing"}`, want: http.StatusUnprocessableEntity, wantBody: "unknown state"},
		{name: "no secret key", secretKey: "-", want: http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			transform := inboundJq
			if tt.transform != "" {
				transform = tt.transform
			}
			ep := signedEndpoint(t, transform)
			if tt.mod != nil {
				tt.mod(&ep)
			}
			key := validSecretKey()
			if tt.secretKey == "-" {
				key = ""
			}
			f := inboundServer(t, ep, key, nil)
			if tt.user != nil {
				f.st.users[tt.user.Subject] = *tt.user
			}
			path, secret, body := inboundPath, inboundSecret, inboundBody
			if tt.path != "" {
				path = tt.path
			}
			if tt.secret != "" {
				secret = tt.secret
			}
			if tt.body != "" {
				body = tt.body
			}

			rec := serve(f.handler, signedRequest(t, path, secret, "msg_1", body))
			if rec.Code != tt.want {
				t.Fatalf("POST = %d, want %d (%s)", rec.Code, tt.want, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), tt.wantBody) {
				t.Errorf("body = %s, want it to contain %q", rec.Body.String(), tt.wantBody)
			}
			if posts := f.posts(); len(posts) != 0 {
				t.Errorf("posts = %+v, want none", posts)
			}
		})
	}
}

// Unknown and disabled answer alike, so a caller cannot probe for names.
func TestInboundNotFoundIsUniform(t *testing.T) {
	t.Parallel()

	ep := signedEndpoint(t, inboundJq)
	ep.Enabled = false
	f := inboundServer(t, ep, validSecretKey(), nil)
	disabled := serve(f.handler, signedRequest(t, inboundPath, inboundSecret, "msg_1", inboundBody))
	unknown := serve(f.handler, signedRequest(t, "/webhook/universal/nope", inboundSecret, "msg_1", inboundBody))
	if disabled.Body.String() != unknown.Body.String() {
		t.Errorf("disabled = %q, unknown = %q, want the same body", disabled.Body.String(), unknown.Body.String())
	}
}

func TestInboundSenderCannotSetInboundLabel(t *testing.T) {
	t.Parallel()

	f := inboundServer(t, signedEndpoint(t, `{title: "x", labels: {teamster_inbound: "other"}}`), validSecretKey(), nil)
	rec := serve(f.handler, signedRequest(t, inboundPath, inboundSecret, "msg_1", inboundBody))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	if posts := f.posts(); len(posts) != 1 || posts[0].channelID != "inbound-channel" {
		t.Fatalf("posts = %+v, want one to inbound-channel", posts)
	}
}

// The label comes from the endpoint the request arrived at, never from a body.
func TestPlainUniversalCannotClaimAnEndpoint(t *testing.T) {
	t.Parallel()

	f := inboundServer(t, signedEndpoint(t, inboundJq), validSecretKey(), nil)
	body := `{"title":"x","endpoint":"anthropic-test","universal":{"endpoint":"anthropic-test"},"labels":{"teamster_inbound":"anthropic-test"}}`
	if rec := postWebhook(t, f.handler, "/webhook/universal", "token", body); rec.Code == http.StatusOK {
		t.Fatalf("POST = 200, want no route to match (%s)", rec.Body.String())
	}
	if posts := f.posts(); len(posts) != 0 {
		t.Errorf("posts = %+v, want none", posts)
	}
}

func TestInboundIgnoresEmptyOutput(t *testing.T) {
	t.Parallel()

	f := inboundServer(t, signedEndpoint(t, `empty`), validSecretKey(), nil)
	rec := serve(f.handler, signedRequest(t, inboundPath, inboundSecret, "msg_1", inboundBody))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ignored"`) {
		t.Fatalf("POST = %d %s, want 200 ignored", rec.Code, rec.Body.String())
	}
	if posts := f.posts(); len(posts) != 0 {
		t.Errorf("posts = %+v, want none", posts)
	}
}

func TestInboundDeduplicates(t *testing.T) {
	t.Parallel()

	f := inboundServer(t, signedEndpoint(t, inboundJq), validSecretKey(), nil)
	if rec := serve(f.handler, signedRequest(t, inboundPath, inboundSecret, "msg_1", inboundBody)); rec.Code != http.StatusOK {
		t.Fatalf("first POST = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	rec := serve(f.handler, signedRequest(t, inboundPath, inboundSecret, "msg_1", inboundBody))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"duplicate"`) {
		t.Fatalf("second POST = %d %s, want 200 duplicate", rec.Code, rec.Body.String())
	}
	if posts := f.posts(); len(posts) != 1 {
		t.Errorf("posts = %d, want 1", len(posts))
	}
}

// Some outputs already delivered, others new: the new ones go out, with the normal status.
func TestInboundPartlyDuplicate(t *testing.T) {
	t.Parallel()

	f := inboundServer(t, signedEndpoint(t, `{key: "a", title: "a"}, {key: "b", title: "b"}`), validSecretKey(), nil)
	f.st.deliveries["ep-1/"+inboundName+":a"] = fakeDelivery{done: true, receivedAt: time.Now()}
	rec := serve(f.handler, signedRequest(t, inboundPath, inboundSecret, "msg_1", inboundBody))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok"`) {
		t.Fatalf("POST = %d %s, want 200 ok", rec.Code, rec.Body.String())
	}
	if posts := f.posts(); len(posts) != 1 {
		t.Errorf("posts = %d, want 1", len(posts))
	}
}

// Open and closed outputs are not claimed: processEvent tracks their card, so a
// close or a retried open with the same key edits it instead of being a duplicate.
func TestInboundLifecycleIsNotDeduplicated(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		second      string
		wantUpdates int
		wantClosed  bool
	}{
		{name: "open then closed", second: `{"id":"K","state":"closed"}`, wantUpdates: 1, wantClosed: true},
		// A repeated open edits its card, as on /webhook/universal: no second card.
		{name: "open retried", second: `{"id":"K","state":"open"}`, wantUpdates: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := inboundServer(t, signedEndpoint(t, `{key: .body.id, state: .body.state, title: "x"}`), validSecretKey(), nil)
			if rec := serve(f.handler, signedRequest(t, inboundPath, inboundSecret, "msg_1", `{"id":"K","state":"open"}`)); rec.Code != http.StatusOK {
				t.Fatalf("open = %d, want 200 (%s)", rec.Code, rec.Body.String())
			}
			rec := serve(f.handler, signedRequest(t, inboundPath, inboundSecret, "msg_2", tt.second))
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok"`) {
				t.Fatalf("second = %d %s, want 200 ok", rec.Code, rec.Body.String())
			}
			f.msg.mu.Lock()
			posts, updates := len(f.msg.posts), len(f.msg.updates)
			f.msg.mu.Unlock()
			if posts != 1 || updates != tt.wantUpdates {
				t.Errorf("posts = %d, updates = %d, want 1 and %d", posts, updates, tt.wantUpdates)
			}
			if open := len(f.st.activeEvents) == 1; open == tt.wantClosed {
				t.Errorf("active events = %d, want closed %v", len(f.st.activeEvents), tt.wantClosed)
			}
			if len(f.st.deliveries) != 0 {
				t.Errorf("claims = %+v, want none", f.st.deliveries)
			}
		})
	}
}

func TestInboundReleasesClaimOnFailure(t *testing.T) {
	t.Parallel()

	f := inboundServer(t, signedEndpoint(t, inboundJq), validSecretKey(), nil)
	f.msg.postErr = errors.New("graph down")
	if rec := serve(f.handler, signedRequest(t, inboundPath, inboundSecret, "msg_1", inboundBody)); rec.Code != http.StatusBadGateway {
		t.Fatalf("first POST = %d, want 502 (%s)", rec.Code, rec.Body.String())
	}
	f.msg.mu.Lock()
	f.msg.postErr = nil
	f.msg.mu.Unlock()
	rec := serve(f.handler, signedRequest(t, inboundPath, inboundSecret, "msg_1", inboundBody))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok"`) {
		t.Fatalf("retry = %d %s, want 200 ok", rec.Code, rec.Body.String())
	}
	if posts := f.posts(); len(posts) != 2 {
		t.Errorf("post attempts = %d, want 2 (one failed, one delivered)", len(posts))
	}
	if d := f.st.deliveries["ep-1/"+inboundName+":msg_1"]; !d.done {
		t.Errorf("claim = %+v, want done", d)
	}
}

func TestInboundInFlight(t *testing.T) {
	t.Parallel()

	f := inboundServer(t, signedEndpoint(t, inboundJq), validSecretKey(), nil)
	f.st.deliveries["ep-1/"+inboundName+":msg_1"] = fakeDelivery{receivedAt: time.Now()}
	if rec := serve(f.handler, signedRequest(t, inboundPath, inboundSecret, "msg_1", inboundBody)); rec.Code != http.StatusConflict {
		t.Fatalf("POST = %d, want 409 (%s)", rec.Code, rec.Body.String())
	}
	if posts := f.posts(); len(posts) != 0 {
		t.Errorf("posts = %+v, want none", posts)
	}
}

func TestInboundStoreErrors(t *testing.T) {
	t.Parallel()

	for _, method := range []string{"GetUniversalEndpointByName", "ClaimInboundDelivery"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()

			f := inboundServer(t, signedEndpoint(t, inboundJq), validSecretKey(), nil)
			f.st.failOn = map[string]bool{method: true}
			if rec := serve(f.handler, signedRequest(t, inboundPath, inboundSecret, "msg_1", inboundBody)); rec.Code != http.StatusInternalServerError {
				t.Fatalf("POST = %d, want 500 (%s)", rec.Code, rec.Body.String())
			}
			if posts := f.posts(); len(posts) != 0 {
				t.Errorf("posts = %+v, want none", posts)
			}
		})
	}
}

// Neither a stored program that no longer compiles nor a sender that hung up is the sender's 422.
func TestInboundAnswersNoTransformError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		transform string
		cancel    bool
		want      int
	}{
		{name: "stored program does not compile", transform: `{`, want: http.StatusInternalServerError},
		// Nothing is written: the recorder keeps its default.
		{name: "sender went away", transform: `last(range(1e12))`, cancel: true, want: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := inboundServer(t, signedEndpoint(t, tt.transform), validSecretKey(), nil)
			req := signedRequest(t, inboundPath, inboundSecret, "msg_1", inboundBody)
			if tt.cancel {
				ctx, cancel := context.WithCancel(req.Context())
				cancel()
				req = req.WithContext(ctx)
			}
			rec := serve(f.handler, req)
			if rec.Code != tt.want || tt.cancel && rec.Body.Len() != 0 {
				t.Fatalf("POST = %d %q, want %d", rec.Code, rec.Body.String(), tt.want)
			}
			if posts := f.posts(); len(posts) != 0 {
				t.Errorf("posts = %+v, want none", posts)
			}
			if len(f.st.deliveries) != 0 {
				t.Errorf("claims = %+v, want none", f.st.deliveries)
			}
		})
	}
}

func TestInboundBearer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		scope []string
		want  int
	}{
		{"scoped to universal", []string{"universal"}, http.StatusOK},
		{"scoped to alertmanager", []string{"alertmanager"}, http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ep := models.UniversalEndpoint{
				ID: "ep-1", Name: inboundName, Enabled: true, Transform: `{title: .body.type}`,
				Verifier: models.VerifierSpec{Type: "bearer"}, CreatedBy: "s-other",
			}
			f := inboundServer(t, ep, validSecretKey(), nil)
			f.st.accessTokens["scoped"] = models.AccessToken{ID: "scoped", Name: "scoped", TokenHash: hashToken(scopedSecret), CreatedBy: "admin", Scope: tt.scope}
			f.st.authzGen = 1
			req := httptest.NewRequest(http.MethodPost, inboundPath, strings.NewReader(inboundBody))
			req.Header.Set("Authorization", "Bearer "+scopedSecret)

			if rec := serve(f.handler, req); rec.Code != tt.want {
				t.Fatalf("POST = %d, want %d (%s)", rec.Code, tt.want, rec.Body.String())
			}
		})
	}
}

// The route matches only if jq saw what it should, lower-cased, and none of the secrets.
func TestInboundHeadersReachJq(t *testing.T) {
	t.Parallel()

	transform := `{title: "x", labels: {
		id: .headers["webhook-id"],
		custom: .headers["x-custom"],
		auth: (.headers.authorization // "none"),
		cookie: (.headers.cookie // "none"),
		sig: (.headers["webhook-signature"] // "none"),
		token: (.headers["x-teamster-token"] // "none"),
		proxy: (.headers["proxy-authorization"] // "none")
	}}`
	f := inboundServer(t, signedEndpoint(t, transform), validSecretKey(), map[string]string{
		"id": "msg_1", "custom": "yes", "auth": "none", "cookie": "none", "sig": "none", "token": "none", "proxy": "none",
	})
	req := signedRequest(t, inboundPath, inboundSecret, "msg_1", inboundBody)
	req.Header.Set("X-Custom", "yes")
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set("Cookie", "session=secret")
	req.Header.Set("X-Teamster-Token", "secret")
	req.Header.Set("Proxy-Authorization", "Basic secret")

	rec := serve(f.handler, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	if posts := f.posts(); len(posts) != 1 {
		t.Errorf("posts = %d, want 1", len(posts))
	}
}

// A sender that hangs up mid-delivery still gets its event delivered once: the
// post and the claim run on a context the request cannot cancel.
func TestInboundDeliveryOutlivesTheSender(t *testing.T) {
	t.Parallel()

	f := inboundServer(t, signedEndpoint(t, inboundJq), validSecretKey(), nil)
	req := signedRequest(t, inboundPath, inboundSecret, "msg_1", inboundBody)
	ctx, cancel := context.WithCancel(req.Context())
	defer cancel()
	f.msg.cancelOnPost = cancel
	serve(f.handler, req.WithContext(ctx))

	f.msg.mu.Lock()
	f.msg.cancelOnPost = nil
	f.msg.mu.Unlock()
	rec := serve(f.handler, signedRequest(t, inboundPath, inboundSecret, "msg_1", inboundBody))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"duplicate"`) {
		t.Fatalf("retry = %d %s, want 200 duplicate", rec.Code, rec.Body.String())
	}
	if posts := f.posts(); len(posts) != 1 {
		t.Errorf("posts = %d, want 1", len(posts))
	}
}

// One destination refusing for good must not make the retry post again to the
// one that already has the message: the claim is finished, not released.
func TestInboundPartialDeliveryFinishesClaim(t *testing.T) {
	t.Parallel()

	f := inboundServer(t, signedEndpoint(t, inboundJq), validSecretKey(), nil)
	f.st.destinations["broken"] = models.Destination{ID: "broken", TeamID: "team", ChannelID: "broken-channel"}
	second := f.st.routes["in"]
	second.ID, second.Name, second.DestinationID = "in-2", "in-2", "broken"
	f.st.routes["in-2"] = second
	f.msg.postErr, f.msg.postErrFor = errors.New("channel gone"), "broken-channel"

	if rec := serve(f.handler, signedRequest(t, inboundPath, inboundSecret, "msg_1", inboundBody)); rec.Code != http.StatusBadGateway {
		t.Fatalf("first POST = %d, want 502 (%s)", rec.Code, rec.Body.String())
	}
	rec := serve(f.handler, signedRequest(t, inboundPath, inboundSecret, "msg_1", inboundBody))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"duplicate"`) {
		t.Fatalf("retry = %d %s, want 200 duplicate", rec.Code, rec.Body.String())
	}
	healthy := 0
	for _, p := range f.posts() {
		if p.channelID == "inbound-channel" {
			healthy++
		}
	}
	if healthy != 1 {
		t.Errorf("posts to the healthy channel = %d, want 1", healthy)
	}
}

// Keys are scoped to their endpoint: two senders that happen to pick the same
// key, or none, each get their own card in a shared channel, and a close on
// one leaves the other's card open.
func TestInboundKeysAreScopedToTheEndpoint(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		transform string
	}{
		{name: "program key", transform: `{key: .body.id, state: .body.state, title: "x"}`},
		{name: "derived key", transform: `{state: .body.state, title: "x"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := inboundServer(t, signedEndpoint(t, tt.transform), validSecretKey(), nil)
			sealed, err := secretsServer(t, validSecretKey()).sealSecrets("ep-2", map[string][]string{"signing_secret": {inboundSecret}})
			if err != nil {
				t.Fatalf("sealSecrets: %v", err)
			}
			f.st.endpoints["ep-2"] = models.UniversalEndpoint{
				ID: "ep-2", Name: "other-test", Enabled: true, Transform: tt.transform,
				Verifier: models.VerifierSpec{Type: "standard-webhooks"}, Secrets: sealed, CreatedBy: "admin",
			}
			// Same channel, so only the key can tell the two cards apart.
			f.st.routes["in-b"] = models.Route{ID: "in-b", Name: "in-b", DestinationID: "in", TemplateID: "tmpl", LabelSelector: map[string]string{
				models.InboundLabel: "other-test", models.SourceLabel: models.SourceUniversal,
			}}

			steps := []struct{ path, id, body string }{
				{inboundPath, "msg_1", `{"id":"K","state":"open"}`},
				{"/webhook/universal/other-test", "msg_2", `{"id":"K","state":"open"}`},
				{"/webhook/universal/other-test", "msg_3", `{"id":"K","state":"closed"}`},
			}
			for _, step := range steps {
				if rec := serve(f.handler, signedRequest(t, step.path, inboundSecret, step.id, step.body)); rec.Code != http.StatusOK {
					t.Fatalf("%s %s = %d, want 200 (%s)", step.path, step.body, rec.Code, rec.Body.String())
				}
			}
			f.msg.mu.Lock()
			posts, updates := len(f.msg.posts), len(f.msg.updates)
			f.msg.mu.Unlock()
			if posts != 2 || updates != 1 {
				t.Errorf("posts = %d, updates = %d, want two cards and the close editing one", posts, updates)
			}
			if len(f.st.activeEvents) != 1 {
				t.Errorf("active events = %+v, want the first endpoint's card still open", f.st.activeEvents)
			}
			for _, a := range f.st.activeEvents {
				if tt.name == "program key" && a.Key != inboundName+":K" {
					t.Errorf("open card key = %q, want %q", a.Key, inboundName+":K")
				}
			}
		})
	}
}

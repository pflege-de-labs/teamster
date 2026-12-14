package httpserver

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pflege-de-labs/teamster/internal/authz"
	"github.com/pflege-de-labs/teamster/internal/config"
	"github.com/pflege-de-labs/teamster/internal/models"
)

// apiSecret is the value every case below must keep out of every answer.
var apiSecret = "whsec_" + base64.StdEncoding.EncodeToString([]byte("teamster-endpoint-api-secret"))

func endpointAPIServer(t *testing.T, st *fakeStore, secretKey string) http.Handler {
	t.Helper()

	cfg := config.Config{
		Server: config.ServerConfig{Addr: ":0"},
		Webhook: config.WebhookConfig{
			Token: "token", SecretKey: secretKey,
			TransformTimeout: time.Second, MaxTransformOutputs: 20,
		},
		Admin: config.AdminConfig{Username: "admin", Password: "pass"},
	}
	return mustServer(t, cfg, st, &fakeMessenger{}).Handler
}

// endpointStore holds the caller's endpoint "mine" and someone else's "theirs".
func endpointStore(t *testing.T, role authz.Role) *fakeStore {
	t.Helper()

	st := sessionAs(seededStore(), role)
	sealed, err := secretsServer(t, validSecretKey()).sealSecrets("mine", map[string][]string{"signing_secret": {apiSecret}})
	if err != nil {
		t.Fatalf("sealSecrets: %v", err)
	}
	st.endpoints["mine"] = models.UniversalEndpoint{
		ID: "mine", Name: "mine", Enabled: true, Transform: `{key: "k", title: .body.type, labels: {kind: .headers["x-kind"]}}`,
		Verifier: models.VerifierSpec{Type: "standard-webhooks"}, Secrets: sealed, CreatedBy: "tester",
	}
	st.endpoints["theirs"] = models.UniversalEndpoint{
		ID: "theirs", Name: "theirs", Enabled: true, Transform: `.body`,
		Verifier: models.VerifierSpec{Type: "bearer"}, CreatedBy: "someone",
	}
	return st
}

func TestEndpointAPI(t *testing.T) {
	t.Parallel()

	signed := func(secrets string) string {
		return `{"name":"new-ep","transform":".body","verifier":{"type":"standard-webhooks"},"secrets":` + secrets + `}`
	}
	tests := []struct {
		name     string
		role     authz.Role // editor when empty
		noKey    bool       // webhook.secret-key unset
		failOn   []string
		method   string
		path     string
		body     string
		want     int
		wantBody string
		check    func(t *testing.T, st *fakeStore, body []byte)
	}{
		{
			name: "create", method: http.MethodPost, path: "/api/universal-endpoints",
			body: signed(`{"signing_secret":["` + apiSecret + `"]}`), want: http.StatusCreated,
			check: func(t *testing.T, st *fakeStore, body []byte) {
				var got endpointResponse
				if err := json.Unmarshal(body, &got); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if got.URL != "http://example.com/webhook/universal/new-ep" || !got.Enabled || got.CreatedBy != "tester" ||
					len(got.SecretNames) != 1 || got.SecretNames[0] != "signing_secret" {
					t.Errorf("created = %+v", got)
				}
				if st.endpoints[got.ID].Secrets == nil {
					t.Error("the secrets were not stored")
				}
			},
		},
		{
			name: "create a bearer endpoint without a secret key", noKey: true, method: http.MethodPost, path: "/api/universal-endpoints",
			body: `{"name":"plain","enabled":false,"transform":".body","verifier":{"type":"bearer"}}`, want: http.StatusCreated,
		},
		{name: "invalid name", method: http.MethodPost, path: "/api/universal-endpoints", body: `{"name":"Bad_Name","transform":".","verifier":{"type":"bearer"}}`, want: http.StatusBadRequest, wantBody: "name"},
		{name: "duplicate name", method: http.MethodPost, path: "/api/universal-endpoints", body: `{"name":"theirs","transform":".","verifier":{"type":"bearer"}}`, want: http.StatusConflict},
		{name: "invalid JSON", method: http.MethodPost, path: "/api/universal-endpoints", body: `{`, want: http.StatusBadRequest},
		{name: "transform does not compile", method: http.MethodPost, path: "/api/universal-endpoints", body: `{"name":"x","transform":"{","verifier":{"type":"bearer"}}`, want: http.StatusBadRequest, wantBody: "jq"},
		{name: "unknown verifier", method: http.MethodPost, path: "/api/universal-endpoints", body: `{"name":"x","transform":".","verifier":{"type":"basic"}}`, want: http.StatusBadRequest, wantBody: "verifier.type"},
		{name: "standard-webhooks without its secret", method: http.MethodPost, path: "/api/universal-endpoints", body: signed(`{}`), want: http.StatusBadRequest, wantBody: "secrets.signing_secret"},
		{name: "secret without whsec_", method: http.MethodPost, path: "/api/universal-endpoints", body: signed(`{"signing_secret":["plain-secret-value"]}`), want: http.StatusBadRequest, wantBody: "whsec_"},
		{name: "secret with an empty key", method: http.MethodPost, path: "/api/universal-endpoints", body: signed(`{"signing_secret":["whsec_"]}`), want: http.StatusBadRequest, wantBody: "secrets.signing_secret"},
		{name: "more than two values", method: http.MethodPost, path: "/api/universal-endpoints", body: signed(`{"signing_secret":["` + apiSecret + `","` + apiSecret + `","` + apiSecret + `"]}`), want: http.StatusBadRequest, wantBody: "two"},
		{name: "empty value", method: http.MethodPost, path: "/api/universal-endpoints", body: `{"name":"h","transform":".","verifier":{"type":"hmac-sha256","header":"X-Sig"},"secrets":{"secret":[""]}}`, want: http.StatusBadRequest, wantBody: "secrets.secret"},
		{name: "secret the verifier does not use", method: http.MethodPost, path: "/api/universal-endpoints", body: signed(`{"signing_secret":["` + apiSecret + `"],"other":["x"]}`), want: http.StatusBadRequest, wantBody: "secrets.other"},
		{name: "bearer with a secret", method: http.MethodPost, path: "/api/universal-endpoints", body: `{"name":"b","transform":".","verifier":{"type":"bearer"},"secrets":{"secret":["x"]}}`, want: http.StatusBadRequest, wantBody: "secrets.secret"},
		{name: "hmac without a header", method: http.MethodPost, path: "/api/universal-endpoints", body: `{"name":"h","transform":".","verifier":{"type":"hmac-sha256"},"secrets":{"secret":["k"]}}`, want: http.StatusBadRequest, wantBody: "verifier.header"},
		{name: "hmac with an unknown encoding", method: http.MethodPost, path: "/api/universal-endpoints", body: `{"name":"h","transform":".","verifier":{"type":"hmac-sha256","header":"X-Sig","encoding":"base32"},"secrets":{"secret":["k"]}}`, want: http.StatusBadRequest, wantBody: "verifier.encoding"},
		{name: "hmac", method: http.MethodPost, path: "/api/universal-endpoints", body: `{"name":"h","transform":".","verifier":{"type":"hmac-sha256","header":"X-Sig","encoding":"hex"},"secrets":{"secret":["k"]}}`, want: http.StatusCreated},
		{name: "a secret without webhook.secret-key", noKey: true, method: http.MethodPost, path: "/api/universal-endpoints", body: signed(`{"signing_secret":["` + apiSecret + `"]}`), want: http.StatusBadRequest, wantBody: "webhook.secret-key"},
		{name: "create fails", failOn: []string{"CreateUniversalEndpoint"}, method: http.MethodPost, path: "/api/universal-endpoints", body: `{"name":"x","transform":".","verifier":{"type":"bearer"}}`, want: http.StatusInternalServerError},

		{name: "a viewer without the universal webhook may not list", role: authz.RoleViewer, method: http.MethodGet, path: "/api/universal-endpoints", want: http.StatusForbidden},
		{name: "a viewer without the universal webhook may not create", role: authz.RoleViewer, method: http.MethodPost, path: "/api/universal-endpoints", body: `{"name":"x","transform":".","verifier":{"type":"bearer"}}`, want: http.StatusForbidden},
		{
			name: "an editor lists their own", method: http.MethodGet, path: "/api/universal-endpoints", want: http.StatusOK,
			check: func(t *testing.T, _ *fakeStore, body []byte) {
				if !strings.Contains(string(body), `"mine"`) || strings.Contains(string(body), `"theirs"`) {
					t.Errorf("listed %s, want only the editor's own", body)
				}
			},
		},
		{
			name: "a webhook admin lists all", role: authz.RoleAdmin, method: http.MethodGet, path: "/api/universal-endpoints", want: http.StatusOK,
			check: func(t *testing.T, _ *fakeStore, body []byte) {
				if !strings.Contains(string(body), `"mine"`) || !strings.Contains(string(body), `"theirs"`) {
					t.Errorf("listed %s, want everyone's", body)
				}
			},
		},
		{name: "list fails", failOn: []string{"ListUniversalEndpoints"}, method: http.MethodGet, path: "/api/universal-endpoints", want: http.StatusInternalServerError},
		{name: "get own", method: http.MethodGet, path: "/api/universal-endpoints/mine", want: http.StatusOK, wantBody: `"secret_names":["signing_secret"]`},
		{name: "get another's", method: http.MethodGet, path: "/api/universal-endpoints/theirs", want: http.StatusForbidden},
		{name: "an admin gets another's", role: authz.RoleAdmin, method: http.MethodGet, path: "/api/universal-endpoints/theirs", want: http.StatusOK},
		{name: "get a missing one", method: http.MethodGet, path: "/api/universal-endpoints/nope", want: http.StatusNotFound},
		{name: "nested path", method: http.MethodGet, path: "/api/universal-endpoints/mine/x", want: http.StatusNotFound},
		{name: "collection rejects PUT", method: http.MethodPut, path: "/api/universal-endpoints", want: http.StatusMethodNotAllowed},
		{name: "item rejects POST", method: http.MethodPost, path: "/api/universal-endpoints/mine", want: http.StatusMethodNotAllowed},

		{
			name: "update without secrets keeps them", method: http.MethodPut, path: "/api/universal-endpoints/mine",
			body: `{"name":"mine","transform":".body","verifier":{"type":"standard-webhooks"},"settings":{"a":"b"}}`, want: http.StatusOK,
			check: func(t *testing.T, st *fakeStore, _ []byte) {
				got := st.endpoints["mine"]
				opened, err := secretsServer(t, validSecretKey()).openSecrets(got)
				if err != nil || len(opened["signing_secret"]) != 1 || opened["signing_secret"][0] != apiSecret {
					t.Errorf("secrets after update = %v, %v", opened != nil, err)
				}
				if got.Transform != ".body" || got.Settings["a"] != "b" || !got.Enabled || got.CreatedBy != "tester" {
					t.Errorf("updated = %+v", got)
				}
			},
		},
		{
			name: "update replaces secrets and switches to bearer", method: http.MethodPut, path: "/api/universal-endpoints/mine",
			body: `{"enabled":false,"transform":".body","verifier":{"type":"bearer"},"secrets":{}}`, want: http.StatusOK,
			check: func(t *testing.T, st *fakeStore, _ []byte) {
				if got := st.endpoints["mine"]; got.Secrets != nil || got.Enabled {
					t.Errorf("updated = %+v, want no secrets and disabled", got)
				}
			},
		},
		{
			name: "update to bearer without secrets drops the old ones", method: http.MethodPut, path: "/api/universal-endpoints/mine",
			body: `{"transform":".body","verifier":{"type":"bearer"}}`, want: http.StatusOK, wantBody: `"secret_names":[]`,
			check: func(t *testing.T, st *fakeStore, _ []byte) {
				if st.endpoints["mine"].Secrets != nil {
					t.Error("the old verifier's secrets are still stored")
				}
			},
		},
		{name: "update renames", method: http.MethodPut, path: "/api/universal-endpoints/mine", body: `{"name":"other","transform":".","verifier":{"type":"standard-webhooks"}}`, want: http.StatusBadRequest, wantBody: "name"},
		{name: "update changes the verifier without its secrets", method: http.MethodPut, path: "/api/universal-endpoints/mine", body: `{"transform":".","verifier":{"type":"hmac-sha256","header":"X-Sig"}}`, want: http.StatusBadRequest, wantBody: "secrets"},
		{name: "update with a bad transform", method: http.MethodPut, path: "/api/universal-endpoints/mine", body: `{"transform":"{","verifier":{"type":"standard-webhooks"}}`, want: http.StatusBadRequest, wantBody: "jq"},
		{name: "update another's", method: http.MethodPut, path: "/api/universal-endpoints/theirs", body: `{"transform":".","verifier":{"type":"bearer"}}`, want: http.StatusForbidden},
		{name: "update fails", failOn: []string{"UpdateUniversalEndpoint"}, method: http.MethodPut, path: "/api/universal-endpoints/mine", body: `{"transform":".","verifier":{"type":"standard-webhooks"}}`, want: http.StatusInternalServerError},

		{
			name: "delete own", method: http.MethodDelete, path: "/api/universal-endpoints/mine", want: http.StatusOK,
			check: func(t *testing.T, st *fakeStore, _ []byte) {
				if _, ok := st.endpoints["mine"]; ok {
					t.Error("the endpoint is still stored")
				}
			},
		},
		{name: "delete another's", method: http.MethodDelete, path: "/api/universal-endpoints/theirs", want: http.StatusForbidden},
		{name: "an admin deletes another's", role: authz.RoleAdmin, method: http.MethodDelete, path: "/api/universal-endpoints/theirs", want: http.StatusOK},

		{
			name: "preview", method: http.MethodPost, path: "/api/universal-endpoints/mine/preview",
			body: `{"body":{"type":"message.created"},"headers":{"X-Kind":"chat","Webhook-Signature":"v1,sig"}}`, want: http.StatusOK,
			check: func(t *testing.T, st *fakeStore, body []byte) {
				var got struct {
					Payloads []models.UniversalWebhookPayload `json:"payloads"`
					Matches  []struct {
						Deliveries []struct {
							Route struct {
								ID string `json:"id"`
							} `json:"route"`
						} `json:"deliveries"`
					} `json:"matches"`
					Note string `json:"note"`
				}
				if err := json.Unmarshal(body, &got); err != nil {
					t.Fatalf("decode %s: %v", body, err)
				}
				if len(got.Payloads) != 1 || got.Payloads[0].Title != "message.created" ||
					got.Payloads[0].Labels[models.InboundLabel] != "mine" || got.Payloads[0].Labels["kind"] != "chat" {
					t.Errorf("payloads = %+v", got.Payloads)
				}
				if len(got.Matches) != 1 || len(got.Matches[0].Deliveries) != 1 || got.Matches[0].Deliveries[0].Route.ID != "route" {
					t.Errorf("matches = %s", body)
				}
				if got.Note == "" {
					t.Error("no note that the verifier was skipped")
				}
				if len(st.deliveries) != 0 {
					t.Error("the preview claimed a delivery")
				}
			},
		},
		{name: "preview a failing transform", method: http.MethodPost, path: "/api/universal-endpoints/mine/preview", body: `{"body":{"type":1}}`, want: http.StatusUnprocessableEntity, wantBody: "title"},
		{name: "preview output the server refuses", method: http.MethodPost, path: "/api/universal-endpoints/theirs/preview", role: authz.RoleAdmin, body: `{"body":{"state":"firing"}}`, want: http.StatusUnprocessableEntity, wantBody: "unknown state"},
		{name: "preview without a body", method: http.MethodPost, path: "/api/universal-endpoints/mine/preview", body: `{}`, want: http.StatusBadRequest},
		{name: "preview another's", method: http.MethodPost, path: "/api/universal-endpoints/theirs/preview", body: `{"body":{}}`, want: http.StatusForbidden},
		{name: "preview rejects GET", method: http.MethodGet, path: "/api/universal-endpoints/mine/preview", want: http.StatusMethodNotAllowed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			role := tt.role
			if role == "" {
				role = authz.RoleEditor
			}
			st := endpointStore(t, role)
			st.fail(tt.failOn...)
			key := validSecretKey()
			if tt.noKey {
				key = ""
			}
			rec := call(t, endpointAPIServer(t, st, key), tt.method, tt.path, tt.body)
			body := rec.Body.Bytes()
			if rec.Code != tt.want {
				t.Fatalf("%s %s = %d %s, want %d", tt.method, tt.path, rec.Code, body, tt.want)
			}
			if !strings.Contains(string(body), tt.wantBody) {
				t.Errorf("body = %s, want it to contain %q", body, tt.wantBody)
			}
			// Secrets are write-only: no answer, refusals included, carries one.
			for _, secret := range []string{apiSecret, strings.TrimPrefix(apiSecret, "whsec_"), "plain-secret-value"} {
				if strings.Contains(string(body), secret) {
					t.Errorf("the answer carries a secret value: %s", body)
				}
			}
			if tt.check != nil {
				tt.check(t, st, body)
			}
		})
	}
}

// An endpoint created through the API verifies its sender: the secrets are
// sealed under the ID the store keeps.
func TestEndpointAPIRoundTrip(t *testing.T) {
	t.Parallel()

	st := endpointStore(t, authz.RoleEditor)
	st.users["tester"] = models.User{Subject: "tester", Source: "oidc", Roles: []string{"editor"}}
	handler := endpointAPIServer(t, st, validSecretKey())

	body := `{"name":"` + inboundName + `","transform":` + strconvQuote(inboundJq) + `,"verifier":{"type":"standard-webhooks"},"secrets":{"signing_secret":["` + inboundSecret + `"]}}`
	if rec := call(t, handler, http.MethodPost, "/api/universal-endpoints", body); rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	rec := serve(handler, signedRequest(t, inboundPath, inboundSecret, "msg_1", inboundBody))
	if rec.Code != http.StatusOK {
		t.Errorf("signed delivery = %d %s, want 200", rec.Code, rec.Body.String())
	}
}

func strconvQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// Managing endpoints is a right to use the universal webhook, so a grant of
// that use admits a viewer, and a grant on alertmanager does not.
func TestEndpointAPIFollowsWebhookGrants(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		webhook string
		want    int
	}{
		{name: "universal", webhook: authz.WebhookUniversal, want: http.StatusCreated},
		{name: "alertmanager", webhook: authz.WebhookAlertmanager, want: http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			st := endpointStore(t, authz.RoleViewer)
			grantTo(st, models.PrincipalUser, "tester", "Webhook", tt.webhook, "use")
			handler := endpointAPIServer(t, st, validSecretKey())
			rec := call(t, handler, http.MethodPost, "/api/universal-endpoints", `{"name":"granted","transform":".body","verifier":{"type":"bearer"}}`)
			if rec.Code != tt.want {
				t.Fatalf("create with a grant on %s = %d %s, want %d", tt.webhook, rec.Code, rec.Body.String(), tt.want)
			}
		})
	}
}

// The preview answers where each payload would go only to a caller who may
// look at routing, as POST /api/routing/match does; the payloads are theirs either way.
func TestEndpointPreviewMatchesNeedRoutingView(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		roles       []authz.Role
		wantMatches bool
	}{
		{name: "editor", roles: []authz.Role{authz.RoleEditor}, wantMatches: true},
		{name: "a webhook grant alone", wantMatches: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			st := sessionAs(endpointStore(t, authz.RoleEditor), tt.roles...)
			grantTo(st, models.PrincipalUser, "tester", "Webhook", authz.WebhookUniversal, "use")
			rec := call(t, endpointAPIServer(t, st, validSecretKey()), http.MethodPost, "/api/universal-endpoints/mine/preview", `{"body":{"type":"x"}}`)
			if rec.Code != http.StatusOK {
				t.Fatalf("preview = %d %s, want 200", rec.Code, rec.Body.String())
			}
			var got map[string]json.RawMessage
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if _, ok := got["matches"]; ok != tt.wantMatches {
				t.Errorf("matches present = %v, want %v (%s)", ok, tt.wantMatches, rec.Body.String())
			}
			if len(got["payloads"]) < 3 {
				t.Errorf("payloads = %s, want them either way", got["payloads"])
			}
		})
	}
}

// A seal cannot be made to fail through the API (the sealer is concrete and
// only fails without randomness), so the mapping is tested on its own.
func TestApplyStatus(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "the caller's mistake", err: errEndpointRenamed, want: http.StatusBadRequest},
		{name: "a failed seal", err: fmt.Errorf("%w: %w", errSealSecrets, errors.New("no randomness")), want: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := applyStatus(tt.err); got != tt.want {
				t.Errorf("applyStatus(%v) = %d, want %d", tt.err, got, tt.want)
			}
		})
	}
}

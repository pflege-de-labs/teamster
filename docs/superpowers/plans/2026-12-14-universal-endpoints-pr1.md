# Universal endpoints (PR 1 of 3): implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or
> superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`)
> syntax for tracking.

**Goal:** `POST /webhook/universal/{endpoint}` verifies a foreign sender, transforms its body with
an inline jq program, de-duplicates retries and delivers through the normal universal path.

**Architecture:** A new package `internal/inbound` holds the pure parts: verifiers and the jq
transformer. `internal/httpserver` gets the request handler, the endpoint API and a shared step that
turns a decoded universal payload into a delivered event. The store gets two tables,
`universal_endpoints` and `inbound_deliveries`. Plugins (PR 2) and the admin UI and MCP tools (PR 3)
build on the interfaces this PR defines.

**Tech Stack:** Go, gojq (`github.com/itchyny/gojq`), the Standard Webhooks Go library, sqlc, goose,
Cedar (existing).

**Spec:** `docs/superpowers/specs/2026-12-14-universal-webhook-plugins-design.md`

## Global Constraints

* Additive migrations only, in both dialects. Next numbers: `postgres/0032_*`, `sqlite/0035_*`. *
Edit SQLite queries in `internal/store/queries/sqlite/` only, then `make generate`. * Endpoint
names: `^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`, immutable after creation. * Reserved label
`teamster_inbound`, set by the server, stripped from sender labels. * Body limit `maxTransformBytes
= 1 << 20`. Output limits: 256 KiB per output, 1 MiB per request. * Settings: `webhook.secret-key`
(base64, 32 bytes, optional), `webhook.transform-timeout`
  (default `200ms`), `webhook.max-transform-outputs` (default `20`).
* Transformed output must not set `recipients`, `broadcast` or the label `teamster_recipient`. *
De-duplication: rows kept 24 h, a `pending` row older than 10 min is abandoned. * Tests are
table-driven and call `t.Parallel()`. Commits are Conventional Commits, made with
  `agent-commit` after `git add`.
* Definition of done (AGENTS.md): `make coverage` (75 %), `make test-js`, `make lint`, ADR,
  `docs/architecture.md`, `README.md`, `CHANGELOG.md` under `Unreleased`.

## Review Focus

1. A sender whose signature covers exact bytes: verification must run on the raw body before any
   JSON parse. A body with unusual whitespace must still pass verification. (Task 5)
2. Header names in any case (`Webhook-Signature`, `webhook-signature`) must give the same result,
   and jq must see them lower-cased. (Tasks 4 and 5)
3. jq output with a number or object as a label value must answer `422` naming the field, never
   `500`. (Task 3)
4. A missing `webhook.secret-key` at runtime must answer `503` for an endpoint with secrets, and
   creating such an endpoint must answer `400`, never panic. (Tasks 5 and 7)
5. A delivery that fails with `502` must release its de-duplication claim when no destination
   received it, so the sender's retry is delivered. When one did, the claim is finished. (Task 5)

---

## File Structure

| File | Responsibility |
|---|---|
| `internal/models/inbound.go` | `UniversalEndpoint`, `VerifierSpec`, `InboundLabel`, name check |
| `internal/models/models.go` | `WithSourceLabel` strips `InboundLabel` |
| `internal/store/migrations/{postgres,sqlite}/…_universal_endpoints.sql` | both tables |
| `internal/store/queries/sqlite/universal_endpoints.sql`, `inbound_deliveries.sql` | queries |
| `internal/store/store.go`, `adapter.go` | Store methods |
| `internal/store/inbound_conformance_test.go` | both backends |
| `internal/config/config.go` | three new `WebhookConfig` fields |
| `internal/inbound/transform.go` | jq sandbox, limits, decode |
| `internal/inbound/verify.go` | verifiers |
| `internal/httpserver/inbound.go` | `POST /webhook/universal/{name}` |
| `internal/httpserver/inbound_api.go` | `/api/universal-endpoints` CRUD and preview |
| `internal/httpserver/webhooks.go` | shared step split out of `handleUniversal` |
| `internal/cli/serve.go` | sweeper for `inbound_deliveries` |
| `internal/metrics/instruments.go` | `InboundReceived` |
| `docs/adr/0113-…md`, `docs/architecture.md`, `README.md`, `CHANGELOG.md`, `docs/roadmap.md` | docs |

---

### Task 1: Models, schema and store

**Files:**
- Create: `internal/models/inbound.go`, `internal/models/inbound_test.go`
- Modify: `internal/models/models.go` (`WithSourceLabel`)
- Create: `internal/store/migrations/postgres/0032_universal_endpoints.sql`,
  `internal/store/migrations/sqlite/0035_universal_endpoints.sql`
- Create: `internal/store/queries/sqlite/universal_endpoints.sql`,
  `internal/store/queries/sqlite/inbound_deliveries.sql`
- Modify: `internal/store/store.go`, `internal/store/adapter.go`
- Test: `internal/store/inbound_conformance_test.go`
- Modify: `internal/httpserver/fakes_test.go` (fake store gets the new methods)

**Interfaces:**
- Produces:

```go
package models

const InboundLabel = "teamster_inbound"

type VerifierSpec struct {
	Type     string `json:"type"`               // "bearer" | "standard-webhooks" | "hmac-sha256"
	Header   string `json:"header,omitempty"`   // hmac-sha256 only
	Prefix   string `json:"prefix,omitempty"`   // hmac-sha256 only, e.g. "sha256="
	Encoding string `json:"encoding,omitempty"` // hmac-sha256 only: "hex" | "base64"
}

type UniversalEndpoint struct {
	ID, Name                  string
	Enabled                   bool
	PluginName, PluginVersion string // empty in PR 1
	Transform                 string // inline jq
	Verifier                  VerifierSpec
	Settings                  map[string]string // non-secret
	Secrets                   []byte            // sealed JSON map[string][]string, nil if none
	CreatedBy                 string
	CreatedAt, UpdatedAt      time.Time
}

func ValidEndpointName(name string) bool

type DeliveryClaim int
const (
	ClaimTaken DeliveryClaim = iota // caller delivers
	ClaimDone                       // already delivered, skip
	ClaimInFlight                   // another request is delivering
)
```

```go
// store.Store additions
ListUniversalEndpoints(ctx context.Context) ([]models.UniversalEndpoint, error)
GetUniversalEndpoint(ctx context.Context, id string) (models.UniversalEndpoint, error)
GetUniversalEndpointByName(ctx context.Context, name string) (models.UniversalEndpoint, error)
CreateUniversalEndpoint(ctx context.Context, e models.UniversalEndpoint) (models.UniversalEndpoint, error) // ErrConflict on name
UpdateUniversalEndpoint(ctx context.Context, e models.UniversalEndpoint) (models.UniversalEndpoint, error) // name unchanged
DeleteUniversalEndpoint(ctx context.Context, id string) error
ClaimInboundDelivery(ctx context.Context, endpointID, key string, now time.Time) (models.DeliveryClaim, error)
FinishInboundDelivery(ctx context.Context, endpointID, key string) error
ReleaseInboundDelivery(ctx context.Context, endpointID, key string) error
DeleteInboundDeliveriesBefore(ctx context.Context, before time.Time) error
```

- [ ] **Step 1: Write failing model tests** in `internal/models/inbound_test.go`:
  `TestValidEndpointName` with cases `anthropic-prod`→true, `a`→true, 63 chars→true, 64 chars→false,
  `Anthropic`→false, `-x`→false, `x-`→false, `a_b`→false, `""`→false.
  `TestWithSourceLabelStripsInboundLabel`: `WithSourceLabel({"teamster_inbound":"x","a":"b"},
  "universal")` has no `teamster_inbound` and keeps `a`.

- [ ] **Step 2: Run** `go test ./internal/models/ -run 'EndpointName|InboundLabel'`. Expected:
  FAIL (undefined).

- [ ] **Step 3: Implement** `inbound.go` and add `delete(out, InboundLabel)` to `WithSourceLabel`
  unconditionally. The handler sets the label after that call (Task 5).

- [ ] **Step 4: Write the migrations.** Follow `0031_mcp_tokens.sql` for column types, comments
  and the `Down` section.
  - `universal_endpoints`:
    - `id TEXT PRIMARY KEY`, `name TEXT NOT NULL UNIQUE`, `enabled` (bool, default true)
    - `plugin_name`, `plugin_version`, `transform`, each `TEXT NOT NULL DEFAULT ''`
    - `verifier TEXT NOT NULL` (JSON), `settings TEXT NOT NULL DEFAULT '{}'`
    - `secrets` (`BYTEA` or `BLOB`, nullable)
    - `created_by TEXT NOT NULL DEFAULT ''`, `created_at`, `updated_at`
  - `inbound_deliveries`:
    - `endpoint_id TEXT NOT NULL`, `key TEXT NOT NULL`
    - `state TEXT NOT NULL CHECK (state IN ('pending','done'))`, `received_at`
    - primary key `(endpoint_id, key)`, index on `received_at`

- [ ] **Step 5: Write the conformance test** `TestUniversalEndpointConformance` (create, get by
  id and by name, duplicate name → `ErrConflict`, update keeps name, delete, `Secrets` round-trips
  bytes) and `TestInboundDeliveryClaims`:
  - first claim → `ClaimTaken`. second → `ClaimInFlight`
  - after `FinishInboundDelivery` → `ClaimDone`
  - after `ReleaseInboundDelivery` → `ClaimTaken`
  - a `pending` row with `received_at` 11 min before `now` → `ClaimTaken` (takeover)
  - `DeleteInboundDeliveriesBefore(now)` removes it, next claim → `ClaimTaken`

  Use the existing conformance test setup in `conformance_test.go` so it runs on both backends.

- [ ] **Step 6: Run** `go test ./internal/store/ -run 'UniversalEndpoint|InboundDelivery'`.
  Expected: FAIL.

- [ ] **Step 7: Write the queries and adapter methods, run `make generate`.** The claim is
  `INSERT … ON CONFLICT DO NOTHING`. When it inserts no row, read `state, received_at`. For a
  `pending` row older than 10 minutes, take it over with `UPDATE … SET received_at = ? WHERE
  endpoint_id = ? AND key = ? AND received_at = ?` (the old value), so two replicas cannot both take
  it. Add the methods to the fake store in `fakes_test.go` (in-memory map, same semantics).

- [ ] **Step 8: Run** `go test ./internal/store/ ./internal/models/ ./internal/httpserver/`.
  Expected: PASS.

- [ ] **Step 9: Commit**

```bash
git add internal/models internal/store internal/httpserver/fakes_test.go
agent-commit -m "feat(store): universal endpoints and inbound delivery claims"
```

---

### Task 2: Settings and the secrets sealer

**Files:**
- Modify: `internal/config/config.go`, `internal/config/config_test.go`
- Modify: `internal/httpserver/server.go`
- Test: `internal/httpserver/inbound_secrets_test.go`
- Create: `internal/httpserver/inbound_secrets.go`

**Interfaces:**
- Produces:

```go
// config.WebhookConfig additions (YAML keys secret-key, transform-timeout, max-transform-outputs)
SecretKey           string        `help:"32-byte base64 key sealing endpoint secrets at rest." name:"secret-key"`
TransformTimeout    time.Duration `help:"Most time one jq transform may run." name:"transform-timeout" default:"200ms"`
MaxTransformOutputs int           `help:"Most events one transformed request may produce." name:"max-transform-outputs" default:"20"`

// httpserver
var errNoSecretKey = errors.New("webhook.secret-key is not set")
func (s *Server) sealSecrets(endpointID string, secrets map[string][]string) ([]byte, error)
func (s *Server) openSecrets(e models.UniversalEndpoint) (map[string][]string, error)
```

- [ ] **Step 1: Write failing tests.** Settings: a `secret-key` that is not base64 or not 32 bytes
  fails validation (mirror the broker cases at `config_test.go:626`), empty passes.
  `TestSealedSecretsRoundTrip`: seal then open returns the map. `TestSealedSecretsBoundToEndpoint`:
  bytes sealed for endpoint `a` do not open for endpoint `b`. `TestSecretsWithoutKey`: with no key,
  both return `errNoSecretKey`. `nil` secrets open to an empty map without a key.

- [ ] **Step 2: Run** `go test ./internal/config/ ./internal/httpserver/ -run 'Secret'`.
  Expected: FAIL.

- [ ] **Step 3: Implement.** `NewServer` builds a second `*cryptutil.Sealer` from
  `cfg.Webhook.SecretKey`, in a field `inboundSealer`. Without the key, the field stays `nil`. AAD
  is `[]byte("universal-endpoint:" + endpointID)`. Never reuse the broker sealer.

- [ ] **Step 4: Run** the same tests. Expected: PASS.

- [ ] **Step 5: Commit** `feat(config): webhook.secret-key and transform limits`.

---

### Task 3: The jq transformer

**Files:**
- Create: `internal/inbound/transform.go`, `internal/inbound/transform_test.go`
- Modify: `go.mod`, `go.sum` (`go get github.com/itchyny/gojq@latest`)

**Interfaces:**
- Produces:

```go
package inbound

type Input struct {
	Body     any               `json:"body"`
	Headers  map[string]string `json:"headers"`
	Endpoint map[string]string `json:"endpoint"` // {"name": …}
	Settings map[string]string `json:"settings"`
}

type Limits struct {
	Timeout    time.Duration
	MaxOutputs int
	MaxOutput  int // bytes, 256 << 10
	MaxTotal   int // bytes, 1 << 20
}

type Program struct{ /* compiled gojq code */ }

// Compile refuses a program that does not parse or compile.
func Compile(src string) (*Program, error)

// Run returns the universal payloads. Errors wrap ErrTransform, so the handler answers 422.
func (p *Program) Run(ctx context.Context, in Input, lim Limits) ([]models.UniversalWebhookPayload, error)

var ErrTransform = errors.New("transform")
```

- [ ] **Step 1: Write failing tests** in `transform_test.go`, one table `TestRun`:
  - `{labels: {event: .body.type}}` on body `{"type":"x"}` → one payload, label `event=x`
  - `empty` → zero payloads, no error
  - `.body.items[] | {labels: {n: .}}` on 3 string items → 3 payloads
  - 21 outputs with `MaxOutputs: 20` → `ErrTransform`
  - `{labels: {n: 1}}` → `ErrTransform` whose message names `labels`
  - `{recipients: ["a@b"]}`, `{broadcast: true}`, `{labels: {teamster_recipient: "a"}}` →
    `ErrTransform`
  - `{unknown: 1}` → `ErrTransform` (unknown field)
  - `"a string"` → `ErrTransform` (not an object)
  - `{text: ("x" * 300000)}` → `ErrTransform` (output limit)
  - `def f: f; f` with `Timeout: 50ms` → `ErrTransform` within 1 s

  And `TestProgramCannotReachTheProcess`: with `t.Setenv("TEAMSTER_SECRET_PROBE","leak")` (own
  function, not parallel), `$ENV.TEAMSTER_SECRET_PROBE`, `env.TEAMSTER_SECRET_PROBE` yield `null`.
  `input` yields an error. `import "x" as x; .` fails `Compile`. `debug` and `stderr` return their
  input and write nothing to `os.Stderr` (swap `os.Stderr` for a pipe in that test).

- [ ] **Step 2: Run** `go test ./internal/inbound/`. Expected: FAIL.

- [ ] **Step 3: Implement.** `gojq.Compile` with `gojq.WithEnvironLoader(func() []string { return
  nil })`, no module loader, no input iterator, and `gojq.WithFunction` overrides for `debug`,
  `stderr` and `input_filename` that return the input (or `null` for `input_filename`). `Run` does
  these steps:
  1. Marshal `in` and unmarshal it into `any`, so gojq sees plain JSON types.
  2. Run `RunWithContext` under `context.WithTimeout(ctx, lim.Timeout)`.
  3. Stop at `MaxOutputs+1` outputs.
  4. Marshal each output and check the sizes.
  5. Decode with `DisallowUnknownFields` into `models.UniversalWebhookPayload`.
  6. Apply the recipient and broadcast refusals.

- [ ] **Step 4: Run** `go test ./internal/inbound/`. Expected: PASS.

- [ ] **Step 5: Commit** `feat(inbound): sandboxed jq transformer`.

---

### Task 4: Verifiers

**Files:**
- Create: `internal/inbound/verify.go`, `internal/inbound/verify_test.go`
- Modify: `go.mod`, `go.sum` (`go get github.com/standard-webhooks/standard-webhooks/libraries`, use
  the module path `go get` reports, package `standardwebhooks`)

**Interfaces:**
- Produces:

```go
package inbound

var ErrUnverified = errors.New("sender not verified")

// Verify reports whether a signed request comes from the sender. It is not called for "bearer": the handler runs the existing
// token check instead. secrets is the opened map: "signing_secret" for standard-webhooks,
// "secret" for hmac-sha256, each with one or two values.
func Verify(spec models.VerifierSpec, secrets map[string][]string, header http.Header, body []byte) error

// SecretNames is the secret settings a verifier needs, for API validation.
func SecretNames(verifierType string) []string // standard-webhooks → ["signing_secret"], hmac-sha256 → ["secret"], bearer → nil

// SignatureHeaders is what the handler removes before jq sees the headers.
func SignatureHeaders(spec models.VerifierSpec) []string
```

- [ ] **Step 1: Write failing tests** in `verify_test.go`:
  - `TestStandardWebhooksAnthropicVector`: constants `vectorSecret`, `vectorID`, `vectorTimestamp`,
    `vectorBody`, `vectorSignature`. Make them once in a scratch module outside this repo. Sign with
    the Anthropic Go SDK. If the SDK has no signing function, sign with `standardwebhooks.Sign` and
    make sure that the SDK's `Unwrap` accepts the result. Record how in a comment.
  - The vector passes `Verify` at a pinned time. The test must not depend on wall time: inject a
    clock, or use a library function that takes the time as an argument.
  - one byte of the body changed → `ErrUnverified`
  - header names in canonical and lower case both pass
  - two secrets, signature made with the second → passes
  - timestamp 6 minutes old → `ErrUnverified`
  - `hmac-sha256` with `Header: "X-Hub-Signature-256", Prefix: "sha256=", Encoding: "hex"`: correct
    HMAC passes, wrong fails, missing header fails, `base64` encoding passes
  - unknown verifier type → error

- [ ] **Step 2: Run** `go test ./internal/inbound/ -run Verify`. Expected: FAIL.

- [ ] **Step 3: Implement.** `standard-webhooks`: make one `standardwebhooks.NewWebhook(secret)`
  per secret. If one of them passes `Verify(body, header)`, the request passes. `hmac-sha256`:
  `hmac.New(sha256.New, …)`, strip `Prefix`, decode per `Encoding`, `hmac.Equal`.

- [ ] **Step 4: Run** `go test ./internal/inbound/`. Expected: PASS.

- [ ] **Step 5: Commit** `feat(inbound): standard-webhooks and hmac-sha256 verifiers`.

---

### Task 5: The request handler

**Files:**
- Create: `internal/httpserver/inbound.go`, `internal/httpserver/inbound_test.go`
- Modify: `internal/httpserver/webhooks.go`, `internal/httpserver/server.go` (route
  `/webhook/universal/`), `internal/metrics/instruments.go`

**Interfaces:**
- Consumes: Task 1 store methods, Task 2 `openSecrets`, Task 3 `Compile`/`Run`, Task 4
  `Verify`/`SignatureHeaders`.
- Produces:

```go
// webhooks.go: the part of handleUniversal after decoding, used by both handlers.
func (s *Server) universalEvent(payload models.UniversalWebhookPayload) (models.Event, error) // state check, builds the Event
func (s *Server) handleInbound(w http.ResponseWriter, r *http.Request)

// metrics
func (m *Metrics) InboundReceived(ctx context.Context, endpoint, state string)
// states: received, refused, forbidden, invalid, ignored, duplicate, inflight
```

Flow, in this order (spec, Request flow):

1. Take the name from the path and call `GetUniversalEndpointByName`. Missing or disabled: `404`.
2. Read the body with `io.ReadAll(http.MaxBytesReader(…, 1<<20))`.
3. Check the signature or token. `bearer` uses `authorizeWebhook(w, r, models.SourceUniversal)`.
   Other types open the secrets (`errNoSecretKey`: `503`) and call `inbound.Verify` (failure:
   `401`).
4. For signature types, get the sender with `tokenCreator(r, e.CreatedBy)` and check
   `snapshot.AllowFor(creator, authz.ActionUse, authz.WebhookResource(authz.WebhookUniversal))`.
   Refused: `403`.
5. Parse the body as JSON (failure: `400`).
6. Compile the program (per request in PR 1, a shortcut with no cache), and call `Run`.
   `ErrTransform`: `422` with the message. Zero outputs: `200 {"status":"ignored"}`.
7. For each payload, call `universalEvent`, then set `Labels[InboundLabel] = e.Name`.
8. Claim each event, call `processEvent`, then `Finish` on success or partial delivery, `Release`
   when nothing was delivered.
9. Answer with `writeReport`.

- [ ] **Step 1: Write the failing tests** in `inbound_test.go`, using `seededServer` and a route
  that selects `teamster_inbound=anthropic-test`:
  - `TestInboundDeliversASignedEvent`: standard-webhooks endpoint, signed body → `200`, one post,
    label `teamster_inbound=anthropic-test` on the event, `teamster_source=universal`
  - `TestInboundVerifiesRawBytes`: body with extra whitespace and key order changed, signed as sent
    → `200`
  - `TestInboundRefusals`, table: one case per line:
    - unknown name → `404`
    - disabled → `404`
    - bad signature → `401` and no post
    - creator disabled → `403`
    - body over 1 MiB → `413`
    - not JSON → `400`
    - jq output with a numeric label → `422`, and the body names `labels`
    - no secret key → `503`
  - `TestInboundSenderCannotSetInboundLabel`: jq emits `labels.teamster_inbound = "other"` → the
    event carries the endpoint's own name
  - `TestInboundIgnoresEmptyOutput`: `empty` → `200 {"status":"ignored"}`, no post
  - `TestInboundDeduplicates`: same signed request twice → second answers `200
    {"status":"duplicate"}`, one post
  - `TestInboundReleasesClaimOnFailure`: messenger fails once → `502`. retry → `200`, one successful
    post
  - `TestInboundInFlight`: claim pre-set to `pending` in the fake store → `409`
  - `TestInboundBearer`: `bearer` endpoint with a token scoped to `universal` → `200`. token scoped
    only to `alertmanager` → `403`
  - `TestInboundHeadersReachJq`: program `{labels: {id: .headers["webhook-id"]}}` sees the id.
    `.headers.authorization` and `.headers["webhook-signature"]` are `null`

- [ ] **Step 2: Run** `go test ./internal/httpserver/ -run Inbound`. Expected: FAIL.

- [ ] **Step 3: Split `universalEvent` out of `handleUniversal`** and run the existing tests:
  `go test ./internal/httpserver/ -run Universal`. Expected: PASS, unchanged behaviour.

- [ ] **Step 4: Implement `handleInbound`**, register `mux.HandleFunc("/webhook/universal/",
  api.handleInbound)` next to the exact path, add `InboundReceived`. Log the endpoint name and
  verifier type, never body or header values.

- [ ] **Step 5: Run** `go test ./internal/httpserver/ ./internal/metrics/`. Expected: PASS.

- [ ] **Step 6: Commit** `feat(webhook): POST /webhook/universal/{endpoint}`.

---

### Task 6: Sweep old delivery claims

**Files:**
- Modify: `internal/cli/serve.go`, `internal/cli/serve_test.go` (or the file that tests
  `sweepSessions`)

**Interfaces:**
- Consumes: `DeleteInboundDeliveriesBefore`.
- Produces: `func sweepInboundDeliveries(ctx context.Context, logger *slog.Logger, store
  inboundSweeper)`, hourly, deletes rows older than 24 h. Shape it like `sweepSessions`
  (`serve.go:44`).

- [ ] **Step 1: Write failing test** `TestSweepInboundDeliveriesDeletesOlderThanADay`: a fake
  sweeper records the cutoff. The cutoff is 24 h before now (± 1 min). When the context is
  cancelled, the loop returns.
- [ ] **Step 2: Run** `go test ./internal/cli/ -run SweepInbound`. Expected: FAIL.
- [ ] **Step 3: Implement** and start it in `serve` next to `sweepSessions`.
- [ ] **Step 4: Run** the test. Expected: PASS.
- [ ] **Step 5: Commit** `feat(serve): sweep inbound delivery claims`.

---

### Task 7: Endpoint API and preview

**Files:**
- Create: `internal/httpserver/inbound_api.go`, `internal/httpserver/inbound_api_test.go`
- Modify: `internal/httpserver/server.go` (`adminMux` routes)

**Interfaces:**
- Consumes: Tasks 1 to 5. Permission helpers from `access_tokens.go`: `usableWebhooks`,
  `manageTokens`, `tokenOwned`.
- Produces (used by the MCP tools and UI in PR 3):

```go
type endpointRequest struct {
	Name      string              `json:"name"` // create only
	Enabled   *bool               `json:"enabled"`
	Transform string              `json:"transform"`
	Verifier  models.VerifierSpec `json:"verifier"`
	Settings  map[string]string   `json:"settings"`
	Secrets   map[string][]string `json:"secrets"` // write-only, omitted on update keeps the stored ones
}
type endpointResponse struct {
	ID, Name, URL, Transform string
	Enabled                  bool
	Verifier                 models.VerifierSpec
	Settings                 map[string]string
	SecretNames              []string // which secrets are set, never values
	CreatedBy                string
	CreatedAt, UpdatedAt     time.Time
}
type previewRequest struct {
	Body    json.RawMessage   `json:"body"`
	Headers map[string]string `json:"headers"`
}
type previewResponse struct {
	Payloads []models.UniversalWebhookPayload `json:"payloads"`
	Matches  any                              `json:"matches"` // same shape as POST /api/routes/match
	Note     string                           `json:"note"`    // "the preview skips the verifier"
}
```

Routes: `GET, POST /api/universal-endpoints`. `GET, PUT, DELETE /api/universal-endpoints/{id}`,
`POST /api/universal-endpoints/{id}/preview`. `URL` is `webhookBaseURL(r) + "/webhook/universal/" +
name`.

- [ ] **Step 1: Write failing tests** `TestEndpointAPI`, table:
  - create with a valid name → `201`, response has `URL` and no secret values
  - invalid name → `400`. duplicate name → `409`. name in `PUT` body different from stored → `400`
  - transform that does not compile → `400` with the compiler message
  - `standard-webhooks` without `secrets.signing_secret` → `400`. a secret without the `whsec_`
    prefix → `400`. more than two values → `400`
  - any secret while `webhook.secret-key` is unset → `400` naming the setting
  - a user without the universal webhook → `403`. a user sees only their own endpoints, a webhook
    admin sees all (mirror the token API tests)
  - `PUT` without `secrets` keeps the stored ones
  - preview with a sample body → payloads with `teamster_inbound` set, and `matches` lists the route
    from `seededServer`

- [ ] **Step 2: Run** `go test ./internal/httpserver/ -run EndpointAPI`. Expected: FAIL.
- [ ] **Step 3: Implement** the handlers. Audit every create, update and delete through the
  existing audit hook used by the token API.
- [ ] **Step 4: Run** `go test ./internal/httpserver/`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(api): universal endpoint CRUD and preview`.

---

### Task 8: Documentation and definition of done

**Files:**
- Create: `docs/adr/0113-transform-foreign-senders-at-universal-endpoints.md` (from
  `0000-template.md`), add it to `docs/adr/README.md`
- Modify: `docs/architecture.md`, `README.md` (new section after "Universal webhook"),
  `CHANGELOG.md` (`Unreleased`), `docs/roadmap.md` (PR 2 and PR 3 as planned items),
  `config.example.yaml` (the three settings)

- [ ] **Step 1: Write the ADR.** Context, decision and consequences from the spec: approaches A,
  B, C and why B. Verifiers stay Go. The de-duplication table. The sender is the endpoint creator
  for signature verifiers. WASM comes later.
- [ ] **Step 2: Update the other documents.** The README gets these parts:
  - the endpoint URL, the verifiers, the jq input and output, and the limits
  - the status codes: `200` (ignored or duplicate), `401`, `403`, `404`, `409`, `413`, `422`, `503`
  - a curl example with a signed body
- [ ] **Step 3: Run** `make coverage && make test-js && make lint`. Expected: all pass, coverage
  ≥ 75 %.
- [ ] **Step 4: Commit** `docs: ADR 0113 and docs for universal endpoints`.
- [ ] **Step 5: Open the PR** with `agent-gh pr create` (title `feat: universal endpoints with
  verifiers and jq transformers`, body = the AGENTS.md checklist, link the spec). When the code is
  settled, open the `pages` docs PR.

---

## Not in this plan

* PR 2: plugin documents, `webhook_plugins` table, built-in Anthropic plugin, samples with
  `expect`, export and import. Its plan is written after PR 1 merges, against the interfaces above.
* PR 3: admin UI pages and MCP tools for endpoints, plugins and preview. * cc-gitops:
`TEAMSTER_WEBHOOK_SECRET_KEY` in the SealedSecret, HTTPRoute check for
  `/webhook/universal/*`.


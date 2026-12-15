# Universal webhook plugins: verifiers and jq transformers — design

* Date: 2026-12-14
* Status: Approved in chat on 2026-12-14, first iteration
* ADR: 0113 (to be written with the implementation)

## Intent

Some senders cannot be reshaped. The first one is Anthropic: its webhooks carry their own JSON
envelope and an HMAC signature, and its Console offers no custom headers, so the sender cannot
send `Authorization: Bearer`. Today such a sender cannot reach Teamster at all.

We want these senders to enter through the universal webhook, so that routing, templates and
delivery stay exactly as they are. In front of the universal path we add two pluggable steps:

1. A verifier checks that the request comes from the sender.
2. A transformer, a jq program, turns the sender's body into the universal payload.

A plugin packages both for a well-known provider. An admin installs or activates a plugin at
runtime, without a Teamster release. An ad-hoc transformer uses the same mechanism with an inline
jq program.

## Goals

* `POST /webhook/universal/{endpoint}` accepts a foreign body, verifies it, transforms it and
  continues on the normal universal path.
* Verification is pluggable per endpoint. The verifiers are Go code in Teamster: `bearer`,
  `standard-webhooks` and `hmac-sha256`.
* Transformation is a jq program per endpoint, from a plugin or inline.
* Plugins are installed and activated at runtime: built-in plugins ship in the binary, and admins
  upload more over the admin UI, the API and MCP.
* An admin can preview an endpoint: a sample body and headers in, the universal payload and the
  routes it reaches out.
* An Anthropic plugin ships built-in.

## Non-goals

* Enrichment, that is calls from a plugin to other services (for example the Anthropic API for a
  session's details). This is the job of WASM plugins later (see Later: WASM plugins).
* Plugins that bring their own verification code. Verifiers stay Go code that we review.
* Pulling plugins from an OCI registry, and checking their signatures. Upload covers runtime
  installation for now.
* Recipients and broadcasts from transformed messages. The transformer output must not set
  `recipients` or `broadcast` in this version.
* Replay protection beyond the timestamp window of a verifier and the de-duplication window.
* Any change to plain `POST /webhook/universal` or `POST /webhook/alertmanager`.

## Anti-goals

* A transformed sender can set the labels that Teamster reserves (`teamster_source`,
  `teamster_team`, `teamster_channel`, `teamster_receiver`, `teamster_inbound`), or names people
  through the `teamster_recipient` label.
* A jq program reads the process environment or files. Teamster holds secrets in its environment
  (`TEAMSTER_*`).
* A slow or hostile jq program blocks a request handler or a replica.
* A plugin that is installed but not used changes the behaviour of anything.

## Constraints

* The previous release must run against the new schema: additive migrations only, in both
  dialects (`internal/store/migrations/{sqlite,postgres}/`).
* Production runs two replicas. All state lives in the database, and nothing is kept only in the
  memory of one pod.
* Anthropic signs per the Standard Webhooks specification: headers `webhook-id`,
  `webhook-timestamp` and `webhook-signature`, and a `whsec_` secret. It rejects nothing itself,
  but it retries up to three times and disables an endpoint after a `3xx` or a long series of
  failures.
* A sender like Anthropic disables an endpoint that fails for a long time. A plugin bug that
  refuses every event therefore becomes visible on the sender side as well. That is intended. A
  plugin filters events it does not want with zero outputs, which answer `200`.

## Approaches

| | A: WASM plugins | B: jq plugins with Go verifiers (chosen) | C: Built-in Go adapters |
|---|---|---|---|
| Provider plugin | `.wasm` module (Extism on wazero), any language | Manifest plus a jq program (gojq) | Go code, one file per provider |
| Installed at runtime | Yes | Yes, as data | No, only activated. A new provider needs a release |
| Verification | In the plugin or a host function | Go verifiers, selected by the manifest | Go |
| Ad-hoc transformer | Needs a second engine | Same engine | jq or a Go template |
| Enrichment | Yes, through host functions | No | Yes |
| Readable and previewable in the admin UI | No, a binary | Yes | Not applicable |

We chose B: payload mapping is JSON to JSON, and jq is the tool for that. Ops people already know
jq. Verification is security code, so it stays in reviewed Go. A plugin and an ad-hoc transformer
differ only in packaging. A comes later for providers that need enrichment. C does not allow
runtime installation.

## Concepts

* A **plugin** is a named, versioned package: a manifest and a jq program. It does nothing by
  itself.
* An **endpoint** is one configured receiver. It has a name, a verifier with its settings and
  secret, and a transformer: either a plugin or an inline jq program. Its URL is
  `/webhook/universal/{endpoint}`.
* A **verifier** is Go code in Teamster. An endpoint uses exactly one.

## Plugin format

A plugin is one JSON document, so it can be pasted, uploaded, exported and imported:

```json
{
  "apiVersion": "teamster.p4e.io/v1alpha1",
  "kind": "jq",
  "name": "anthropic",
  "version": "1.0.0",
  "description": "Claude Platform webhooks (Managed Agents events)",
  "verifier": {"type": "standard-webhooks", "tolerance": "5m"},
  "settings": [
    {"name": "signing_secret", "secret": true, "required": true,
     "description": "whsec_ secret shown once when the endpoint is created in the Claude Console"}
  ],
  "labels": ["provider", "event", "resource", "workspace_id"],
  "transform": "<jq program>",
  "samples": [{"name": "session idled", "headers": {}, "body": {}}]
}
```

* `kind` is `jq` now. `wasm` is reserved for later.
* `verifier` fixes the verifier type and its non-secret options. The endpoint supplies the
  values of the `settings`.
* `labels` documents what the plugin emits. It feeds the label picker and `list_sampled_labels`,
  and Teamster does not enforce it.
* `samples` drive the preview and the plugin's tests.
* `name` and `version` together are unique. An endpoint pins one version. Installing a new version
  changes no endpoint until an admin moves it.

### The Anthropic plugin

Built-in, verifier `standard-webhooks`, transform:

```jq
.body as $b
| {
    key: $b.id,
    title: $b.data.type,
    time: $b.created_at,
    labels: {
      provider: "anthropic",
      event: $b.data.type,
      resource: ($b.data.type | split(".")[0]),
      workspace_id: $b.data.workspace_id
    },
    attributes: {
      event_id: $b.id,
      resource_id: $b.data.id,
      organization_id: $b.data.organization_id
    }
  }
```

No `state`: each event is delivered once, and a retry with the same `key` is dropped (see
De-duplication). A route selects for example
`provider=anthropic, resource=session` or `event=deployment_run.failed`.

## Request flow

`POST /webhook/universal/{endpoint}`:

1. Look up the endpoint by name. An unknown or disabled endpoint answers `404`.
2. Read the body with a size limit (`maxTransformBytes`, 1 MiB).
3. Run the endpoint's verifier on the raw bytes and the headers. A failure answers `401` and is
   counted in `teamster.webhook.receipts` with state `refused`, as the bearer check does today.
4. Work out the sender (see Sender and permissions) and check it against Cedar. A creator who lost
   the right stops the endpoint: `403`.
5. Parse the body as JSON and run the jq program on the input below, with a time limit
   (`transform-timeout`, default 200 ms).
6. Decode each output strictly (`DisallowUnknownFields`) into `models.UniversalWebhookPayload`.
   Refuse `recipients`, `broadcast` and the label `teamster_recipient` with `422`. Check `state`
   as `handleUniversal` does.
7. Build the event as `handleUniversal` does. `teamster_source` stays `universal`. Add the
   reserved label `teamster_inbound=<endpoint name>`, set by the server and removed from sender
   labels in `models.WithSourceLabel`.
8. Claim each event in the de-duplication table, then call `processEvent` for it and answer with
   `writeReport`.

The step after decoding is shared with `handleUniversal`, so it moves into a function that both
handlers call.

### jq input and output

The program reads one input object:

```json
{
  "body": {},
  "headers": {"webhook-id": "…"},
  "endpoint": {"name": "anthropic-prod"},
  "settings": {"region": "eu"}
}
```

* `headers` are lower-cased. `authorization`, `proxy-authorization`, `cookie`, `x-teamster-token`
  and the verifier's signature headers are removed. For `standard-webhooks` that is
  `webhook-signature` only: `webhook-id` and `webhook-timestamp` stay visible, so a program can use
  `.headers["webhook-id"]` as the `key`.
* `settings` holds only the non-secret values. A secret never reaches jq.

The program emits zero, one or several objects:

* Zero outputs drop the request with `200 {"status":"ignored"}`. This is how a plugin filters
  events. It also keeps the sender from disabling the endpoint.
* Several outputs become several events, up to `max-transform-outputs` (default 20). More is a
  `422`.
* An output that is not an object, a decode error or a jq runtime error answers `422` with the
  message, and is counted with state `invalid`.

### jq sandbox

gojq runs in-process. Teamster must:

* Compile with `gojq.WithEnvironLoader` returning nothing, so `$ENV` and `env` see no variables.
* Provide no input iterator, so `input` and `inputs` fail.
* Provide no module loader, so `import` and `include` fail and no program reads a file.
* Run with `RunWithContext` and the time limit, and stop reading outputs at the output limit.
* When an admin saves an endpoint or a plugin, compile its program, and refuse a program that does
  not compile. PR 1 compiles the program on every request and has no cache (a shortcut). A cache
  per replica by endpoint ID and `updated_at` follows once profiles show that compiling costs.
* Make sure that `debug`, `stderr` and `input_filename` write nothing to the process output. If the
  library writes there, replace them with functions that do nothing.
* Limit each output to 256 KiB once encoded as JSON, and all outputs of one request to 1 MiB. A
  larger result answers `422`.

gojq is a new dependency (`github.com/itchyny/gojq`, the latest release, updated by Renovate).
All other jq built-ins are allowed. Memory use during a run is not capped. The time limit and the
size limits bound it, and only authenticated users write programs: admins write plugins, and
endpoint creators write inline programs. We accept that risk in this version.

## Verifiers

| Type | Checks | Settings |
|---|---|---|
| `bearer` | `Authorization: Bearer` against the access tokens, exactly as the universal webhook does today | none. The token's creator is the sender instead of the endpoint's creator |
| `standard-webhooks` | HMAC-SHA256 over `{webhook-id}.{webhook-timestamp}.{body}`, any of the space-separated `v1,` signatures in `webhook-signature`, constant-time compare, timestamp within `tolerance` | `signing_secret` (`whsec_` prefix, base64 key) |
| `hmac-sha256` | HMAC-SHA256 of the body against one header, for example GitHub's `X-Hub-Signature-256: sha256=<hex>` | `secret`. Manifest options: `header`, `prefix`, `encoding` (`hex` or `base64`) |

A new verifier is a Teamster release. That is deliberate.

Anthropic tells its users not to write their own verification. `standard-webhooks` therefore
uses the reference Go library of the Standard Webhooks project, not our own HMAC code. A test
checks it against a signature made by `client.Beta.Webhooks` of the Anthropic Go SDK.

## Schema

One additive migration per dialect:

* `webhook_plugins`: `name`, `version`, `document` (the JSON), `installed_by`, `installed_at`.
  Primary key (`name`, `version`).
* `universal_endpoints`: `id`, `name` (unique), `enabled`, `plugin_name` and `plugin_version`
  (empty for inline), `transform` (inline jq, empty for a plugin), `verifier` (JSON: type and
  options), `settings` (JSON, non-secret), `secrets` (sealed bytes), `created_by`, `created_at`,
  `updated_at`.

Built-in plugins are not rows: they are embedded in the binary and listed next to the installed
ones.

`id` is a new random ID, like the IDs of other records. `universal_endpoints` is unrelated to the
Teams V2 table `webhook_endpoints` and to `routes.webhook_endpoint_id`. The reserved label is
`teamster_inbound`, so it does not read like the Teams V2 link.

### Secrets

* `secrets` holds the values of the settings that the plugin marks `secret: true`, sealed as one
  JSON object. Each such setting has a list of up to two values: the current one and, during a
  rotation at the sender, the previous one. A verifier accepts a signature that matches either.
  When the rotation is done, the admin removes the old one.
* Secrets are sealed with `internal/cryptutil` (AES-256-GCM, the endpoint ID as AAD), in a second
  `Sealer`. It does not reuse the broker key: the broker can be off while endpoints are on.
* The key comes from a new Teamster setting, `webhook.secret-key` (`TEAMSTER_WEBHOOK_SECRET_KEY`).
  Teamster starts without it. Creating an endpoint that needs a secret then fails with a clear
  message, and an existing endpoint with a secret answers `503` and logs why.
* Rotating `webhook.secret-key` itself is out of scope. After a key change, the admin enters the
  secrets again.

## De-duplication

Senders that sign their requests retry after a failed answer, and Anthropic retries up to three
times. A message without `state` is not tracked, so without this step a retry posts again.

* New table `inbound_deliveries`: `endpoint_id`, `key`, `state` (`pending` or `done`),
  `received_at`. Primary key (`endpoint_id`, `key`). It lives in the database, so both replicas
  see it.
* Before `processEvent`, Teamster inserts the row as `pending`. On success it sets `done`. When
  `processEvent` fails and no destination received the event, it deletes the row, so the sender's
  retry can deliver. When at least one destination received it, the row is set `done` and the
  answer is still `502`: a retry would post a second copy to that destination.
* `processEvent` runs on a context the sender cannot cancel, so a sender that hangs up does not cut
  a post short and leave the claim to be released.
* The `key` is scoped to the endpoint: a key the program sets becomes `<endpoint>:<key>`, and a
  derived key hashes the endpoint name. Two endpoints never share a claim or a card.
* If the row exists as `done`, the event is not delivered again. If every event of the request
  is such a repeat, the answer is `200 {"status":"duplicate"}`.
* If the row exists as `pending`, another request is delivering the same event. The answer is
  `409`, and the sender retries later.
* Only outputs with a `key` and no `state` take part. An output without `key` is delivered every
  time. An output with `state` goes straight to the lifecycle tracking, which already makes a
  retried `open` update its card. Claiming it as well made a later `closed` with the same key
  answer "duplicate", so cards never closed.
* Rows older than 24 hours are removed. A `pending` row older than 10 minutes counts as
  abandoned, for example after a pod crash, and the next claim takes it over.
* Metric state `duplicate` in `teamster.webhook.receipts`.

## Endpoint names

* A name is a DNS label: `[a-z0-9-]`, 1 to 63 characters, lower case. It lives under
  `/webhook/universal/`, so it cannot clash with `/teamsv2/` or with plain `/webhook/universal`.
* A name cannot be changed after creation, because routes select on `teamster_inbound`. To rename,
  create a new endpoint, move the routes, and delete the old one.

## Plugin lifecycle

* The names of built-in plugins are reserved. An upload with such a name is refused. To change a
  built-in plugin, an admin copies it under a new name.
* A plugin version that an endpoint pins cannot be deleted. The answer names the endpoints.
* A new version is a new upload. An endpoint moves to it by an update of `plugin_version`. The
  update compiles the program and runs the samples, as an upload does.
* A built-in plugin can change only with a Teamster release. A release that changes a built-in
  plugin gives it a new version and keeps the old version, so pinned endpoints keep working.
* A sample has an optional `expect`: the universal payload or list of payloads it must produce.
  An upload runs every sample. If a sample fails to transform, or a result differs
  from its `expect`, the upload refuses the plugin. The same check runs in the unit tests of
  built-in plugins.
  `now` is allowed in programs. A sample whose program uses `now` cannot have an `expect`.

## Sender and permissions

* With the `bearer` verifier, the sender is the token and its creator, as on plain
  `/webhook/universal`. The token must be scoped to `universal`.
* With `standard-webhooks` or `hmac-sha256`, the sender has no token. Its creator is the
  endpoint's creator, as they are now. Teamster checks it with
  `AllowFor(creator, ActionUse, WebhookResource("universal"))` on every request, which is what
  the check of a scoped token's creator does (ADR 0077).
* Install, update and delete a plugin: admins only, because a plugin decides how foreign data
  becomes routed messages.
* Create, change and delete an endpoint: everyone who can use the universal webhook, as for
  access tokens. They see and change their own endpoints. Webhook admins and admins see all of
  them.

## Export and import

* `teamster export` carries installed plugins and endpoints, without secrets.
* `teamster import` creates an endpoint that needs a secret as disabled, until an admin enters
  the secret.
* An endpoint that pins a plugin version that is not installed is not imported. The import
  reports it and goes on with the rest.

## Admin UI, API and MCP

* Sidebar entry **Plugins**: the list (built-in and installed), install by upload or paste,
  show the document with its samples.
* Sidebar entry **Inbound endpoints**, next to Teams V2 webhooks: create from a plugin or inline,
  enter settings and the secret, enable and disable. The page shows the URL to give to the sender.
* Preview on the endpoint page: sample body and headers in (prefilled from the plugin's samples),
  universal output and `match_route` result out. The preview skips the verifier and says so. The
  `match_route` result is left out for a caller who may not view routing.
* API: `/api/webhook-plugins` and `/api/universal-endpoints` (CRUD) and
  `POST /api/universal-endpoints/{id}/preview`.
* MCP tools: `list_plugins`, `get_plugin`, `install_plugin`, `list_endpoints`, `get_endpoint`,
  `create_endpoint`, `update_endpoint`, `delete_endpoint`, `preview_endpoint`. Read tokens see the
  `list_` and `get_` tools only. The MCP tools never return a secret.
* Export and import (`teamster export`/`import`) carry plugins and endpoints without secrets.

## Observability

* `teamster.webhook.receipts` gets the states `invalid` and `ignored` and an attribute
  `endpoint`.
* Log lines name the endpoint and the plugin with its version, never the body or a header value.

## Later: WASM plugins

`kind: wasm` will run a module on wazero (Extism), for providers that need enrichment. The module
gets host functions for HTTP to hosts that the endpoint grants, and the verifiers stay in Go. The
plugin document, the endpoint record and the request flow above stay the same, so this is an
addition.

## Left to the builder

* Names of Go types and packages, and how the shared step after decoding is split out.
* The exact wording of error messages and UI labels, in English and German.
* If the admin pastes real headers into the preview, whether the preview also runs the verifier.

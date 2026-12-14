# 0113. Transform foreign senders at universal endpoints

* Status: Accepted
* Date: 2026-12-14

## Context

Some senders cannot be reshaped. Anthropic's webhooks carry their own JSON envelope and a Standard
Webhooks signature. Its Console offers no custom headers, so it cannot send `Authorization: Bearer`.
Such a sender cannot reach `POST /webhook/universal` today.

We want these senders to use the universal path, so that routing, templates and delivery stay as
they are. Production runs two replicas, so all state lives in the database. The previous release
must run against the new schema.

Three ways to do the mapping were open:

| | A: WASM plugins | B: jq programs, Go verifiers | C: built-in Go adapters |
| --- | --- | --- | --- |
| Installed at runtime | Yes | Yes, as data | No, a new provider needs a release |
| Enrichment (calls to other services) | Yes | No | Yes |
| Readable and previewable in the admin UI | No, a binary | Yes | Not applicable |
| Second engine for ad-hoc transformers | Yes | No | Yes |

## Decision

We will add `POST /webhook/universal/{endpoint}` (approach B). An endpoint has a name, a verifier
and an inline jq program. The request runs these steps:

1. Look up the endpoint. An unknown or disabled endpoint answers `404`.
2. Read the body (at most 1 MiB), verify it on the raw bytes, then parse it.
3. Run the jq program on `{body, headers, endpoint, settings}` with a time limit.
4. Check every output, then deliver each one through the normal universal path.

Verifiers stay Go code that we review: `bearer` (the existing access tokens),
`standard-webhooks` (the reference Go library) and `hmac-sha256` (one header, hex or base64).
Verification is security code, and a new verifier is a release on purpose. jq is the tool for JSON
to JSON, and ops people know it. Approach A comes later for providers that need enrichment, and
the endpoint record and request flow do not change for it. Approach C was dropped because it
cannot install at runtime.

Secrets of signed verifiers are sealed with a key of their own, `webhook.secret-key`, so that
endpoints work while the broker is off. Without the key, creating an endpoint with secrets fails
with `400` and an existing one answers `503`.

The reserved label `teamster_inbound` carries the endpoint name. The server sets it from
`UniversalEvent.Endpoint` and strips it from sender labels. An output must not set `recipients`,
`broadcast` or the label `teamster_recipient`.

For signed verifiers the sender has no token. It speaks for the endpoint's creator, and Teamster
checks `use` on `Webhook::"universal"` for that creator on every request (`403` if lost). With
`bearer` the token and its creator are the sender, as before.

### De-duplication

Senders retry after a failed answer. Only outputs without `state` are claimed in the table
`inbound_deliveries`, by (endpoint, `key`). Teamster puts the endpoint name in front of every key a
program sets (`shop:K`) and hashes it into derived keys, so two endpoints never share a card or a
claim. Outputs with `state` go straight to the lifecycle tracking, which makes a retried `open`
update its card. Claiming them as well was wrong: a later `closed` with the same key answered
"duplicate", so cards never closed.

| Claim for an output with `key` and no `state` | Result |
| --- | --- |
| No row | Insert `pending`, deliver, set `done` |
| `done` | Skip it. If every output is a repeat, answer `200 {"status":"duplicate"}` |
| `pending`, younger than 10 minutes | Another request is delivering: `409`, the sender retries |
| `pending`, older than 10 minutes | Abandoned (a pod crash): one replica takes it over |
| Delivery fails (`502`), no destination received it | Delete the row, so the retry delivers |
| Delivery fails (`502`), a destination received it | Set `done`: a retry would post there again |

An output without `key` is delivered every time. A sweep deletes rows older than 24 hours once an
hour.

## Consequences

* Two additive tables, `universal_endpoints` and `inbound_deliveries`, in both dialects. The
  previous release runs against them.
* gojq is a new dependency. The sandbox gives no environment, no `input`, no modules, and a
  timeout of `webhook.transform-timeout` (200 ms). Each output may be 256 KiB and one request 1 MiB,
  checked before encoding. At most `webhook.max-transform-outputs` (20) outputs per request.
* gojq has no memory cap. One built-in, a string repeat for example, can allocate about 2 GB and
  overrun the timeout by about 100 ms. The programs are written by endpoint managers, not by
  senders, so we accept this. The preview runs programs on demand, so preview access equals edit
  access.
* The `422` body carries the transform error. The jq input holds no secrets, but `settings` are
  visible to the program, so settings must never hold secrets.
* A `413`, and the `400` for an unreadable body, come before the signature check, because verifying
  needs the body. A caller can therefore learn that an enabled endpoint of that name exists, as a
  `401` instead of a `404` already shows. Unknown and disabled endpoints answer the same `404`.
* The verifiers ignore empty secret values, and the API refuses them when it saves.
* Later work builds on this record without changing it: plugins as packages, the admin UI, MCP
  tools and an Anthropic plugin.
* Rotating `webhook.secret-key` is out of scope. After a key change the secrets are entered again.

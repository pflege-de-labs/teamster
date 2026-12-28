# Architecture

Teamster is a single Go binary. It accepts alert webhooks and picks a Teams channel and an Adaptive
Card template for each event. Then it posts or updates the card through the Microsoft Graph API.
State lives in a SQL store: a local SQLite file by default, or a Postgres server for a deployment
that runs more than one instance. SQLite is the option with no other runtime dependency.

## Components

| Package | Responsibility |
| --- | --- |
| `cmd/teamster` | Entry point. Installs the signal handler and hands the resulting context to the command tree. |
| `internal/cli` | kong command tree and its wiring. `ServeCmd` is the default command: it opens the store, constructs the Graph client, serves HTTP and shuts down on cancellation. `completion` writes a shell completion script generated from the same model. |
| `internal/config` | Configuration schema (kong tags), XDG config file search paths, validation. |
| `internal/httpserver` | HTTP routing, webhook handlers, event processing, admin JSON API, the server-rendered admin pages, basic auth and request logging middleware. |
| `internal/httpserver/views` | templ components for the admin UI. The `*_templ.go` files beside them are generated and committed. |
| `internal/routing` | Selects a route for an event's labels. |
| `internal/templates` | Renders an Adaptive Card from a Go template plus event data, and describes that data for the editor's completion (`EditorVocabulary`). |
| `internal/logging` | Builds the `slog` logger from `log.*` and carries a request's logger in its context. See [Logging and errors](#logging-and-errors). |
| `internal/audit` | Records configuration changes: a `store.Store` decorator that emits an event per write, a `Recorder` that fans events out to sinks (database, JSON lines file, NATS JetStream), and the retention pruner. See [Audit trail](#audit-trail). |
| `internal/samples` | Remembers the label keys, label values and attribute keys incoming events carry, for editor completion. See [Editor completion](#editor-completion). |
| `internal/graph` | Microsoft Graph client: OAuth2 client credentials, list Teams and channels. It posts nothing: Graph does not let an application post or edit channel messages (ADR 0045). It also reads directory users and the organization app catalog, and installs the Teams app in a user's personal scope. Every app-only call retries while Graph throttles (429/503), waiting as long as `Retry-After` says, up to 30 seconds ([ADR 0085](adr/0085-pace-bot-connector-calls.md)). `BrokerClient` is the delegated-Teams half (ADR 0037): the same Graph endpoints, called with a per-request Entra bearer token instead of the app-only credential. |
| `internal/people` | Resolves an object id, UPN or mail address to a directory user, opens the bot's chat with them, installing the Teams app through Graph when allowed, and reconciles installs for the whole tenant. See [Installing the app for everyone](#installing-the-app-for-everyone). |
| `internal/bot` | Bot Framework Connector client: a second, separate OAuth2 client credentials flow. It starts channel posts, sends to a person's chat, and edits both. `CreatePersonalConversation` opens the bot's 1:1 chat with a user by Entra object id, which works only once the app is installed for them. Every call is paced and a throttled one retried; see [Pacing](#pacing), [Bot configuration](#bot-configuration) and [Inbound bot messages](#inbound-bot-messages). |
| `internal/store` | `Store` interface, its SQLite and Postgres backends sharing one adapter; `internal/store/migrations` owns the schema for templates, destinations, routes, recipients, webhook endpoints, access tokens, MCP tokens, active events, broker tokens and event samples. |
| `internal/models` | Shared data types: `Event` and its extensions, `Route`, `Template`, `Destination`, `Recipient`, `ActiveEvent`, `AccessToken`, `MCPToken`, `BrokerToken`, `EventSample` and the two webhook payload shapes. See [Events](#events). |
| `internal/httpserver/web` | Embedded static assets: icons, the web manifest, the Tailwind stylesheet built from `views/styles.css`, the page scripts, and the vendored libraries under `vendor/` (ADR 0031). |
| `internal/cryptutil` | AES-256-GCM sealing for the one thing this service encrypts at rest: the live Keycloak token behind delegated Teams/Channels (ADR 0037). |

Dependencies are injected through constructors: `store.NewSQLiteStore`, `graph.NewClient`,
`routing.New`, `samples.New` and
`httpserver.NewServer(cfg, store, graphClient, botClient, telemetry, sampler)`. Tests can therefore
exercise every component with a substitute. There is no package-level mutable state. `NewServer`
takes the unexported `messenger` and `botSender` interfaces and not `*graph.Client` and
`*bot.Client`. See [ADR 0002](adr/0002-messenger-interface.md).

## Constraints

Every feature works within these; the [roadmap](roadmap.md) points here.

* One static binary with its assets embedded. No separate frontend deployment.
* No runtime dependency on a CDN. A generator whose output is committed is allowed. templ and
  Tailwind work that way ([ADR 0008](adr/0008-templ-tailwind-admin-ui.md)). A library that the
  browser fetches at page load is not allowed. Vendored files go under
  `internal/httpserver/web/vendor/`, pinned in `manifest.json` ([ADR
  0031](adr/0031-vendored-browser-libraries-pinned-and-verified.md)).
* Logic lives in Go where there is a choice, because the coverage gate measures Go. The browser
  renders and does not decide.
* The admin API is the only way the UI reaches the service, so anything the UI can do is
  scriptable.

## Process lifecycle

`main` derives a context from `signal.NotifyContext` for SIGINT and SIGTERM, then calls
`cli.Run`, which parses the arguments and dispatches through `kong.Context.Run`. Commands receive
that context and the parsed configuration.

`ServeCmd` binds its listener before serving, so a bind failure is reported as an error. On
cancellation it calls `http.Server.Shutdown` with `server.shutdown-timeout` (default 15s) to drain
in-flight requests, then closes the store. A second signal kills the process outright. See
[ADR 0003](adr/0003-kong-commands-and-graceful-shutdown.md).

Teamster stops the worker of the event sampler (see [Editor completion](#editor-completion)) only
after that drain, so the worker samples the events that the drain delivers. Teamster then waits for
the worker before it closes the store. The last act of the worker is to write the counts that it
still holds, within five seconds.

That context reaches the database as well as the handlers. Every `store.Store` method takes a
context, so a cancelled request stops the query that it started, and a shutdown does not wait for a
query. A signal that arrives while the store is still opening ends the process cleanly. It does not
report a failure to start. See [ADR 0018](adr/0018-store-takes-a-context.md).

Connections are bounded by `server.read-timeout`, `server.write-timeout` and
`server.idle-timeout`, with the header deadline capped at ten seconds or the read timeout,
whichever is shorter. Without them a slow client holds a connection indefinitely. The write timeout
has to exceed `graph.timeout-sec`, or a handler waiting on Microsoft Graph is cut off before Graph
itself gives up.

The server deliberately sets no `BaseContext`. The only useful context there is the one that a
signal cancels. That context cancels every in-flight request when SIGTERM arrives, and the draining
shutdown exists to prevent this. Request contexts therefore stand alone, and shutdown waits for the
handlers instead of interrupting them.

## Deployment

The container image is built multi-stage: the `golang` image that the `Dockerfile` pins compiles a
static binary with `CGO_ENABLED=0`, and the runtime stage is
`gcr.io/distroless/static-debian12:nonroot` running as uid 65532. Configuration is mounted at
`/etc/xdg/teamster/config.yaml`, the system-wide XDG path that the binary already searches. The
SQLite file lives in the `/data` volume. See [ADR 0004](adr/0004-container-image.md).

Images are published to `ghcr.io/<owner>/<repo>` for `linux/amd64` and `linux/arm64`. Every CI
build is tagged with its short commit sha. The binary inside reports
`git describe --tags --always --match 'v[0-9]*'` of that commit as its version, which names the
last release and the distance from it. Branches and pull requests get moving tags
([ADR 0005](adr/0005-image-tagging-and-promotion.md)).

CI scans every image that it pushes from `main`, and every release image, with Trivy. It reports the
findings and the SBOMs of the image to SecObserve against the exact digest that it just built. A
failed upload warns and does not fail the build. CI does not scan pull requests, including
same-repository pull requests that push an image. CI reports a release under its own SecObserve
branch, named after the tag, and does not fold it into the branch of `main`. See [ADR
0024](adr/0024-trivy-image-scanning.md).

A release rebuilds from the tag after it re-runs lint and tests, so the version and labels describe
the release. All tags of a release share the digest of that one build. The image carries SPDX SBOM
and SLSA provenance attestations, and cosign signs it by digest. The released binaries ship
per-binary SBOMs under a signed `checksums.txt`. `:latest` only moves forward, to the newest stable
release. See [ADR 0006](adr/0006-release-rebuild-sbom-signing.md).

The image, binary, chart and SecObserve steps, and the Go checks, are reusable workflows from
[pflege-de-labs/github-workflows](https://github.com/pflege-de-labs/github-workflows), pinned by
commit. Signatures therefore name the shared workflow, with teamster as the calling repository.
These stay in the own workflows of teamster, because only teamster needs them: the tests against
Postgres and NATS, the vendored-library check, the refusal checks of the chart, and the docs branch
of a release. See [ADR 0090](adr/0090-ci-and-release-use-shared-workflows.md).

The user documentation is a Hugo site. It is built from the `pages` and `pages-vX.Y` branches, and
GitHub Pages serves it from `gh-pages`, with one directory per minor release and `dev/` for `main`.
The release workflow creates the branch of a minor from `pages` after the first release of that
minor is published. Each version is English at its root and German under `de/`. See [ADR
0080](adr/0080-publish-user-docs-as-a-versioned-site.md) and [ADR
0081](adr/0081-user-docs-in-english-and-german.md).

### Kubernetes

The Helm chart in [charts/teamster](../charts/teamster) deploys the image. The chart is published as
an OCI artifact to `ghcr.io/pflege-de-labs/charts`. The deployment shape follows from
`database.driver`. For `sqlite`, the chart creates a StatefulSet whose `volumeClaimTemplate` carries
`/data`. For `postgres`, it creates a Deployment, which keeps nothing locally.

A sqlite release is one pod, because SQLite takes a single writer. It rolls with `Recreate`. A
postgres release has as many pods as you ask for. It rolls with `maxUnavailable: 0` and a surge pod.
When the release has more than one pod, it gets a PodDisruptionBudget (`pdb.enabled`). The chart
deploys no Postgres of its own, because a bundled single-pod database is less available than the
StatefulSet that it replaced. The chart reads the secret that an operator or provider already made
through `database.postgres.passwordFrom`.

Configuration follows the precedence that the binary implements. The chart renders the config file
into a Secret and mounts it at `/etc/xdg/teamster/config.yaml`. The webhook token, the admin login
and the Graph and OIDC client secrets arrive as `TEAMSTER_*` environment variables from a second
secret. This works because the binary honours an environment variable when no config file sets that
key, so those four stay out of the file. The chart hashes both secrets into pod annotations, so a
changed value rolls the pod.

The service is published through an Ingress or a Gateway API `HTTPRoute`. `extraObjects` carries
anything else that a deployment needs. The chart merges labels as maps: `commonLabels`, then the own
`labels` of a component, then the fixed labels of the chart. Each one overwrites the one before, and
none of them reaches a selector. A secret written into `config.settings` is a render-time error,
because a config file value beats the environment variable that carries it. See [ADR
0023](adr/0023-chart-deploys-either-shape.md).

For the audit export, the chart can declare the JetStream stream, durable consumers and an `Account`
as NACK resources (`nack.*`, off by default). The chart takes the name and subjects of the stream
from `config.settings.audit.nats`, so the stream always captures what teamster publishes. The chart
refuses `nack.*` together with `audit.nats.create-stream`, so only one of them manages the stream.
NACK's CRDs and controller are a prerequisite that the chart does not install. See [ADR
0079](adr/0079-the-chart-declares-the-audit-stream-through-nack.md).

Gateway API mode renders up to two `HTTPRoute`s along the same trust boundary that the server draws.
`httpRoute.external` carries the self-authenticating paths (`/webhook/*`, `/teamsv2/*`,
`/bot/messages`). `httpRoute.internal` carries the admin UI and API, which session and basic auth
protect.

`httpRoute.internal` is off by default. While it is off, the rule set of `httpRoute.external` folds
in the catch-all of `httpRoute.internal`, so one route reaches everything. This is the original
behaviour of the chart, kept as the default. If you enable `httpRoute.internal`, the two routes
split onto their own `parentRefs` and hostnames. This lets the admin interface sit behind a private
Gateway listener while the webhooks stay reachable from the internet.

The fallback runs one way only. If you enable `httpRoute.internal` without `httpRoute.external`, the
webhooks are not exposed. Ingress mode keeps its single-resource, all-paths shape. The split is
Gateway API only. See [ADR 0033](adr/0033-split-httproute-external-and-internal.md).

Under such a split the host of the admin UI is not the host of the webhooks. The URLs that the admin
UI hands out to senders therefore start with `server.webhook-url`. If that is empty, they use the
scheme and host of the request ([ADR 0093](adr/0093-configurable-webhook-url.md)).

## Request flow

```text
POST /webhook/alertmanager        POST /webhook/universal
            │                                │
            └──────────► webhookAuth ◄───────┘
        (Authorization: Bearer, else X-Teamster-Token;
         webhook.token or an access_tokens digest)
                                 │
                    normalize to models.Event
                                 │
              key (payload value, else deriveKey: SHA-256 of
              source + URL + time + sorted labels)
                                 │
          samples.Observe (non-blocking; labels, attribute keys)
                                 │
                      routing.Plan(ev.Labels)
                                 │
                 one Delivery per target, kind=channel
                      or kind=recipient (0-2 per route)
                                 │
                    delivery.TemplateID set?
                  yes │                  │ no
         store.GetTemplate        ev.Title/Text/Card
      templates.RenderMessage    (templates.RenderText
                  │               sanitizes Text; Card
                  │               passed through as-is)
                  └────────┬─────────┘
                    title, text, card
                                 │
              ┌──────────────────┴───────────────────┐
         kind=channel                          kind=recipient
    store.GetDestination                    store.GetRecipient
    text as sanitized HTML             text via templates.ToMarkdown
              │                                      │
   ┌──────────┴──────────┐              ┌────────────┴────────────┐
 open                closed           open                   closed
   │                    │                │                       │
 card known?        card known?      message known?          message known?
 yes → bot edit     yes → bot edit     yes → bot.Update       yes → bot.Send
 no  → bot post          + delete row  no  → bot.Send              + delete row
```

A delivery whose route has no `TemplateID` renders from the own `Title`/`Text`/`Card` of the payload
instead of a stored template. `/webhook/universal` gives this fallback to a sender that already
knows what it wants to say. A route with a template always renders through it. Teamster reads the
own fields of the payload only when the route has no template. See [ADR
0036](adr/0036-direct-content-when-a-route-has-no-template.md).

A route names up to two targets, so one route produces up to two deliveries. Teamster claims, sends
and records each delivery on its own. A chat close **sends** and does not edit. An edit in Teams
does not re-notify, and the person on call must always get a notification for a close. A repeated
open edits, for the opposite reason. See [ADR 0026](adr/0026-alerts-in-a-persons-chat.md).

The chat side runs on a `chatTarget`. It holds the key that the claim rows are stored under, the
conversation reference, and callbacks. The callbacks set or clear the blocked flag on the row that
the chat came from. `sendToChat` and `sendToChatOnce` claim, send and edit against a target, and
never ask who it belongs to. The target of a linked recipient is keyed by the recipient id
(`recipientChat`). `closeEvent` finds the target of a row again with `chatForKey`.

A close walks the rows that the open left, not the routes of today. When no route delivers to a chat
or a channel any more, `unroutedClose` closes the message with the default template of the source.

The diagram above shows `State` in `{open, closed}`. Only these values put a message through the
claim protocol. An empty `State` takes a third, untracked path. Teamster renders the message and
resolves the destination or recipient. Then it makes one channel post or `bot.SendMessage`, without
conditions. Teamster claims nothing and writes nothing to `active_events`, because there is no
lifecycle to track. A repeat post is therefore a second message and not an edit of the first. This
is the general case of `/webhook/universal`. `processEvent` switches on the state: `closeEvent` for
closed, the claim protocol for open, and one-shot delivery otherwise. See [ADR
0035](adr/0035-a-message-without-a-status-is-delivered-once.md).

Handler errors map to these statuses:

* `400` for malformed JSON, an unknown universal `state` or more recipients than
  `webhook.max-recipients`.
* `401` for a missing or unknown token (with `WWW-Authenticate: Bearer`).
* `503` when the token lookup itself fails.
* `502` when routing, rendering, the store or the Bot Connector fails.

`POST /webhook/universal/{endpoint}` answers more: see [Universal endpoints](#universal-endpoints).

### Addressed messages

A route that delivers to the people a message names produces one unexpanded `addressed` delivery
([ADR 0062](adr/0062-a-route-may-deliver-to-the-people-a-message-names.md)). For an open or one-shot
event, `processEvent` hands the plan to `expandAddressed`
([ADR 0063](adr/0063-a-message-names-its-recipients.md)):

* The addresses are `models.AddressesOf(ev)`: `UniversalEvent.Recipients`, else the
  `teamster_recipient` label split on commas, trimmed and deduplicated without regard to case.
* Teamster resolves each address once per event through the `peopleFinder` that `WithPeople`
  injected. That is `people.Finder`, a `Resolver` and an `Installer`, which `ServeCmd` builds
  whenever the bot is configured. `Ensure` can install for a person without a chat while the
  per-request `bot.inline-install-budget` lasts, and only with `bot.global-install` on.
* A permanent failure (`people.Reason`) becomes an `undelivered` entry and a `teamster.deliveries`
  outcome named after the reason. A transient one fails the request.
* Every person reached becomes a copy of the delivery with `PersonID` set. Two addresses for one
  person are one delivery, which keeps both in `Addresses`. Without a finder the delivery stays
  unexpanded and fails with `errNoBotConfigured`.

`deliverEvent` delivers channels and linked chats one after the other. It delivers the people in
parallel, at most `webhook.fanout-concurrency` at a time. `deliverToPerson` renders with
`.Recipient` set to the directory user and their profile (`templates.PersonOf`). It renders from the
copy of the event that `personalEvent` makes. In that copy, the recipients, the `teamster_recipient`
label and the alerts of an Alertmanager group are narrowed to the ones that name this person or
nobody ([ADR 0086](adr/0086-a-personal-message-names-only-its-recipient.md)). Then it sends through
`sendToChat` or `sendToChatOnce` on a `personChat`. The claim key is `aad:<oid>`, and the blocked
flag is on `directory_users` ([ADR
0064](adr/0064-chat-claims-for-people-share-the-recipient-table.md)). Teamster reports a person who
blocked the bot as `blocked`. It does not fail the request.

`writeReport` answers 200 `ok` when nothing is undelivered. It answers 200 `partial` with the list
when some were delivered, 422 `undelivered` when none were, and the error otherwise. `closeEvent`
needs no recipients. `chatForKey` resolves an `aad:` row to the directory user.
`recipientDeliveryFor` renders it with the first addressed delivery that the plan still has, from
the own copy of the closing event for the person. A linked chat is a subscription, so it renders the
whole event. It takes `.Recipient` from the directory when the directory knows its object id.

`deriveKey` hashes the sorted, lower-cased recipients after the labels, and only when the list is not
empty, so every other derived key is unchanged.

### Events

`models.Event` is what every webhook is normalized to
([ADR 0056](adr/0056-events-not-alerts.md)). Its core is what every source has: `Source`, `Key`,
`State`, `Labels`, and the direct content `Title`, `Text` and `Card`. Whatever only one source
knows sits in a typed extension that is nil for every other source:

* `Alertmanager *AlertmanagerEvent`: the notification's `Alerts`, `Receiver`, `GroupKey`,
  `GroupLabels`, `CommonLabels`, `CommonAnnotations` and `ExternalURL`. `Annotations`, `StartsAt`,
  `EndsAt` and `GeneratorURL` are filled only for a group of one alert.
* `Universal *UniversalEvent`: `Attributes`, `Time`, `URL` and `Endpoint`. `Endpoint` is the
  universal endpoint the event arrived at, set by the server and never by a body.
* Teams V2 has no extension. Its raw body is `.Payload`.

`State` is `open`, `closed` or empty. The Alertmanager handler turns one notification into one
event. The key is the SHA-256 of the source and `groupKey`, and the labels are `commonLabels`. The
`firing` status of the notification maps to open, `resolved` to closed and any other status to
empty. A resolved alert also closes a card that an earlier release left under its fingerprint ([ADR
0084](adr/0084-an-alertmanager-notification-is-one-event.md)). The universal handler takes `state`
as sent and refuses any other value with `400`. `Key` is the key of the payload. If the payload has
none, `Key` is `deriveKey`: the hash that the fingerprint used, over source, URL, time and sorted
labels.

Templates see the event as `.Event`. A template whose `sources` pin one webhook reads its extension
directly. A template for any source guards each extension with
`{{ with .Event.Alertmanager }}…{{ end }}`, because text/template fails on a field of a nil pointer.
`templates.DefaultTitle`, `templates.Default` and the palette snippets are written that way, and
`models.AttributesOf` gives Go code the free-text map of whichever extension is present.

### Channel delivery

Channel cards go through the bot, behind `ChannelTransport` (`channels.go`). Graph does not let an
application post or edit channel messages. The exceptions are migration and `policyViolation`. See
[ADR 0045](adr/0045-channel-delivery-through-the-bot.md).

* **Post:** `POST {serviceUrl}/v3/conversations` with `isGroup` and `channelData.channel.id`,
  which answers with a conversation id and an activity id. The claim completes with both:
  `message_id` holds the activity id and `conversation_id` the conversation.
* **Edit:** `PUT {serviceUrl}/v3/conversations/{conversation_id}/activities/{message_id}`.
* **Service URL:** comes from the team's `bot_teams` row, else `bot.service-url`. The tenant is the
  row's, else `bot.tenant-id`, else `graph.tenant-id` for a multi-tenant bot.
* **One message:** HTML is converted with `templates.ToMarkdown`, as for a chat.
  * A post without a card is text only.
  * With any card, the title, the text and every further card fold into the first card.
  * Every activity carries `summary`, the line the activity feed shows: the title, or else the
    first line of the text. Without it a card-only post previews as `Card`. See
    [ADR 0057](adr/0057-channel-posts-carry-a-feed-summary.md).
  * The Connector refuses a new channel conversation whose activity Teams would split, with
    `Activity resulted into multiple skype activities`.
  * Beside plain text, the "no template" hint is a line of text rather than a card. See
    [ADR 0049](adr/0049-a-channel-post-is-one-teams-message.md).
* **A card with an empty `conversation_id`** was posted through Graph by an earlier release and
  cannot be edited. A repeated open forgets it and posts its successor; a close only forgets it.
* **A Connector `403`** is reported as "is the Teams app installed there?".
* **Without the bot**, `NewServer` gets no transport and every channel delivery fails with that
  reason. The claim lease is three times `bot.timeout-sec`, at least 30 seconds.
* **A Connector `403`** is counted as `app_missing` in `teamster.deliveries`, and
  `teamster.destinations.without_app` counts destinations whose team has no `bot_teams` row.

### Install state

`installStates` (`install_state.go`) answers *installed*, *missing* or *unknown* for a set of teams:

* A `bot_teams` row means *installed*.
* Without a row, when the bot is configured, Graph is asked:
  `GET /teams/{id}/installedApps?$expand=teamsAppDefinition($expand=bot)`, matched on
  `bot.id == bot.client-id`, which needs `TeamsAppInstallation.ReadForTeam.All`. Paging follows
  only links under `graph.base-url`, for at most ten pages. At most eight lookups run at once,
  and the caller waits at most five seconds. A late answer still lands.
* A team Graph finds becomes a `bot_teams` row with an empty service URL, so replicas share it and
  delivery uses `bot.service-url` for it. An install event later fills in the URL.
* A team Graph does not find is remembered as *missing* in memory for `directoryTTL`.
* A Graph error, usually the permission not being granted, is *unknown*.

It feeds four places:

* the `install_state` field on `/api/graph/teams` and `/api/graph/my-teams`, which `pickers.js`
  groups into optgroups, with a hint under the field
* the destination badge on `/admin`
* `app_missing` on destination nodes in the routing graph
* `/admin/teams`

The page lists every team a destination names or the directory offers, in three groups: used by
destinations but not installed, installed, and other. Each shows its destinations and routes, and
when the bot last heard from it.

Teamster reads a token from `Authorization: Bearer`, or else from the older `X-Teamster-Token`
header. The token must match either `webhook.token` or an access token issued at `/admin/tokens`.
Teamster looks the token up by its SHA-256 digest in `access_tokens`. It writes `last_used_at` at
most once an hour. An unset `webhook.token` never matches. `safeEquals("", "")` holds, so Teamster
refuses an empty credential before any comparison. It logs each refusal with its reason and counts
it as `refused`.

Teamster checks a scoped token once more, in Cedar ([ADR
0077](adr/0077-scoped-tokens-answer-to-their-creator.md)). The scope of the token is a generated
policy:
`permit (principal == Token::"<id>", action == Action::"use", resource == Webhook::"alertmanager")`.
Teamster rebuilds the creator from the user registry, with the roles and groups of their last
sign-in. It asks whether the creator can `use` the webhook. Both checks must pass, so revoking the
creator revokes the token. Teamster refuses a disabled or unknown creator, and the configured local
admin answers as admin. A refusal is a `403`, counted as `forbidden`. An unreadable snapshot or
registry is a `503`. Scoped tokens keep their digest in `scoped_token_hash`. Their `token_hash`
holds a placeholder that no digest equals. The previous release matches `token_hash` alone, so it
refuses these tokens and does not admit them unscoped. See [ADR
0044](adr/0044-webhook-access-tokens.md).

An MCP token is a different credential, in `mcp_tokens` ([ADR
0106](adr/0106-mcp-tokens-answer-to-their-creator.md)). It is `tmcp_` and 256 random bits. Teamster
stores it as a SHA-256 digest and mints it at `/admin/tokens` while `mcp.enabled` is on. `mcpAuth`
reads `Authorization: Bearer` only and looks the digest up. It rebuilds the creator with
`tokenCreator`, as for a scoped webhook token. Then it serves the request as that user, with `via`
set to `mcp`. A disabled or unknown creator is `403`, and an unreadable registry is `503`. The
`access` of the token (`read` or `write`) and `mcp.read-only` only narrow what the creator can do.
Names are unique per creator. While `mcp.enabled` is on, `authorize` lets any signed-in principal
reach `/admin/tokens`, `/admin/tokens/mcp/new` and `/admin/tokens/mcp/delete`, and the handlers
scope the list. Teamster audits minting and revoking.

While `mcp.enabled` is on, the official Go SDK serves `/mcp` in stateless mode behind `mcpAuth`
([ADR 0107](adr/0107-mcp-endpoint-over-the-admin-api.md)). Each tool calls `callAPI`. It runs the
matching `/api` request in process through `authorize(adminMux)` as the creator of the token. Cedar,
grants, validation and audit are therefore those of the admin API. `callAPI` admits `/api/` paths
only, with a clean path. It refuses a write unless the token is `write` and `mcp.read-only` is off.
Otherwise only view actions and exactly `GET /api/samples` pass. `apiPath` refuses an id that is
empty, contains `/`, or is exactly `.` or `..`. Each tool must hit its own mux pattern. Teamster
does not offer write tools to a token that cannot write. It counts calls in
`teamster.mcp.tool_calls{tool,outcome}`.

Teamster checks the naming of people before it routes anything ([ADR
0082](adr/0082-naming-people-takes-permission.md)). `authorizeWebhook` returns a `sender`: the token
and, for a scoped token, its creator. `authorizeAddresses` collects `models.AddressesOf` over the
request's events, a whole Alertmanager batch at once. Without addresses there is nothing to ask.
Otherwise:

* Teamster refuses a sender without a creator (`webhook.token`, a token from before scopes).
* `AllowTokenMessage` asks for `message` on `People::"*"`. The token's message level is a second
  generated policy, `token:<id>:messages`, permitting `action in Action::"<level>"`, and the creator
  must hold the action too.
* If that fails, `messageSelf` applies. Every user holds it through a base policy, and only tokens
  with a message level do. Every address must then resolve, through `people.Resolve`, to the object
  id of the creator. That is `users.object_id` from the last sign-in, or else the `aad_object_id` of
  the linked recipient. An address that resolves to nobody is not the creator. A lookup that fails
  for a reason that a retry can fix answers `502`.

A refusal is a `403` counted as `forbidden`, and nothing is delivered.

A broadcast (`"broadcast": true`) asks for `broadcast`, above `message`, instead
([ADR 0083](adr/0083-broadcasts-run-in-the-background.md)). `startBroadcast` plans the event and
sends its channel and linked-chat deliveries at once. It stores the event and its addressed
deliveries as JSON in `broadcasts`, then answers `202`. `runBroadcasts` runs on every replica
that has a bot:

```text
every 5s ─► NextBroadcast (oldest requested, or running with a heartbeat > 2m old)
          ─► ClaimBroadcast (CAS on state and heartbeat)
          ─► audience: reachable directory users + linked recipients unknown to the directory,
             sorted by key (aad:<oid> | rcp:<id>), from the cursor on
          ─► per chunk of 25: deliverOnce per person and addressed delivery,
             webhook.fanout-concurrency at a time
          ─► HeartbeatBroadcast (cursor, counts; false = taken over, stop)
          ─► FinishBroadcast (done | failed)
```

If the store fails while Teamster records progress, the broadcast stays running, so another replica
takes it over once it is stale. Finished broadcasts are pruned after 30 days.

### Teams V2 webhooks

A second ingest path answers the URL that a Microsoft Teams webhook used to have. A sender that
points at a Power Automate webhook moves by changing one URL. The sender itself stays as it is.

```text
POST /teamsv2/{team}/{channel}/{token}
            │
   store.GetWebhookEndpointBySlug  ── not configured ──► 404
            │
   SHA-256 of the token vs the stored digest ── mismatch ──► 401
            │
   teamsv2.Parse: V2 envelope | plain text | legacy MessageCard
            │
   processEvent: labels teamster_source, teamster_team, teamster_channel (teamster_receiver for Alertmanager)
            │
   routing.Plan ── linked route + any further matching roots ──► deliverOnce each ──► 200 | 502
            │
   no linked route (previous release)? ── post to endpoint.DestinationID, as given ──► 200
```

Teamster routes the message like any other ([ADR 0094](adr/0094-a-teams-v2-message-is-routed.md)).
The URL slugs become the labels `teamster_team` and `teamster_channel`. Teamster strips these labels
from every other source. Each endpoint has a linked route (`routes.webhook_endpoint_id`), which
Teamster writes with the endpoint in one transaction. The routes page locks the selector, target and
template of the route. The route keeps its children from replacing it (`no_greedy_children`), so a
greedy child cannot silence the own channel of the endpoint ([ADR
0096](adr/0096-a-route-can-keep-its-children-from-replacing-it.md)). A startup reconcile backfills
missing routes and repairs routes that the previous release edited. It also sets that flag on routes
linked before the flag existed, and removes orphaned routes.

An endpoint can name a template. It renders with `.Event` set to the parsed message and `.Payload`
set to the raw body as decoded JSON. An endpoint without a template sends the payload as it came,
followed by the hint card from [Messages](#messages). Teamster delivers through the linked route, or
straight to the destination when there is none. The hint of a card links to the form of that
endpoint. A text-only message has no card, so its hint links to the templates panel. See [ADR
0040](adr/0040-teams-v2-endpoint-templates.md). The event has no extension and no state, so nothing
is written to `active_events` and there is nothing later to update or close.

An endpoint names a `Destination` and not a Team and a channel of its own. It therefore inherits the
Teams picker that filled the destination and the grants that bound who can choose it. The token is
per endpoint, and Teamster stores only its SHA-256 digest. Teamster shows the token once, in the
answer to the post that generated it. Rotating the token is its own form. The URL starts with
`server.webhook-url`, or with the scheme and host of the request. See [ADR
0030](adr/0030-teams-v2-compatible-webhooks.md).

### Universal endpoints

`POST /webhook/universal/{endpoint}` puts two steps in front of the universal path: a verifier and a
jq transformer. A foreign sender that signs its body and cannot send `Authorization: Bearer` can
use it ([ADR 0113](adr/0113-transform-foreign-senders-at-universal-endpoints.md)). `handleInbound`
in `internal/httpserver/inbound.go` runs these steps:

1. Look up the endpoint by name. An unknown, invalid or disabled name answers the same `404`.
2. Read at most `maxTransformBytes` (1 MiB): `413` if more.
3. Verify the raw bytes, before any parse (`internal/inbound/verify.go`). `bearer` runs the
   existing token check. `standard-webhooks` uses the Standard Webhooks reference library, and
   `hmac-sha256` compares one header in constant time. A failure answers `401` and a missing
   `webhook.secret-key` for an endpoint with secrets answers `503`. A signed sender has no token,
   so `use` on `Webhook::"universal"` is checked for the endpoint's creator on every request: `403`.
4. Parse the body (`400` if it is not JSON) and run the program (`internal/inbound/transform.go`).
   The input is `body`, lower-cased `headers`, `endpoint.name` and `settings`. Removed headers are
   `authorization`, `proxy-authorization`, `cookie`, `x-teamster-token` and the verifier's
   signature headers. The body is decoded with `UseNumber`, so numbers past 2^53 keep their digits.
5. Check every output before delivering any: strict decode into `UniversalWebhookPayload`, no
   `recipients`, `broadcast` or `teamster_recipient`, string label values, at most
   `webhook.max-transform-outputs`, 256 KiB each and 1 MiB together. A refusal answers `422` with
   the error.
6. Build each event as `handleUniversal` does (the step both handlers share is `universalEvent`),
   set `UniversalEvent.Endpoint`, and deliver through `processEvent`. `processEvent` turns the
   endpoint into the label `teamster_inbound`. `models.WithSourceLabel` strips that label from
   sender labels. A key the program sets becomes `<endpoint>:<key>` in `.Event.Key`, and
   `deriveKey` hashes the endpoint into the key of an output without one, so two endpoints never
   share a card or a claim.

gojq runs in-process with no environment, no `input`, no module loader and a timeout of
`webhook.transform-timeout`. It has no memory cap, so the program authors are trusted: endpoint
managers write them, and `POST /api/universal-endpoints/{id}/preview` runs one on demand.

De-duplication claims only outputs with a `key` and no `state`, in `inbound_deliveries`
(`endpoint_id`, `key`, `state` `pending` or `done`, `received_at`). A `done` row skips the output,
and when every output is skipped the answer is `200 {"status":"duplicate"}`. A `pending` row
younger than 10 minutes answers `409`. An older one is abandoned, and one replica takes it over.
A delivery that fails (`502`) deletes its row when no destination received the output, and sets
it `done` when one did, because a retry would post there again. `processEvent` runs on a context
the sender cannot cancel, so a hang-up does not cut a post short. Outputs with `state` skip the
table: the card claims of `processEvent` already make a retry an update. `sweepInboundDeliveries` in
`internal/cli/serve.go` deletes rows older than 24 hours once an hour.

Statuses: `200` (delivered, `ignored` for zero outputs, `duplicate`), `400`, `401`, `403`, `404`,
`409`, `413`, `422`, `503`, and the delivery errors of `handleUniversal` such as `502`.
`teamster.webhook.receipts` counts with `source=universal`, the `endpoint` and a state. `refused`,
`forbidden`, `invalid`, `ignored` and `inflight` count the request. `received` and `duplicate`
count each output, so one request can add to both.

The admin API manages the endpoints. `GET` and `POST /api/universal-endpoints`, and `GET`, `PUT` and
`DELETE /api/universal-endpoints/{id}`, answer in snake_case JSON. A secret is write-only: the
response lists `secret_names`. `PUT` replaces `settings` and `transform`, keeps the stored secrets
when `secrets` is omitted, and drops them when the verifier becomes `bearer`. `name` cannot change.
`POST /api/universal-endpoints/{id}/preview` takes a sample `body` and `headers`, runs the program
without a delivery, a claim or a signature check, and answers `payloads` and `matches`, one
`POST /api/routing/match` answer per output. `matches` is left out unless the caller may `view`
`Routing`, the check `POST /api/routing/match` itself takes. `authorize` maps every one of these
paths to `use` on `Webhook::"universal"`, and the handlers show and change only the endpoints of the
caller, as for access tokens, or all of them for a webhook admin.

`webhook.secret-key` seals the secrets with `internal/cryptutil`, with the endpoint ID as AAD. It is
separate from the broker key, so the broker can be off while endpoints work.

## Authorization

A session carries the roles that the claim named, mapped one to one by name and stored on the
session row. Every role becomes a parent of the Cedar principal, including roles that this build has
never heard of. A deployment that defines its own role and writes a policy for it gets that policy
applied. A role that no policy mentions grants nothing. `admin`, `editor` and `viewer` are the three
roles that the shipped policies define. `auth.default-role` fills in when the claim names none of
them. Without a default role the user holds no Teamster role, and every request answers `403`. When
a browser asked for a page, the answer is a page that tells the user to ask an administrator.

`internal/authz` holds the rules as Cedar policies embedded in the binary. It evaluates them
in-process with `cedar-policy/cedar-go`. Roles nest through Cedar entity parents, so an admin is an
editor and an editor is a viewer. Actions nest the same way, through action entities. `read` is part
of `view`. `create`, `update`, `delete` and `attach` are part of `edit`. `share` and `transfer` are
part of `own` alone, which no role is given.

Local groups are entities in that snapshot. `Group::"<id>"` and `IdpGroup::"<name>"` have as parents
the groups that list them. The `User` principal of a request has as parents its roles, the groups
that list its subject, and an `IdpGroup` for every group that the provider claim of its session
named. `in Group::"x"` therefore walks nesting and provider groups alike. Group writes bump the
generation and write their audit row in the same transaction. Adding a member refuses a cycle, in a
serializable transaction. See [ADR 0074](adr/0074-local-groups-and-provider-groups.md).

Every admin form that names a principal renders `principalPicker`. This is one `<select>` of users,
groups, provider groups and roles whose values are `type:id`. `web/principal-picker.js` enhances it
into a search box. Each form offers its own kinds. The group form leaves out the group itself and
roles. A collapsed "Someone not listed" block posts `other_type` and `other_id`. Handlers read all
of it through `principalFromForm`, which also accepts `principal_type` and `principal_id` for the
JSON APIs and the revoke buttons. See [ADR 0109](adr/0109-principals-with-one-searchable-picker.md).

The options hold the first `usersPageSize` users. When that page is full, the select carries
`data-search-url`. Typing then asks `GET /admin/principals?q=` for up to 20 more, which the script
adds as options. `mayPick` lets in admins, editors and anyone who holds a grant. Names in grant,
level and member lists come from `ListReferencedUsers`, the users that a grant or membership names.
They therefore do not depend on that page. See [ADR
0111](adr/0111-look-up-principals-past-the-first-page.md).

A group's page has three sections: members, what the group may do, and who may manage it. `whatMay`
answers the middle one from the authorizer, for a synthetic principal whose `Groups` holds the group
and whose `Subject` is empty. It takes the reasons from `ExplainedPolicy`. It costs records times
actions `AllowFor` calls and one `ListPermissions` per view. It lists only records that the viewer
can read, and it lists the levels only to admins. The hub reads `?grant_to=type:id` to preselect its
picker; `principal` belongs to the check tabs' pickers. See [ADR
0110](adr/0110-answer-access-questions-with-the-authorizer.md).

Records carry their own permissions. A `permissions` row holds the actions of one principal on one
template, destination, route, webhook endpoint or group, or on the collection, where `create` is
granted. The snapshot renders each row to a Cedar `permit` with the cedar-go AST, so ids cannot
inject Cedar syntax. An `own` row makes an owner. Creating a record writes the creator's `own` row
in the same transaction, and deleting it deletes its rows.

Handlers check the record that they touch (`mayRecord`), and `read` filters lists. For a list of
record endpoints, `authorize` lets a principal through when the role policies refuse it but some
grant names it. Teamster watches that request. If an answer comes without a record check, Teamster
logs and counts it. A grant of `attach` on a destination is the delivery scope of the grant holder
for it. The `attach` of a role is not. Sharing takes `share`, ownership takes `transfer`, and nobody
grants more than they hold. See [ADR
0075](adr/0075-own-and-share-records-through-generated-policies.md).

The webhooks are resources too: `Webhook::"alertmanager"` and `Webhook::"universal"`, both in
`Webhook::"*"`. `use` is sending to one. Editors can use both. Anyone else needs a `use` grant on
one webhook or on `*`. `administer` on `*` makes a webhook admin.

`/admin/access` is open to admins and anyone who holds a grant, and the nav offers it to the same
people. That is everyone who can `share`. No role policy gives `share` to anyone but admins, so it
comes from a grant row, including the grant row of an owner. The row names the user, one of their
groups or provider groups, or their role. The page is the place to share records across a class. It
has a picker of what they can `share`, a batch grant that is all or nothing in one transaction, and
the grants on those records ([ADR 0088](adr/0088-open-the-access-page-to-whoever-may-share.md)).

The admin sections of the page are webhook levels, every grant, the policies in force, and the
access check. The access check answers with the deciding policies of Cedar. The page has two tabs.
"Who can ...?" (`whoCan`) lists every signed-in, non-disabled user, read page by page, optionally
narrowed to one principal. "What may ... do?" (`whatMay`) answers for a user, group, provider group
or role. Both build reasons with `reasonsFor`. `/admin/me` shows anyone who is signed in their own
roles, groups, webhooks and the records shared with them. See [ADR
0076](adr/0076-webhook-permissions-and-access-overviews.md).

The policies and entities are an immutable snapshot that `authz.Engine` hands out. The single row in
`authz_generation` versions it. `authorize` reads the generation once per request. When the
generation moved, the engine rebuilds the snapshot from the model of the store, once. Every check in
the request then answers from that snapshot. A change that the model depends on bumps the generation
in its own transaction, so every replica sees it on its next request. An unreadable generation fails
closed with `503`. The own principal and resources of a request sit in an overlay over the entities
of the snapshot. Teamster never copies the entities. See [ADR
0073](adr/0073-authorize-from-a-versioned-policy-snapshot.md).

One middleware, `httpserver.authorize`, wraps the admin mux and is the only place that enforces a
permission. It maps the path to a resource type and the method to an action. It counts
`POST /api/templates/preview` and `POST /api/routing/match` as reads, because they answer a question
and change nothing. `POST /api/recipients/link` maps to its own action, `link`, which `viewer` and
up have. It binds only the subject of the caller, so a viewer needs it without edit on anything
else. See [Linking a chat](#linking-a-chat). The UI hides what a role cannot do. This is a courtesy
and not a control.

`/api` accepts a session as well as the local credentials. A state-changing call that a cookie
authenticates must pass the same origin check as a form post. A cookie travels with a cross-site
request, and basic auth credentials do not. See [ADR 0012](adr/0012-role-based-authorization.md).

### Delivery permissions

A `grants` row scopes a role to a Team or to one channel of it. `authz.ScopeFor` collects the grants
that name any role of a session. A session that no grant names is **unrestricted**. An installation
behaves this way before an admin narrows anything. The scope becomes attributes on the Cedar
principal: `unrestricted`, `scopes` and `teams`. The scoped policies read
`principal.unrestricted || resource in principal.scopes`. A channel entity carries its Team as a
parent, so a grant on a Team reaches the channels in it without a known channel list.

Three actions are scoped and not blanket: `deliver`, `viewChannel` and `viewTeam`. They are separate
from `view` and `edit`. This lets a policy narrow the directory without narrowing everything else
that a role can do. The blanket admin policy covers admins, so they are never scoped.

An admin sets the scopes at `/admin/permissions`. The page is a tree that the browser builds from
the same pickers that the destination form uses. `PUT /api/grants/role` replaces everything that one
role reaches in a single transaction. The page edits the tree as a whole. A list of creates and
deletes would leave a half-applied scope behind on any failure.

Enforcement is at the writes and at the reads that list the directory. The writes are creating or
moving a destination, and pointing a route at one. `internal/httpserver/grants.go` holds both. It
reads the scope once per response and not once per entry.

A grant on a single destination or webhook endpoint opens that record to a role holder outside the
scope, for the actions of the grant alone. `read` shows it in lists, on its page and in the API.
`update` saves it without moving it, and `delete` deletes it. `recordGranted` tells such a grant
from the role's own policies, and `destinationInScope` and `endpointInScope` apply it per action.
Pointing a route at the record, and every write to an endpoint, stays scoped ([ADR
0114](adr/0114-a-record-grant-shows-the-record-past-the-role-scope.md)).

Grants do not scope the chat of a person. Who the chat belongs to scopes it. `deliverToRecipient`
takes the subject of the recipient as a `User` resource. It is permitted when the subject is the
principal itself, and admins pass through the blanket policy. `internal/httpserver/route_targets.go`
checks it on the target that a route write names, and on the person that a stored route already
delivers to. An editor can therefore neither route into nor rewrite the chat of someone else. The
route form lists only the chats that the session can target ([ADR
0047](adr/0047-a-route-targets-a-channel-or-yourself.md)).

## Routing visualization

`/admin/routing` draws the path that an alert takes and answers which routes a set of labels takes.
`GET /api/routing/graph` builds the graph on the server. It resolves the identifiers that a route
stores into labelled nodes. A route that points at something deleted becomes a node marked missing.
It does not become a dropped link, because the view exists to show that broken state.

The graph is a directed acyclic graph that you read from left to right. The columns are the origins,
the root routes, one column per level of nesting below them, and the destinations last. There is one
origin per routed webhook: `source:alertmanager` and `source:universal`. A root route whose selector
pins `teamster_source` (ADR 0052) is entered from that webhook only. A root that is pinned to
anything else is marked unreachable. Below them, each Teams V2 endpoint is an origin of its own
(`endpoint:<id>`), linked straight to its destination by a `direct` edge (ADR 0030, ADR 0094).

Every edge means "an alert can go this way" and says which step it is: `enters`, `refines`,
`delivers` or `direct`. According to the greedy flag of the child, a refinement edge can tell *as
well as* from *instead of*. A non-greedy child leaves the delivery edge of its parent in place. This
makes a fan-out visible as two paths.

A template is **not** a node here. Rendering is not a step towards a channel, and drawing it as one
made a single arrow mean two things. A route node carries the template that it renders with as a
label, marked inherited when it comes from an ancestor. `GET /api/routing/templates` answers the
second, smaller graph. It shows templates against the routes that use them and the webhooks that
they are the default of (ADR 0054). A template that nothing references shows up there as an orphan.

Each node carries a column and a row from Go, where the tests can see them. The column is the step,
and the row keeps children next to their parents. The browser takes the row as a starting order. It
reorders every column except the column of the webhooks with barycenter sweeps, so fewer lines
cross, with the default routes first ([ADR
0100](adr/0100-order-the-routing-graph-to-cross-fewer-lines.md)). A link that skips columns first
gets a lane. A lane is an unlabelled node in each column that the link passes, so its line runs in a
row of its own ([ADR 0102](adr/0102-a-link-that-skips-columns-gets-a-lane.md)).

The browser then turns the graph into a tangled tree (`web/tangle.js`, ported from the Observable
notebook of nitaku, MIT). Links with the same parents share one vertical track, and the columns are
top-aligned. Every link takes the colour of the webhook or endpoint that it carries alerts from, as
parallel strands where it carries several ([ADR
0097](adr/0097-lay-out-the-routing-graph-as-a-tangled-tree.md)). Tests check its layout with
`node:test` against the coordinates of the original ([ADR
0098](adr/0098-test-browser-script-logic-with-node-test.md)).

The page uses `FullLayout`, which gives the graph everything below the header. The label probe and
the legend float over the graph, and the template graph is a second tab. A route node shows the
labels that it filters for. A destination node shows its name together with the Team and channel
**names**, resolved through the same `directoryCache` that the pickers use. That lookup is best
effort. If Graph is unreachable, the page falls back to the stored ids and the request does not
fail.

Matching a label set highlights every path that the message takes, not one winning route. These stay
lit while everything else fades: the webhook that its `teamster_source` names (or both routed
webhooks when it names none), every route that matched or delivers, the routes that led to them, and
the channels that they land in. A fan-out across several independent routes therefore reads off the
same picture as a fan-out through nested children.

Clicking a node takes the same part without asking the server: everything upstream of it along the
links and everything downstream. The page draws only that part, ordered and laid out afresh with the
colours of the whole graph ([ADR 0101](adr/0101-a-click-draws-only-the-nodes-paths.md)).

`POST /api/routing/match` returns every route that matched and **why**: `selector`, `default`,
`global-default`, `none` or `no-routes`. That reason comes from `routing.Plan`, which holds the rule
in one place. The delivery path calls the same function. The browser never re-implements selector
matching, so the answer cannot drift from what delivers a message.

## Messages

A template renders into a title, formatted text and an Adaptive Card. Each is optional, and at least
one is required. `templates.RenderMessage` renders all three. It collapses the title to one line,
because the Teams activity feed previews one line. An untitled card falls back to
`templates.DefaultTitle`, the summary line that this service sent before templates could name their
own.

A template can name the webhooks that it handles in `sources`. None means any ([ADR
0053](adr/0053-templates-name-the-webhooks-they-handle.md)). Before rendering, `renderMessage`
checks `Template.Handles(ev.Source)`. On a mismatch it sends the built-in message and logs a
warning. A Teams V2 endpoint sends the payload as given. The Teams V2 endpoint picker offers only
templates that handle `teamsv2`. `sources.js` narrows the route picker in the browser. Teamster
refuses to save a route whose selector chain pins `teamster_source` (`routing.PinnedSource`) when
its template does not handle that source.

Each source can have a **default template**, stored as the setting `default_template.<source>` ([ADR
0055](adr/0055-each-webhook-has-a-default-template.md)). `deliveryTemplate` picks the own template
of the route when it handles the source of the event, and the default of the source otherwise.
`endpointTemplate` does the same for a Teams V2 endpoint with the `teamsv2` default. Only when
neither exists does a message fall through to the paths below. Teamster skips a default that no
longer handles its source.

`cards.Presets()` holds one ready-made template per source. The editor offers them as starting
points. `Store.SeedTemplates` stores them once per installation at start-up, and it makes each one
the default of its source where none is set. The editor also offers `cards.Variants()`, which are
other layouts of the payload of a source. Teamster never seeds them. A card body that renders to
nothing means no card, so a template can send a card for some payloads and text alone for others.

A route with no template skips rendering entirely. `directMessage` builds the same
`title, text, card` shape straight from `models.Event.Title`/`Text`/`Card`. A `/webhook/universal`
payload can set these fields directly (`ADR 0036`). It still runs `Text` through the same Markdown
sanitizer. It skips only the template lookup. A payload with none of the three gets
`templates.Default` instead. That message has a best-effort title, the state and description, and
the event as a fenced JSON block.

Every message without a template also carries `templates.Message.Notice`. This is a hint card that
says no template is defined. It links to `<server.external-url>/admin/templates` when that setting
is configured. `channelMessage` appends the hint after the own card of the message. A chat has room
for only one card. `chatMessage` therefore uses the hint as the card when there is none, and
otherwise turns it into a line of Markdown. See [ADR 0039](adr/0039-built-in-default-message.md).

`templates.Sanitize` sanitizes rendered text before it reaches the Graph client, so every caller
gets the same guarantee. It parses the text with `golang.org/x/net/html` and writes it back through
an allowlist. `graph.Message` carries the three parts. The Graph client assembles the body with an
explicit `<attachment id="1">` where the card goes.

Message text is **authored as Markdown**. Teamster renders it to HTML, and raw HTML passes through.
Then Teamster sanitizes it. This keeps templates that were written before that change working,
because `Text` was documented as HTML. The sanitized HTML is what `graph.Message.Text` carries,
exactly as before. For a chat, `templates.ToMarkdown` emits the Markdown subset of Bot Framework
from it. There is one sanitizer, one trust boundary and two transports. See [ADR
0010](adr/0010-message-shape.md) and its successor [ADR 0029](adr/0029-templates-are-markdown.md).

## Routing rules

Routes form a tree. `routing.Plan` enters **every root** whose selector matches, in descending
priority, with ties on name. A selector matches when every selector key is present with the same
value, so an empty selector matches every alert. `routing.Plan` then walks the children of each
matched root. Nothing stops two independent roots from both naming `severity=critical`. Both fire.
The default is a fallback and not one more candidate. Teamster enters it only when no non-default
root matched at all, never alongside a real match. See [ADR
0034](adr/0034-fan-out-across-independent-routes.md), which extends the fan-out of [ADR
0011](adr/0011-nested-routes.md). In ADR 0011, every matching *child* delivers and no single child
wins. In ADR 0034, every matching *root* does.

An empty selector matches every alert ([ADR
0095](adr/0095-an-empty-selector-matches-every-alert.md)). Teamster enters a root without a selector
for every alert, which leaves the default nothing to catch. A child without a selector receives
everything that its parent does. Such a child cannot be greedy, because replacing its parent on
every alert would silence the parent. `models.Route.Replaces` decides whether a child delivers
instead of its parent, for the router and for every view that draws it. Nothing replaces a route
with `no_greedy_children`. Its greedy children deliver as well as it, and `ValidateRoute` refuses a
new greedy child ([ADR 0096](adr/0096-a-route-can-keep-its-children-from-replacing-it.md)).

The last fallback is the **global default destination**. It is one destination with `is_default`
set, and the first destination that you create gets it. If nothing matched and there is no default
route, `Plan` returns a single channel delivery to that destination. This includes the case where no
routes exist at all. The reason is `global-default`, and the route is the synthetic
`routing.GlobalDefaultRouteID`. Its template is the `global_default.template_id` setting. Without
that setting, Teamster sends the built-in default message ([ADR
0050](adr/0050-catch-all-template-is-a-setting.md)). Now `none` and `no-routes` come back only when
no destination exists. The admin route list and the routing picture draw the synthetic route last.
Its only editable part is the template, which is a route edit. Only the admin role can choose a
different default destination. You cannot delete the current default while other destinations
remain. See [ADR 0038](adr/0038-global-default-destination.md).

Before `Plan`, `processEvent` sets the label `teamster_source` to the webhook that the event arrived
at: `alertmanager` or `universal`. It overwrites the own value of a sender. It sets the label after
it derives the key, so that keys stay as they were. Teamster routes Teams V2 messages as well, and
they carry `teamster_source=teamsv2` ([ADR 0052](adr/0052-the-receiving-webhook-is-a-label.md), [ADR
0094](adr/0094-a-teams-v2-message-is-routed.md)). An Alertmanager event also carries
`teamster_receiver`. `routedLabels` sets it from the receiver of the payload, without the
`<namespace>/<config>/` prefix of the Prometheus Operator. Other sources have it removed ([ADR
0104](adr/0104-the-alertmanager-receiver-is-a-label.md)).

Teamster evaluates a child only once its parent matched. The child applies when its own selector
matches. Every matching child delivers. A greedy child delivers *instead of* its parent, and a
non-greedy child *as well as* its parent. An unset target or template is inherited from the nearest
ancestor that sets one, so "the same card, one more channel" is a route with a single field. The
walk stops at `routing.MaxDepth`.

A route targets **either** a `destination_id` for a Team channel **or** a `recipient_id` for a
person's chat ([ADR 0047](adr/0047-a-route-targets-a-channel-or-yourself.md)). `ValidateRoute`
refuses both. A target that a route sets replaces the inherited target of either kind. A child that
names a person therefore no longer also posts to the channel of its parent. A root route must name a
target. A child that inherits its target must set a template other than the one that it inherits
([ADR 0051](adr/0051-root-routes-need-a-target-refinements-a-template.md)). Only a row that Teamster
saved before these rules still names both. It fans out to two deliveries, channel first. A route
that names neither, inherited or its own, delivers nothing at all. Greedy remains one flag per
parent. A greedy child suppresses **all** deliveries of its parent.

The third kind of target is **the people the message names**: `addressed` set on the route ([ADR
0062](adr/0062-a-route-may-deliver-to-the-people-a-message-names.md)). It follows the same rule. It
is one target of the three. It replaces an inherited target of every kind, and children that set
none inherit it. `Plan` emits one `Delivery` of kind `addressed` with no person in it, because the
message says who that is. Anyone who is signed in can create, edit or delete such a route. The Cedar
action `deliverToAddressed` on `AddressedPeople::"all"` is permitted to every `User` ([ADR
0087](adr/0087-anyone-may-route-to-the-people-a-message-names.md)). The reason is that Teamster
checks whom the route reaches against the message level of the sender (ADR 0082). The routing
picture draws one "Any person named in the message" node. It resolves targets with the same
nearest-route-wins rule as `routing.collect`.

`Plan` returns a `Result`: the reason, every root that matched, and one `Delivery` per message with
its `Kind`, its target and its template resolved. Each `Delivery` already names its own route, root
or child. Nothing downstream of `Plan` needs to know how many roots contributed to the list. Both
write paths call `routing.ValidateRoute` and `ValidateDelete`. They keep the tree acyclic and
bounded. They also keep it free of children that change nothing, and of children that would silence
their parent on every alert.

## Configuration transfer

`internal/transfer` reads the configuration into a versioned bundle and writes one back. The bundle
carries templates, destinations, routes and grants. It carries no credentials (webhook access tokens
included), no sessions and no alert state. It preserves ids, so a bundle that you import again where
it came from changes nothing.

Recipients are excluded on purpose. A link binds one person to one conversation in one tenant, so it
means nothing in the installation that receives a bundle. Teamster rejects a bundle whose route
names a recipient on import. It does not import the route inert.

An import validates the whole bundle before it writes anything. It checks the version, duplicate
ids, references that point outside the bundle, and cycles in the route tree. The last check goes
through `routing.ValidateRoute`, so the rules live in one place. It then applies the bundle inside
`store.WithTx`. It writes templates and destinations before the routes that point at them, and it
writes parent routes first. A dry run runs that same import and rolls it back. It does not compute
the diff a second way.

`store.Store` grows `WithTx(ctx, func(ctx, Store) error) error` for this. The store and its
transaction-bound view embed the same generated queries, so the data methods are written once.
Inside a transaction, `Close`, `Ping` and a nested `WithTx` are refused. A type that has no database
to perform them with refuses them, and not a nil check. `WithTx` passes the context to the function
and does not let the function close over the context of the caller. A transaction can therefore get
a deadline of its own without a change to any caller.

`GET /api/config/export`, `POST /api/config/import` and the `teamster export` / `teamster import`
commands are three doors onto the same code. See
[ADR 0013](adr/0013-configuration-transfer.md).

## Audit trail

`audit.Wrap` decorates the store that `serve` hands to `httpserver.NewServer`, and the store that
`teamster import` writes through. Each configuration write that it overrides reads the record first.
It emits an event with `before` and `after` snapshots only when the write succeeded and changed
something. Reads and delivery bookkeeping pass straight through. See [ADR
0070](adr/0070-audit-configuration-changes-at-the-store.md).

```text
handler ──► audit.Wrap ──► store ──► commit
                │                      │
                └─ buffer (in a tx) ───┴─► Recorder ─┬─► database sink (sync)
                                                     ├─► file sink (queued)
                                                     └─► NATS sink (queued)
```

* **Actor.** The actor comes from the context. `withPrincipal` sets it with `via` `session` or
  `basic`. The logging middleware adds the request id. `teamster import` sets the operating-system
  user with `via` `cli`. Without an actor, the actor is `teamster`/`system`.
* **Transactions.** Inside `WithTx` and `WithSerializableTx`, events wait for the commit. A rollback
  or a dry run records nothing, and a serializable retry starts its buffer again.
* **Delivery.** Teamster writes the database sink before the request returns. Each other sink has a
  bounded queue and can only lag. A full queue drops the event (`teamster.audit.dropped`). Teamster
  logs and counts a failed write (`teamster.audit.failed`), and the request still succeeds.
* **NATS JetStream.** The NATS sink publishes to `<prefix>.<type>.<action>` with `Nats-Msg-Id` set
  to the event id. It waits for the acknowledgement of the stream and retries twice. It connects
  without waiting for the server, so an outage queues events and does not stop the start. See [ADR
  0071](adr/0071-publish-audit-events-to-nats-jetstream.md).
* **Backfill.** With `audit.nats.backfill`, NATS is fed by an `audit.Relay` instead of a queue. The
  relay reads the trail after its cursor, oldest first. It holds back events younger than the settle
  window and publishes in order. It advances the cursor in `settings` by compare-and-swap. A failed
  publish leaves the cursor where it was, so the trail buffers an outage. Every replica relays. The
  CAS and the `Nats-Msg-Id` deduplication absorb the overlap. See [ADR
  0078](adr/0078-the-trail-buffers-the-nats-export.md).
* **Shutdown.** `serve` closes the recorder after the HTTP drain, within
  `server.shutdown-timeout`, so the queues empty before the store closes.
* **Opt-in.** Without `audit.database` or a sink there is no recorder, and `audit.Wrap` returns the
  store as it is.
* **Retention.** Every replica runs `audit.Pruner` every `audit.prune-interval`. It deletes events
  older than `audit.retention-age` (90 days) and all but the newest `audit.retention-count`
  (100000). A limit is off at `0`.
* **No backfill.** A sink gets the events recorded while it is configured, and nothing older.
* **Reading.** `/admin/audit` and `GET /api/audit` are admin-only. They filter by actor, action,
  type and id, and page newest first by `(occurred_at, id)`.

## Metrics

`internal/metrics` owns one OpenTelemetry pipeline and as many readers as the configuration asks
for: the Prometheus exporter, an OTLP exporter, both, or neither. Neither is the default. A disabled
pipeline is a usable value that the no-op meter provider backs, so every call site records
unconditionally. Only the HTTP wrappers branch, because instrumentation does per-request work before
it discovers that the instrument is a no-op.

One view, matched on instrument kind, aggregates every histogram as base-2 exponential. The
Prometheus exporter renders that as a native histogram, and it maps nothing else. A histogram that
someone adds later is therefore native without a new decision. See [ADR
0017](adr/0017-metrics-through-opentelemetry.md).

`otelhttp` records the two semantic-convention histograms. The server histogram wraps the whole
handler chain. The client histogram sits **below** the oauth2 transport of the Graph client, so
Teamster does not bill a token refresh to Graph. The route attribute needs `metrics.RouteTag` beside
the mux. `otelhttp` reads `http.Request.Pattern`, and `ServeMux` sets it in place. The middleware in
between hands the mux a copy. The wrapper on the outside would therefore see an empty pattern and
record a metric with no route, and no test would fail. `RouteTag` writes into the labeler, which
lives in the context and survives being copied.

`/metrics` has a listener of its own and must keep it. The catch-all of the main mux is behind
`requireSession(authorize(…))`, so mounting `/metrics` there would hide it from every scraper. The
listener binds in `Start` and not in a goroutine, so a port that is already in use is an error that
`serve` returns.

Shutdown order is the reason that the defers in `internal/cli/serve.go` are registered store →
metrics → listener. LIFO runs them in reverse. The server drains, the scrape endpoint closes, and
the final OTLP export goes out. Only then does the database close, which the active-events gauge
reads on every collection.

Installing for everyone adds four instruments, none of which names a person:

* `teamster.app.installs`, by `outcome`: `installed`, `already`, `failed` or `ineligible`.
* `teamster.directory.lookups`, by `result`: `store`, `graph`, `negative-cache` or `unknown`.
* `teamster.directory.runs`, by `kind` and `outcome`: `done`, `failed` or `lost`.
* `teamster.directory.users`, a gauge by install `state`.

The audit trail adds two, by `sink`: `teamster.audit.failed` and `teamster.audit.dropped`.

Pacing adds two ([ADR 0085](adr/0085-pace-bot-connector-calls.md)):

* `teamster.throttled`, by `api` (`bot` or `graph`): each 429 or 503, retried or not.
* `teamster.pacing.wait`, a histogram of the seconds each Bot Connector call waited for the pacer.

## Logging and errors

Everything logs through one `log/slog` logger. `ServeCmd` builds it from `log.level` and
`log.format` and injects it into `httpserver.NewServer` and `samples.New`. `slog.SetDefault` points
the own output of the standard library at the same handler ([ADR
0046](adr/0046-structured-logging-and-error-boundary.md)).

The logging middleware sits outside `localized` and the mux. It sets `X-Request-ID` and stores a
logger that carries `request_id` in the context (`logging.WithLogger`). It writes one `request` line
per request with method, path, status and `duration_ms`. It cuts the Teams V2 token from the path.
Probes log at debug. Code on a request path logs through `logging.FromContext`, so every line of a
request carries its id. This includes handlers, the detached lookups of `lookUpInstall` and the bot
checks.

| Level | Used for |
| --- | --- |
| error | Our own failures: store, Graph, Bot Framework, rendering |
| warn | Refused requests: webhook tokens, every `/bot/messages` refusal with its reason, tenant mismatch |
| info | One line per request, lifecycle, a Graph lookup that finds no Teams app, a bot removed from a team |
| debug | Every 4xx and its message, accepted bot activities, recorded bot teams, probes |

Handlers answer errors at one boundary in `helpers.go`:

* `writeError(w, r, status, err)` for JSON. Below 500 the body is err's message. From 500 up err is
  logged at error and the body is `{"error": "<status text>", "request_id": "…"}`. Only
  `errNoChannelTransport` and `errNoBotConfigured` are named there, because the sender's operator
  has to act on them.
* `visibleError(ctx, msg, err)` for a page or a form redirect. `userFacing` decides. Teamster shows
  an error as it is when it is wrapped in `userError`, is an `invalidRoute`, or is one of the listed
  sentinels. Anything else goes to `failureText`, which logs it and returns `error.internal` with
  the request id.
* `logError(ctx, msg, err)` for a failure that cannot change the response.

A form handler wraps its own validation errors in `userError`. An error that it forgets to wrap
reaches the page as the generic text. This is safe, and the form tests catch it.

## Probes

`GET /healthz` and `GET /readyz` answer before any authentication, because a kubelet has no
credentials. They are separate questions. Liveness asks whether Teamster must kill this process, so
it checks nothing outside the process. Readiness asks whether the process can serve. It checks the
store with `store.Ping`, and it reports "shutting down" once `http.Server.RegisterOnShutdown` fired.
Readiness does not check Graph. An instance whose Graph calls fail is the instance that an operator
wants to reach.

A shutdown hook sets the draining flag. net/http runs the hook in its own goroutine. Readiness
therefore flips a moment after `Shutdown` is called and not during it. This is immaterial against a
probe interval. It is also why the test for it waits and does not assume an order.

## Invariants the database holds

The store enforces three rules, and the code above it does not. Otherwise a check and the write that
it guards are two steps, and another writer can get between them.

A role that is granted the same scope twice has a duplicate and not a second permission. So
`(role, team_id, channel_id)` is unique, and replacing the scope of a role is a set delete and not a
list and a loop. `recipients.subject` is unique for the same kind of reason. A person with two
bindings would get every alert twice, so re-linking updates the row that exists. Route writes and
deletes run their cycle and orphan checks inside `WithSerializableTx`. This stops two admins from
each validating against a tree that the other is about to change. An orphaned child becomes a root,
and a root matches the alerts that its parent used to filter out. No constraint can express "this
tree has no cycle". That is why this rule is a transaction and not an index.

## Two backends, one adapter

`store.Open` picks the backend from `database.driver`, by name and never by inference. The container
image sets `TEAMSTER_DATABASE_PATH` whatever the driver is. Guessing would let an operator who
configured only Postgres run against a file that dies with the container. The startup log says which
database was opened.

sqlc emits a package per dialect. Go has no structural satisfaction across packages, so the two
generated `Querier` interfaces can never be one type. Their parameter and row structs are generated
from the same queries and are identical field for field, though. This makes them convertible. The
mapping between rows and `internal/models` therefore lives once in `queryAdapter`, and
`pgqueries.go` is one conversion per statement. The Postgres query files are themselves generated
from the SQLite ones, which differ only in how a parameter is spelled.

Postgres adds what a networked, genuinely concurrent database needs and a file does not:

* A bounded pool with a connection lifetime.
* Session timeouts for statements, locks and idle transactions.
* Isolation that the code asks for by name.
* A bounded retry for the conflicts that serializable isolation reports and does not prevent.
* An advisory lock, so two instances that start together cannot both migrate. See [ADR
  0022](adr/0022-postgres-second-backend.md).

## Queries

The statements live in `internal/store/queries/<dialect>/`. sqlc generates the Go that runs them
from the statements, type-checks it against the migrations, and the repository commits it. A build
therefore needs no generator. The admin UI makes the same bargain ([ADR
0008](adr/0008-templ-tailwind-admin-ui.md)). `internal/store/sqlite.go` is the adapter between the
generated rows and `internal/models`. `internal/store/policy.go` holds the handful of rules that are
decisions and not SQL: what an empty id means, which clock stamps a row, and when a row that exists
still reads as missing.

Editing a `.sql` file means running `make generate`. A stale regeneration compiles and runs the old
statement, which is why CI regenerates and diffs. See [ADR 0020](adr/0020-sqlc-generated-queries.md).

## The schema

`internal/store/migrations` owns the schema. It holds numbered files per dialect, which goose embeds
in the binary and applies. Two exist so far. `0001` is the baseline: the schema as it stood when the
ledger was introduced. It is written with `IF NOT EXISTS`, so that a database that an earlier build
already converged adopts it and does not fail. `0002` is a Go migration that holds the convergence
that those earlier builds performed on every open. It adds the columns that a later release
introduced. It rebuilds `active_alerts` if it still carries the old single-column key. It refuses a
database whose timestamps are declared the wrong type. It runs once and is recorded. This retires
the `PRAGMA` inspection that used to run on every start.

`recipients` and `link_flows` were added later, by `0005` in SQLite and `0002` in Postgres. A
recipient is a person who asked for their alerts as a chat message and not only in a channel. The
row holds the Bot Framework conversation reference that Teamster needs to send one unprompted. Its
`bot_channel_id` is a Bot Framework channel (`msteams`) and not a Teams channel. A Teams channel is
what `channel_id` means in every other table. A link flow is the one-time code that binds a
conversation to a person. Teamster redeems it by deleting the row, exactly as it does for
`login_flows`.

`0006` in SQLite and `0003` in Postgres then join the two. `routes` gains a nullable-by-default
`recipient_id`, and `active_alert_recipients` carries the claim protocol for chat delivery. It is a
sibling of `active_alerts` and not a wider key on it, because a person has neither a `team_id` nor a
`channel_id` for the CHECK of that table to hold. Both changes are additive, so the previous release
runs against the new schema unchanged. The decision behind all of it is the ADR on alerts in a
person's chat, in the [ADR index](adr/README.md).

`0007` in SQLite and `0004` in Postgres add `recipients.blocked_at` (nullable) and `.blocked_reason`
(`NOT NULL DEFAULT ''`), both additive. See [Event lifecycle](#event-lifecycle) for what the flag
means and [Managing recipients](#managing-recipients) for where it is read.

`webhook_endpoints` followed, by `0008` in SQLite and `0005` in Postgres. A row is one Teams V2
webhook URL. It holds the two slugs that name it, the destination that it posts into, and a SHA-256
digest of the token that the sender puts in the path. The pair of slugs is unique, because the pair
is the URL. The token itself is nowhere in the database. Rotating the token is therefore the only
way to recover from a URL that leaked. `0012` in SQLite and `0009` in Postgres add `template_id`
(`NOT NULL DEFAULT ''`). This additive column is where an endpoint names the template it renders
with.

`0011` in SQLite and `0008` in Postgres add `destinations.is_default` (`NOT NULL DEFAULT false`).
They also add a partial unique index `WHERE is_default` that allows at most one default, and a
backfill that marks the oldest destination. `CreateDestination` sets the flag in the insert itself
whenever no default exists. The previous release can therefore run against this schema and even
delete the default. The next destination that you create then takes over.

`alert_samples` came with editor completion, by `0013` in SQLite and `0010` in Postgres: one row
per label key and value, or per annotation key with an empty value, with a count and when it was
first and last seen. It is a new table and nothing else, so the previous release ignores it. See
[Editor completion](#editor-completion).

`access_tokens` came with issued webhook tokens, by `0015` in SQLite and `0012` in Postgres:
a name, a SHA-256 digest of the token, who created it and when, and a nullable `last_used_at`. The
name and the digest each have a unique index, because the digest is the lookup key. It is a new
table and nothing else, so the previous release ignores it. See
[ADR 0044](adr/0044-webhook-access-tokens.md).

`0016` in SQLite and `0013` in Postgres move channel delivery onto the bot. They add
`active_alerts.conversation_id` (`NOT NULL DEFAULT ''`) and the `bot_teams` table: team id, tenant,
service URL and when it was written. Both are additive. A row that the previous release writes has
an empty conversation id, which reads as a card that nothing can edit. See [ADR
0045](adr/0045-channel-delivery-through-the-bot.md).

`settings` came with the catch-all's template, by `0017` in SQLite and `0014` in Postgres: a key,
a value and when it was written. Its keys are `global_default.template_id`, one
`default_template.<source>` per webhook ([ADR 0055](adr/0055-each-webhook-has-a-default-template.md))
and `presets.seeded`, which records that the presets were stored once. It is a new
table and nothing else, so the previous release ignores it. See
[ADR 0050](adr/0050-catch-all-template-is-a-setting.md).

`templates.sources` came with source-aware templates, by `0018` in SQLite and `0015` in Postgres:
`TEXT NOT NULL DEFAULT ''`, so every existing template, and every write by the previous release,
handles any webhook. See [ADR 0053](adr/0053-templates-name-the-webhooks-they-handle.md).

`0019` in SQLite and `0016` in Postgres turn alerts into events, and are the one migration that
breaks the previous release on purpose ([ADR 0056](adr/0056-events-not-alerts.md)):

* `active_alerts` becomes `active_events`, `active_alert_recipients` becomes
  `active_event_recipients`, and in both `fingerprint` becomes `event_key` and `status` becomes
  `state`, with `firing`/`resolved` rewritten to `open`/`closed`.
* `alert_samples` becomes `event_samples`, and the sample kind `annotation` becomes `attribute`.
* Stored templates are rewritten from `.Alert` to `.Event`: `Status` and `Fingerprint` become
  `State` and `Key`, and an `eq`/`ne` against `"firing"` or `"resolved"` compares with `"open"` or
  `"closed"`. `Annotations`, `Generator`, `StartsAt` and `EndsAt` move to
  `.Event.Universal.Attributes`, `.URL` and `.Time` for a template whose `sources` is exactly
  `universal`, and to `.Event.Alertmanager.Annotations`, `.GeneratorURL`, `.StartsAt` and `.EndsAt`
  for every other.

Down reverses it. The Alertmanager group fields have no old name, so Down leaves them alone. The
earlier paragraphs name tables as those migrations created them.

`directory_users` and `directory_runs` came with installing the Teams app for everyone, by `0020`
in SQLite and `0017` in Postgres ([ADR 0059](adr/0059-install-the-teams-app-for-every-member.md),
[ADR 0060](adr/0060-directory-users-are-not-recipients.md)):

* A `directory_users` row is a person the bot can message without a link code, keyed by Entra object
  id. It holds what Graph last said about them, including lower-cased `upn_key` and `mail_key` for
  lookups that ignore case. It also holds the chat that the bot has with them. It also holds how far
  installing the app got: `install_state`, the next attempt, a count of attempts and the last error.
* A `directory_runs` row is one install run, with its progress counters. A partial unique index over
  a constant admits one row that is `requested` or `running`. The table is therefore also the lease
  that keeps replicas from running two at once. The owner writes a heartbeat, and a replica can
  claim a running row once that heartbeat is stale.

Both are new tables and nothing else, so the previous release ignores them.

`routes.addressed` (`NOT NULL DEFAULT false`) came with routes that deliver to the people a message
names, by `0021` in SQLite and `0018` in Postgres
([ADR 0062](adr/0062-a-route-may-deliver-to-the-people-a-message-names.md)). The previous release
never reads it, so it sees an addressed route as one with no target and delivers nothing through it.

`routes.no_greedy_children` (`NOT NULL DEFAULT false`) came with routes that keep their children
from replacing them, by `0033` in SQLite and `0030` in Postgres
([ADR 0096](adr/0096-a-route-can-keep-its-children-from-replacing-it.md)). The previous release
never reads or writes it, so its updates keep the stored value, and its router still lets a greedy
child replace a linked route until the rollout completes.

`audit_events` came with the audit trail, by `0023` in SQLite and `0020` in Postgres
([ADR 0070](adr/0070-audit-configuration-changes-at-the-store.md)). It is append-only, and pruning
deletes by `occurred_at`. It is a new table and nothing else, so the previous release ignores it.

`users` came with the user registry, by `0024` in SQLite and `0021` in Postgres, along with an
index on `sessions(subject)` for ending a disabled user's sessions
([ADR 0072](adr/0072-remember-who-signed-in.md)). The previous release ignores both.

`authz_generation` came with the policy snapshot, by `0025` in SQLite and `0022` in Postgres: one
row, seeded at `0`, that moves with every change to what authorization reads from the store
([ADR 0073](adr/0073-authorize-from-a-versioned-policy-snapshot.md)). The previous release ignores
it.

`user_groups` and `user_group_members` came with local groups, by `0026` in SQLite and `0023` in
Postgres ([ADR 0074](adr/0074-local-groups-and-provider-groups.md)). A member row names a `user`,
a `group` or an `idp_group`, and is indexed by member for the snapshot's reverse lookup. The
previous release ignores both.

`permissions` came with per-record permissions, by `0027` in SQLite and `0024` in Postgres
([ADR 0075](adr/0075-own-and-share-records-through-generated-policies.md)). It holds one row per
principal and resource, unique on both, and is indexed by resource. The previous release ignores
it: access that only a row gave is then refused, and roles are unchanged.

`access_tokens.scope` and `access_tokens.scoped_token_hash` came with scoped tokens, by `0028` in
SQLite and `0025` in Postgres ([ADR 0077](adr/0077-scoped-tokens-answer-to-their-creator.md)). An
empty scope is a token from before. A scoped token's `token_hash` is `scoped:<id>`, so the previous
release refuses it.

`users.object_id` and `access_tokens.message_scope` came with message permissions, by `0029` in
SQLite and `0026` in Postgres ([ADR 0082](adr/0082-naming-people-takes-permission.md)). A sign-in
without the object id keeps the one an earlier sign-in recorded. The previous release reads
neither, and names people as it did.

`mcp_tokens` came with MCP tokens, by `0034` in SQLite and `0031` in Postgres
([ADR 0106](adr/0106-mcp-tokens-answer-to-their-creator.md)). It is unique on the digest and on
`(created_by, name)`. The previous release ignores it.

`broadcasts` came with broadcasts, by `0030` in SQLite and `0027` in Postgres
([ADR 0083](adr/0083-broadcasts-run-in-the-background.md)). It is indexed by state and request
time, for the queue, and by requester, for the listing. The previous release ignores it.

`directory_users.profile` (`TEXT NOT NULL DEFAULT '{}'`) came with personal messages, by `0031` in
SQLite and `0028` in Postgres ([ADR 0086](adr/0086-a-personal-message-names-only-its-recipient.md)).
It holds `models.Profile` as JSON: job, organisation, business address, phones and language from
Graph. Nothing filters on it. The previous release neither reads nor writes it.

`universal_endpoints` and `inbound_deliveries` came with universal endpoints, by `0035` in SQLite
and `0032` in Postgres ([ADR 0113](adr/0113-transform-foreign-senders-at-universal-endpoints.md)).
`universal_endpoints.name` is unique, and `secrets` holds the sealed secrets. `inbound_deliveries`
is keyed on `(endpoint_id, key)`. The previous release ignores both.

`database.migrate` decides what opening the store does about a schema that is behind. `auto` applies
what is missing. `verify` refuses and names `teamster migrate up`. `off` asks nothing.
`teamster export` always verifies, because reading a database must not migrate it. A migration must
leave the previous release able to run against the new schema, because migrations run before the
pods that need them. See [ADR 0019](adr/0019-goose-migrations.md).

## Event lifecycle

Timestamp columns are declared `DATETIME`. The SQLite driver converts them back to `time.Time` only
for that declared type. A migration refuses a database whose timestamp columns are declared
otherwise, because every read from it would fail.

`active_events` is keyed by `(event_key, team_id, channel_id)` and stores the message ID, so an
event that fans out has one row per channel. A repeated `open` event edits the existing card in
each channel instead of posting a new one, and a `closed` event edits each card one last time
before its row is deleted (`closeEvent`).

A row exists from the moment that delivery claims the right to post, which is before the card
exists. `posted_at` is non-NULL exactly when a card exists, and a CHECK ties it to the message id,
so the half state cannot be written. Delivery claims the row and calls Graph outside any
transaction. Then it completes the claim. A transaction that spans a network call pins a connection
for as long as Microsoft takes. It also tells nobody anything if the process dies while it holds the
connection. The claim row is the record that a post was in flight.

The next attempt takes over a claim whose owner never completed it, once
`max(30s, 3 x graph.timeout-sec)` has passed. Recovery is therefore lazy, and there is no reaper. A
caller that finds a claim in flight gets a 502. The retry of the sender then lands on the card that
the winner created. See [ADR 0021](adr/0021-claim-a-card-before-posting.md).

Delivery is best effort per target. If one channel or one person fails, the others still get their
message, and Teamster reports the failures together as a `502`. This is safe, because each delivery
records its own message id. A retry therefore updates the messages that made it and does not
duplicate them. Closing walks the stored rows and not the plan, in **both tables**. A message that
the routes no longer name therefore still stops claiming that the event is open.

`active_event_recipients` keys `(event_key, recipient_id)` and mirrors that protocol statement for
statement, with one deliberate difference. `bot.SendMessage` can return `("", nil)`. This is a
documented success: the message was delivered, but nothing names it for a later edit. The CHECK of
this table therefore admits a posted row with an empty activity id. `active_events` would read such
a row as never posted and send a duplicate on the next open. The update path skips the edit when
there is no id, and does not fail.

Teamster sorts a chat failure into permanent and transient. `MessageWritesBlocked`, or
`ConversationBlockedByUser` one level in, means that the person uninstalled or blocked the bot.
Teamster then drops the row and counts the delivery under its own `blocked` outcome. It stops
re-attempting within that event, and the outcome is visible as more than noise. Everything else
fails that delivery as a channel failure does, and leaves the row for the retry of the sender. This
includes 429, any 5xx and a transport error.

A permanent failure also stamps `recipients.blocked_at` and `.blocked_reason`. The reason is the own
code of the API error, for example `MessageWritesBlocked`. Teamster uses the narrow
`MarkRecipientBlocked` statement and not the general-purpose `UpdateRecipient`. Delivery only ever
read the conversation reference, and a narrow statement stops a delivery failure from clobbering a
field that it never loaded. The flag is informational and self-healing, and never a gate.
`ClearRecipientBlocked` runs after every successful send or update. Teamster attempts a blocked
recipient again on the next event, exactly like one that never was blocked. Gating delivery on the
flag would trade a visible problem for an invisible one. A person who reinstalled the bot would
receive nothing until an admin noticed the flag and cleared it by hand. An admin reads the flag at
`/admin/recipients`. See [Managing recipients](#managing-recipients).

A database whose `active_alerts` is keyed by fingerprint alone, from before `0002`, is rebuilt when
`0002` runs. SQLite cannot change a primary key in place. The rows survive.

## Signing in

`/admin` requires a session. There are two ways to get one. Both end in a row in the `sessions`
table and an opaque id in an `HttpOnly`, `SameSite=Lax` cookie. The cookie is marked `Secure` when
the request arrived over TLS or carried `X-Forwarded-Proto: https`:

* An OIDC authorization code flow with PKCE. You configure the provider with the URL of its
  `/.well-known/openid-configuration`. Teamster reads the issuer that it verifies ID tokens against
  from that document, and you do not configure it separately. `state`, `nonce` and the PKCE verifier
  live in `login_flows` and not in a cookie. Taking a flow deletes it, so a replayed or forged
  callback finds nothing. A claim says what a user can do. `auth-claim` is a dotted path, because
  Keycloak nests roles under `realm_access.roles`. Teamster matches its values against the role
  names. Teamster looks for the claim in the ID token, then at the userinfo endpoint, then in the
  access token, and the first hit wins. The built-in role mappers of Keycloak populate the access
  token and leave the ID token without roles. See [Configuring Keycloak](keycloak.md).
* The local username and password, entered at `/admin/login`. This is the bootstrap path and the
  way back in when the provider is unreachable or the claim is misconfigured.

Both ways land on the page that sent the visitor to sign in. When `requireSession` turns away a
page load (a `GET` whose `Sec-Fetch-Dest` is `document` or missing), it keeps the requested path and
query in the cookie `teamster_return`: `HttpOnly`, `SameSite=Lax`, on `/admin`, for ten minutes.
After sign-in, `afterSignIn` clears the cookie and redirects to that path, or to `/admin` when there
is none. A value that does not start with one `/`, or that holds a backslash or a control character,
also lands on `/admin`, so the cookie can never send someone to another host. The provider's
`redirect_uri` stays the one fixed callback ([ADR
0115](adr/0115-return-to-the-requested-page-after-sign-in.md)).

An OIDC session also keeps a small identity record, stored as JSON in `sessions.identity`. It holds
the issuer, email, granted scopes, the `auth.groups-claim` values and the raw role claim values,
along with the token that each was found in. Teamster looks up groups in the same order as roles,
and it fetches userinfo once for both. It keeps no token. `/admin/userinfo` shows the record to its
holder. It requires a session but sits outside `authorize`, so a user with no role can read it too.
See [ADR 0043](adr/0043-session-keeps-sign-in-identity.md).

Every sign-in also writes a `users` row: subject, source, name, email, and the roles and IdP
groups of that sign-in. An admin can disable a user at `/admin/users`. That deletes the user's
sessions and broker tokens in the same transaction and refuses their next sign-in, so no
per-request lookup is needed. The local login cannot be disabled. See
[ADR 0072](adr/0072-remember-who-signed-in.md).

`/api` keeps HTTP basic auth, because automation cannot complete an authorization code flow.
Teamster sweeps expired sessions and abandoned flows hourly. It never honours either one once it is
expired.

None of this touches `internal/graph` or `internal/bot`, whose Entra credentials are machine
credentials. Alert delivery does not depend on anyone being signed in. See
[ADR 0009](adr/0009-admin-authentication.md).

## Admin UI

`internal/httpserver/views` renders the admin pages on the server. It compiles them from templ
sources and styles them with Tailwind. Forms post to
`/admin/{templates,destinations,routes,webhooks, grants}` and their `/delete` variants and answer
`303 See Other`, so the result is a normal page load. The same path, as `GET`, renders the page.
`?edit=<id>` loads one record into its form, so the post updates and does not create. `/admin`
itself only redirects. Those endpoints require the request to prove its origin. Basic auth
credentials travel with a cross-site post, and there is no session to hold a CSRF token. See [ADR
0008](adr/0008-templ-tailwind-admin-ui.md).

Every signed-in page shares `layout.templ`. A sidebar of four collapsible groups lists the pages
(`sidebar` in `usermenu.templ`; see below). The header holds a `<details>` user menu under the name
of the user and the highest built-in role, translated. The menu holds a link to `/admin/userinfo`,
the languages as flag buttons (served from `web/flags/`, named by their alt text), the time zone
switch and the sign-out form.

`localized` puts the zone from the `teamster_timezone` cookie, UTC by default, into the context.
`stamp(ctx, t)` formats every time on a page in that zone, with the abbreviation of the zone. The
**Browser time** button stays hidden until `web/timezone.js` has filled in the IANA zone of the
browser. `POST /admin/timezone` checks the zone with `time.LoadLocation` before it stores the zone
([ADR 0067](adr/0067-times-in-the-admin-ui-follow-a-chosen-zone.md)).

Without JavaScript the sidebar is always open, and the menu opens natively. An inline script in
`<head>` marks `<html>` with `js` and, when the sidebar was folded, `sidebar-closed`. The burger and
the sidebar are then in their final state on first paint. `web/nav.js` toggles that class and
remembers the choice. It closes the menu on an outside click or Escape. The bottom of the sidebar
shows the build version, `config.Config.Version`, which `cli.Run` stamps from `main.version`. See
[ADR 0042](adr/0042-sidebar-navigation-and-user-menu.md) and [ADR
0054](adr/0054-apply-sidebar-state-before-first-paint.md).

`formPost` takes the redirect target as a parameter and does not always answer `/admin`. A page of
its own, such as `/admin/recipients` or `/admin/permissions`, posts to its own `/delete` endpoint.
It lands back on itself with the notice, and not on the unrelated configuration page.

The sidebar has four `<details>` groups: Configuration, Delivery, Access and Administration. A group
with no visible item is not rendered. The server marks the current item `aria-current="page"` by
path prefix. Groups render open; `nav.js` stores a closed one as `teamster.nav.<group>` in
`localStorage`, and an inline script right after the sidebar's `<nav>` closes it before paint,
except the group holding the current page. Notifications is a user menu entry, **My notifications**.

Each configuration resource has its own page: `/admin/routes`, `/admin/templates`,
`/admin/destinations`, `/admin/webhooks` and, for an admin, `/admin/grants`. `?edit=<id>` opens a
record in the form of the page. The page renders the one panel that `views.Page.Tab` names, and
`Admin` renders nothing else. An explicit dispatcher answers `GET` and `POST`, and a 405 with
`Allow` for other methods. Without it, the catch-all `/` asset route of the admin mux would answer
404. `/admin` answers 302 to `/admin/routing`, or to `/admin/templates` for someone who only holds
     shared records.

The old tab and edit query links of `/admin` answer 301 to the page and `?edit=<id>`, and carry
`notice` and `error`. Teams hint cards already carry those links. `/admin#<section>` links of the
oldest cards reach `/admin/routing#<section>`, and `nav.js` moves them to the page. Each `formPost`
names its page and answers `/admin/<page>`, so a save lands back where it was made. See [ADR
0103](adr/0103-group-the-admin-sidebar-and-give-each-resource-a-page.md).

Destinations are the first resource with list, record and new pages ([ADR
0105](adr/0105-give-each-record-a-page-of-its-own.md)). `listPage`, `recordPage` and `newPage` in
`views/record.templ` are the shared frame. `GET /admin/destinations` lists,
`/admin/destinations/new` is the create form (403 without `create`) and `/admin/destinations/{id}`
the read-only record: summary, the routes and webhook endpoints that use it (readable ones only),
the sharing panel, and Edit, Make default and Delete by right. A record the viewer cannot read (a
channel-scoped role's list hides it too), or a missing one, answers 404, also for an update POST.
`?edit` or a failed save renders the edit part; a failed save answers 422 with the typed values, an
unexpected store error 500. A successful save is 303 to the record, a delete 303 to the list.
`/admin/destinations?edit=<id>` and `/admin?edit=destinations&id=<id>` answer 301 to
`/admin/destinations/<id>?edit`. `web/record.js` swaps view and edit without a reload. It keeps
`?edit` with `replaceState` and builds every URL from the `data-record` of the record. A failed save
is served at the list URL. It warns before the user leaves with unsaved changes. It tracks them from
`input` and `change` events, because `pickers.js` rewrites fields itself. Cancel after changes
reloads the record, so the pickers rebuild from stored values. Team and channel names are filled in
by script from the cached Graph endpoints, the ID kept. When Graph cannot list Teams, both fields
stay typeable, and a save without a Team or channel is a 422.

Templates follow on the same frame. `pagedRecord` names the converted sections, so
`recordEditPath` and the old-link redirects of `/admin` cover them all. The template record puts the
preview in an aside next to the record, outside its view and edit parts, so both show one rendering:
`preview.js` reads `#template-form`, which is the edit form, or for someone without `update` a
hidden form of the stored fields in the view part. `data-preview-auto` renders once on load. The
preview API answers roles, not grants, so someone who only holds a grant gets no preview. The
source defaults form is not a record path: a grant never lets anyone change it. Its
Used by lists readable routes and webhook endpoints that name the template, the webhooks it is the
default for, and the global default route. The source defaults form stays on the list and posts to
`/admin/templates/source-defaults`. The CodeMirror editors are built while the edit part is hidden
and measure themselves once it is shown.

Webhooks are the third. In place of Used by, the record links the destination and template of the
endpoint when the viewer can read them, and the route that Teamster keeps for it. Creating an
endpoint and replacing its token still answer with a page and never with a redirect. Otherwise the
token would land in the browser history and the access log. That page is the record with the URL in
a banner. It carries `data-record-replace`, and `record.js` replaces the address with the address of
the record. A reload therefore neither shows the token again nor posts again.
`Cache-Control: no-store` keeps the page out of the back and forward cache. A failed save is the 422
re-render.

Token replacement answers 404 for an endpoint that the session cannot read, or whose channel its
role cannot see, as the record does. Otherwise it redirects a failure to the record. Delete reports
such an endpoint as not found. A failed delete returns to the record only when the session can read
the endpoint and it exists, so a 404 does not lose the error. `formPostFunc` hands the error of the
handler to the function that picks the target.

### Editor completion

`web/editor.js` upgrades the title, text and card fields of a template, the label selector of a
route and the check of the routing page to CodeMirror 6 editors with completion. The layout carries
an import map from the bare module names of CodeMirror to the vendored files. `editor.js` imports
them only on a page that has a field marked `data-editor`. The field stays in the form, hidden, and
the editor rewrites it with an `input` event on every change. Posting, the preview and the route
check therefore read it as before. Without JavaScript it is the plain field that it always was. The
card palette inserts through the editor by a cancelable `teamster:insert` event on the field.

Template functions are the hermetic set of sprig without `ago`, `randInt` and the crypto functions,
plus the own `toJSON`, `default` and `cardParts` of teamster (`templates.funcs`, [ADR
0091](adr/0091-sprig-template-functions.md)). `cardParts` walks the `body` of an Adaptive Card and
descends into `items`, `columns`, `rows` and `cells`. It returns the texts, facts and
`Action.OpenUrl` links as flat lists, so a template can lay out the card of a sender anew ([ADR
0099](adr/0099-a-template-takes-a-card-apart.md)).

Inside `{{ … }}` the editor completes the fields of the template data, template functions and
actions. All three come from `templates.EditorVocabulary`, which the admin page embeds as JSON.
After a map that it lists in `labelMaps` or `attributeMaps`, the editor completes the keys that
events actually carried. Label maps are every `map[string]string` field that ends in `Labels`, so
`.Event.Labels` and `.Event.Alertmanager.GroupLabels`/`CommonLabels`. Attribute maps are those that
end in `Annotations` and `Attributes`: `.Event.Alertmanager.Annotations`/`CommonAnnotations` and
`.Event.Universal.Attributes`. The editor offers extension fields, `.Event.Universal.Endpoint`
included, even though they are nil on the zero event.

The editor parses the JSON of a card around the actions and not through them, and nothing lints it.
Outside actions it completes Adaptive Card element types, property names and enum values. It reads
them at page load from the own registry and schemas of the vendored `adaptivecards` renderer. A
selector completes label keys and then the recent values of that key, and so does the routing check.

The keys and values come from `GET /api/samples` (`labels` and `attributes`), which
`internal/samples` feeds. `processEvent` hands every Alertmanager and universal event to the sampler
before routing. `Observe` copies the label pairs and the attribute keys (`models.AttributesOf`), and
never attribute values, into a bounded queue without blocking. It drops the event when the queue is
full. One worker goroutine owns a `golang-lru` cache. The worker writes a tuple only when it is new
or its last write is `samples.flush-interval` old. It carries the count that accumulated in between.
It prunes hourly: anything not seen for `samples.retention`, and label values beyond the
`samples.max-values-per-key` most recently seen per key. Replicas that share Postgres add to the
same counts and run the same idempotent prune. See [ADR
0041](adr/0041-editor-completion-from-sampled-labels.md).

### Installing for everyone: `/admin/people`

Teamster registers this page only when the bot is configured and `bot.global-install` is on. The
sidebar lists it for admins only (`Viewer.PeopleEnabled` and `CanManage`). `requestAuthorization`
maps `/admin/people*` and `/api/people/*` to `administer` on `DirectoryInstall`, reads included,
because the page lists people.

The page shows the directory's counts by install state, the latest `directory_runs` row with its
counters and last error, and up to 50 failed or ineligible people (`ListDirectoryUserProblems`).
**Install for all users** posts to `/admin/people/install`, which requests a manual run through
`formPostTo`. A reconciler tick on any replica claims it within 30 seconds. While a run is requested
or running the button becomes a refresh link, and a second request is refused, because the unique
index on active runs answers `ErrConflict`.

`GET /api/people/runs/latest` returns the latest run and the counts, and `POST /api/people/install`
answers 202 with the requested run, or 409 while one is active.

### Managing recipients

`/admin/recipients` lists every recipient, the routes that target them by name, and the blocked
state described in [Event lifecycle](#event-lifecycle). Viewing needs `authz.ActionView` and
unlinking needs `authz.ActionEdit`, both on `authz.Resource{Type: "Recipient"}`. There is no new
Cedar action, because the existing admin/editor/viewer policies already cover both on any resource
type. `POST /admin/recipients/delete` unlinks through `formPost`. It is permitted even when a route
still names the recipient. The page has just shown which routes do, and that makes it an informed
choice, as deleting a destination already works. `GET /api/recipients` and
`DELETE /api/recipients/{id}` are the same two operations over the API, behind the same
authorization. The response type omits `ConversationID`, `ServiceURL`, `AADObjectID` and `TenantID`.
The Bot Framework conversation reference is operational plumbing, and an admin who unlinks someone
has no use for it.

`POST /api/templates/preview` renders a template body against a built-in sample event — one of
`previewSamples`, each tagged with the webhook it comes from — through the same `templates.Render`
the delivery path uses, and returns the Adaptive Card JSON. The browser
draws it with the vendored renderer in `web/vendor`, in a sticky column beside the editor from the
`lg` breakpoint up. A template that fails to render comes back as an error field with status 200,
because a broken template is the answer the operator asked for. The editor offers only the
samples of the webhooks the template is ticked for (all of them when none is), and a preset ticks
its webhook, so a preset never previews on another webhook's event.
The answer also carries `payloads.channel` and `payloads.chat`: the Bot Connector bodies for a
channel post and a chat message. They are built by `channelMessage`, `botChannelMessage` and
`chatMessage` with `bot.ChannelPostBody` and `bot.ActivityBody`, the same code delivery uses, with
placeholder tenant and channel IDs. The preview can switch between the drawn message and either
body ([ADR 0058](adr/0058-preview-shows-the-wire-payload.md)).
That directory's contents are pinned by package and version in `manifest.json`, and
`internal/httpserver/vendor_test.go` verifies each file's SHA-256 against it and that the directory
and the manifest list the same files. `make vendor` re-downloads at the pinned versions from the
npm registry, checking each tarball against the `dist.integrity` the registry publishes for that
version before extracting anything from it. CI runs it on every push because a version bump alone
leaves the stale file and its checksum agreeing with each other; see
[ADR 0031](adr/0031-vendored-browser-libraries-pinned-and-verified.md).

`GET /api/graph/teams` and `GET /api/graph/teams/{id}/channels` read the teams and channels of the
tenant through the Graph client. A five minute in-memory cache sits in front of them, because Graph
throttles and those lists barely change. Teamster does not cache failures. The destination form
ships its Team and Channel fields as ordinary text inputs. A script upgrades them to name-based
selects once those endpoints answer. A missing permission, a throttle or an outage therefore costs
the convenience and not the ability to configure a destination.

### Delegated Teams and channels

`GET /api/graph/my-teams` and `GET /api/graph/my-teams/{id}/channels` are the tenant-wide pair
above, mirrored for the own Teams and channels of the signed-in admin. They do not show everything
that the app-only credential can see. Neither goes through `directoryCache`. The result is per admin
and not tenant-wide, so caching it the same way would leak the Teams of one admin into the picker of
another. Both require `auth-broker-enabled` and a session whose `Source` is `oidc`. A local login
was never federated through Keycloak and has nothing to ask for. Otherwise both answer `409`, which
`pickers.js` treats as "offer only the tenant-wide list."

Teamster never obtains the Entra token behind these calls from Entra directly. The Entra identity
provider link of Keycloak, with **Store Tokens** enabled, keeps the upstream Entra token from the
login that created each session. `{issuer}/broker/{alias}/token` returns it, and refreshes it
upstream itself if needed. `BrokerClient.EntraToken` asks the Identity Brokering API V2 of Keycloak
first (`POST`, with the own client credentials of Teamster and the Keycloak access token of the
session in a form body). It asks V1 only when V2 fails or no client secret is configured (`GET`,
with the access token as bearer). The fallback exists because Keycloak answers exactly one of them
([ADR 0092](adr/0092-identity-brokering-api-v2-with-v1-fallback.md)).
`internal/httpserver/broker.go` keeps only a live Keycloak access and refresh token per session. It
keeps them in a new `broker_tokens` table keyed by session id. It seals them with AES-256-GCM
(`internal/cryptutil`) under a key from `auth-broker-token-encryption-key`. The session id is the
additional authenticated data, so nobody can decrypt a row as if it belonged to a different session.

Refreshing the token is ordinary OAuth2 against the own token endpoint of Keycloak, the same one
that `oidc.go` already discovered for login. Teamster writes a refreshed token back, re-encrypted,
so the next request does not refresh again for nothing. If Keycloak firmly rejects the refresh
token, because it is expired or revoked, Teamster deletes the row. The next attempt then fails fast
and does not retry a dead credential forever. A transient failure to reach Keycloak leaves the row
in place.

`internal/graph.BrokerClient` is the Graph half. It is a plain `*http.Client` with a bearer header
that Teamster sets per call from the Entra token that it just obtained. It is separate from the own
`clientcredentials`-wrapped client of `Client`, because the two credential shapes do not mix. See
[ADR 0037](adr/0037-delegated-teams-via-keycloak-broker-token.md) and [Configuring
Keycloak](keycloak.md).

Regenerating the UI needs `make generate`, which runs templ and Tailwind. Their output is
committed, so building the service does not.

## Admin API

Everything outside `/webhook/*`, `/teamsv2/*` and `/bot/messages` sits behind HTTP basic auth using
`admin-username` and `admin-password`, or a session. `/admin` serves the UI; `/api/templates`,
`/api/destinations`, `/api/routes` and `/api/webhooks` (plus their `/{id}` variants) provide CRUD
over the stored configuration. `POST /api/webhooks/{id}/rotate` mints a new token, and is the only
other place one is ever readable: creating and rotating answer with the token and the full URL,
every later read leaves both empty. `GET /api/recipients` and `DELETE /api/recipients/{id}` list and
unlink recipients — see [Managing recipients](#managing-recipients) — and
`POST /api/recipients/link` is the exception that requires a session specifically — see
[Linking a chat](#linking-a-chat). `GET /api/samples` answers the label keys and values and the
attribute keys the editors complete, to a caller who may edit templates or routes — see
[Editor completion](#editor-completion). `GET /api/tokens`, `POST /api/tokens`
(`{"name": …, "scope": [...]}`) and `DELETE /api/tokens/{id}` list, issue and revoke webhook access
tokens. The answer to the `POST` is the only place a token is ever readable. They are
self-service: a caller sees and revokes their own tokens, a webhook admin everyone's, and a new
token's scope must name only webhooks the caller may `use`
([ADR 0077](adr/0077-scoped-tokens-answer-to-their-creator.md)).

## Configuration

The layers, lowest precedence first, are: kong tag defaults → `TEAMSTER_*` environment variables →
`$XDG_CONFIG_DIRS` files → `$XDG_CONFIG_HOME` file → `./config.yaml` → `--config FILE` → command
line flags. Kong applies resolvers before env-backed defaults, so a config file value beats the
matching environment variable. See [README](../README.md#configuration) for the concrete paths and
[ADR 0001](adr/0001-kong-xdg-configuration.md) for the reasoning.

## Bot configuration

`config.BotConfig` (`bot.*` / `TEAMSTER_BOT_*`) holds a second Entra registration, separate from
`GraphConfig`. `BotConfig` is for the Bot Framework identity that posts channel cards and sends
alerts to the chat of a person ([ADR 0045](adr/0045-channel-delivery-through-the-bot.md), [ADR
0026](adr/0026-alerts-in-a-persons-chat.md)). [ADR
0066](adr/0066-keep-separate-graph-and-bot-registrations.md) keeps it separate, and [Entra
permissions](permissions.md) lists the permissions. Without it no channel delivery succeeds, and
`ServeCmd` logs this at startup.

`bot-service-url`, when set, must be `https`. The token of the bot goes there with every channel
post to a team that is not yet in `bot_teams`. `config.Validate` gates the bot on `bot-tenant-id`,
`bot-client-id` and `bot-client-secret` being set together. If all three are empty, the feature is
off. If you set only one, it is a startup error. This mirrors how `metrics.enabled` gates metrics
today. Once the feature is on, `bot-metadata-url` is required and must be `https`. It is the trust
anchor that Teamster checks every inbound activity against. Teamster therefore refuses an empty or
non-`https` value at startup. It does not register a route that would 502 forever.

`bot-global-install` starts the reconciler described in [Installing the app for
everyone](#installing-the-app-for-everyone). The reconciler reads `bot-app-id`,
`bot-catalog-app-id`, `bot-reconcile-interval`, `bot-reverify-interval` and
`bot-install-concurrency`. The inbound handler reads `bot-welcome-message`. Addressed messages read
`bot-inline-install-budget`, `bot-directory-ttl`, `webhook-max-recipients` and
`webhook-fanout-concurrency`. See [Addressed messages](#addressed-messages).

`validateGlobalInstall` gates the install settings on `bot-global-install`. It requires the bot to
be configured and the app to be findable. It keeps a reconcile at least five minutes apart, and it
caps install workers at 16. Teamster checks `bot-directory-ttl` whenever the bot is configured.
`webhook-max-recipients` is capped at 1000, because a larger audience is a broadcast and not a
message.

`internal/bot.NewClient` mirrors `graph.NewClient`. It is an `oauth2/clientcredentials` flow with
the instrumented transport injected below the transport of oauth2. Teamster therefore measures a
token refresh against the token endpoint and does not bill it to the Bot Connector. `bot.TokenURL`
derives `https://login.microsoftonline.com/<bot-tenant-id>/oauth2/v2.0/token` for
`bot-tenant-type: single`. For `multi` it derives the shared
`https://login.microsoftonline.com/botframework.com/oauth2/v2.0/token`. `bot-token-url` overrides
both. A multi-tenant bot registration authenticates through that shared tenant and not through its
own, and a wrong value 401s every send.

`config.BotConfig.Configured()` is the single place that decides whether the feature is on. It is
the same three-field check that `botConfigured` (`internal/httpserver/bot_auth.go`) used to run
inline. It now lives on the config type, so the HTTP layer and `ServeCmd` share it, and two gates
cannot drift apart. `ServeCmd` constructs a `bot.Client` only when `config.BotConfig.Configured()`
returns true. An earlier version of this code built one unconditionally, because `NewClient` never
fails on an empty configuration. That left the `if s.bot == nil` guards of `httpserver` dead outside
a test that deliberately passes `nil`. The guards are in `replyText` and
`notifyConversationDisplaced` in `bot_messages.go`, and in `notifyUnlinked` in
`notifications_page.go`. It also meant that the unlink button of an unconfigured deployment issued a
real `clientcredentials` token request against three empty strings, and logged a failure, on every
use.

`ServeCmd` holds the client in a locally declared interface variable with the exact method set of
`botSender`, and not in a `*bot.Client`. The variable stays a true nil interface when the feature is
off. If `ServeCmd` assigned a nil `*bot.Client` directly to the `botSender` parameter of
`httpserver.NewServer`, the result would be a non-nil interface that holds a nil pointer. That
interface compares unequal to `nil` on the other side, and it would defeat every one of those guards
the same way.

The same switch makes every route that this feature adds conditional: `POST /bot/messages`, and
`/admin/notifications` with its actions and nav link (see [Self-service:
/admin/notifications](#self-service-adminnotifications)). A deployment that never turns the feature
on exposes no unauthenticated path. It also offers nobody a page that tells them to talk to a bot
that is not there. See [Inbound bot messages](#inbound-bot-messages) for what validates a request
once the route exists, and [Linking a chat](#linking-a-chat) for how a person ends up receiving
anything through it.

### Pacing

Teams throttles the bot as a whole, so every Bot Connector call goes through one `bot.Pacer`
per process ([ADR 0085](adr/0085-pace-bot-connector-calls.md)). `bot.pacing.strategy: process`, the
only strategy so far, holds:

* A token bucket for the process (`bot.pacing.rate`, `.burst`).
* A token bucket per conversation (`.conversation-rate`, `.conversation-burst`). The key is the
  conversation for a send or edit, the channel for a new post, and the person for opening a chat. A
  call takes this token before the global one, so a call that waits in one conversation holds no
  global token.
* A pause that a 429 sets to its `Retry-After`. Every later call waits it out first.

`doRequest` waits on the pacer before each attempt and sends a 429 or 503 again up to `.retries`
times, after `Retry-After` or 1s doubling, capped at `.max-retry-wait`. Teamster retries nothing
else, because after a 502 or 504 the message can have arrived. Every wait ends with the context of
the caller. A synchronous fan-out that runs out of time is therefore a transient failure, as before.
`validatePacing` refuses a zero rate or burst, which would park every call. A broadcast gives each
chunk half of `broadcastStale`, so backoff cannot keep a chunk running past the heartbeat and let a
second replica take it over.

Each replica paces itself. The operator divides the budget of the tenant by the replica count. A
shared budget through Postgres or a NATS work queue is on the [roadmap](roadmap.md).

## Installing the app for everyone

With `bot.global-install` on, `ServeCmd` starts a `people.Reconciler` in every replica ([ADR
0059](adr/0059-install-the-teams-app-for-every-member.md)). It stops with the process context.
Another replica takes over a run that was cut short, or someone requests it again.

Every replica ticks every 30 seconds, offset by a random delay. A tick reads the latest
`directory_runs` row:

* **A run is requested, or running with a heartbeat older than two minutes:** the replica claims it.
  The claim is an `UPDATE ... WHERE`, so only one replica gets it.
* **No run is active and `bot.reconcile-interval` has passed since the last was requested:** the
  replica requests a periodic run. If another replica requested one first, the unique index refuses
  the second request and the replica waits for the next tick.

A run:

1. Lists the enabled members through Graph and upserts each into `directory_users`, stamped with
   the run's start. A 403 `Authorization_RequestDenied` fails the run with an error naming the
   missing `User.Read.All`.
2. Marks everyone not seen since the start as `departed`, but only after a complete listing. A
   listing that fails part-way fails the run and marks nobody.
3. Works through the people who are due, in batches of 100, with `bot.install-concurrency` workers.
   Due means an install state of `unknown`, `removed`, `failed` or `ineligible` whose next attempt
   has come. It also means `installed` but not verified within `bot.reverify-interval`. A manual run
   ignores the next attempt, because an admin asks for one after fixing something. Each person is
   handled once per run.
4. Purges people who departed 30 days ago, and finished runs of the same age.

`people.Installer.Ensure` handles one person:

1. It tries `CreatePersonalConversation` first. That succeeds whenever the app is installed, a setup
   policy included, and then nothing is written to Graph.
2. Otherwise, when installing is allowed, it installs through Graph. The catalog id comes from
   `bot.catalog-app-id` or is looked up once and kept. After the install it asks for the chat up to
   three times, waiting 2 then 4 seconds, because a new installation takes a moment to answer.
3. On failure it records the reason and a next attempt, one hour doubling per attempt up to a week.
   A 403 that is `Authorization_RequestDenied`, or whose message starts `Missing role permissions`
   as the Teams endpoints answer, means that the permission is missing. The rest of the run then
   only discovers chats. An app that the catalog does not have has the same effect. Any other 4xx
   except 429 marks the person `ineligible`. Teamster retries that state on the same backoff,
   because a licence or policy can change.

Teamster writes progress as a heartbeat every 25 people or 30 seconds, whichever comes first. A
heartbeat that changes no row means that another replica took the run over. This replica then stops
without finishing the run.

`people.Resolver` turns an address into a directory user, for [addressed messages](#addressed-messages):

* A GUID is an object id. An address with `@` is a UPN, then a mail address. Anything else is
  invalid.
* A stored row younger than `bot.directory-ttl` answers without Graph.
* An address Graph does not know is remembered for ten minutes, in a map of at most 1024
  entries per process.
* A disabled account, a guest or someone departed is `ineligible`.
* A mail address that Graph finds on more than one user is `ambiguous-address`. This is a permanent
  miss and not an error that a retry can fix.

## Inbound bot messages

**Microsoft's** signature authenticates `POST /bot/messages`, and none of the own credentials of
teamster do. The webhook token and the admin session/basic-auth mean nothing here. The route sits on
the plain mux beside `/webhook/*`. Teamster registers it without a method in its pattern, so its own
internal check produces a `405` for a `GET`. Otherwise the catch-all `/` route of the mux
(`requireSession`) would answer a non-`POST` with a redirect to the login page and not a `405`.

`internal/httpserver/bot_auth.go` implements the [Bot Framework authentication
spec](https://learn.microsoft.com/en-us/azure/bot-service/rest-api/bot-framework-rest-connector-authentication)
end to end. Order matters, and the reasons are in the code:

```text
POST /bot/messages
        │
http.MaxBytesReader (256 KiB)
        │
decode JSON, then the cheap gates (no bearer token touched yet):
  channelId == "msteams",
  personal: type in {message, conversationUpdate, installationUpdate}
  channel:  type in {message, conversationUpdate, installationUpdate}
  any other conversationType refused,
  channelData.tenant.id (if present) matches bot-tenant-id (single-tenant only)
        │
parse "Authorization: Bearer <token>"
        │
fetch bot-metadata-url once, cache issuer + jwks_uri (like oidc.go's discovery)
        │
oidc.NewVerifier(issuer, rateLimitedKeySet(RemoteKeySet), ClientID, RS256, Now = time.Now()-5m)
        │
claims.serviceurl: reject if empty, else trim one trailing slash and compare == activity.ServiceURL (same trim)
        │
fetch the raw JWKS once, cache kid → endorsements; refetch once on an unknown kid
        │
activity.ChannelID must appear in the signing key's endorsements (absent member = none)
        │
        ▼
dispatchBotActivity (conversationUpdate / installationUpdate / message)
```

The gates run before the bearer token, because the `kid` header of a JWT is attacker-controlled and
Teamster reads it before any signature check. An unknown `kid` makes the `RemoteKeySet` of go-oidc
fetch the JWKS cache of this process from the network. A request that never had a chance of being
genuine (wrong channel, wrong type, wrong conversation type, wrong tenant) is therefore refused
before it pays for that.

A shape refusal answers `200` and drops the activity. It does not answer `401`. Microsoft delivered
and signed the activity correctly. To the tooling of Microsoft, any status but 2xx reads as "the
auth of this bot is broken" and not as "this bot ignores this activity". Teamster still counts each
refusal reason separately under `metrics.WebhookReceived`.

Backdating the clock of the verifier by five minutes covers the clock-skew allowance that Microsoft
states for `exp`. go-oidc otherwise gives `exp` zero leeway. The accepted side effect is that `nbf`
tolerates ten minutes, because go-oidc already gives it five.

The service URL comparison is `==`, never `HasPrefix` or `Contains`. Teamster rejects an empty claim
before the comparison, so it cannot match an equally empty body field. `ServiceURL` is concatenated
into the outbound URL that carries the own Bot Connector bearer token of this service. A prefix
match, or a no-op match on two absent values, would send that token to a host that an attacker
chose.

`rateLimitedKeySet` (`bot_auth.go`) wraps the `RemoteKeySet` that go-oidc builds. go-oidc
singleflights *concurrent* callers for the same kid, but it puts no floor between *sequential*
callers. A `kid` that an attacker increments on every request would therefore force one outbound
JWKS fetch per request. That is enough to get this process throttled by Microsoft, which takes
genuine traffic down with it. It would be a self-inflicted, unauthenticated denial of service.

Teamster remembers a kid that verifies, so real traffic never pays again. It lets an unrecognised
kid through only `keyFetchBurst` times per `keyFetchFloor` window. This is a burst and not a single
attempt, because Microsoft keeps more than one signing key valid at once during a rotation. The
second, equally legitimate key of an ordinary overlap must not count as the flood that this defends
against. A kid that the floor denies fails closed.

`verifierFor` and `endorses` also never hold their mutex across the network fetch that populates
them. A mutex ignores context cancellation, so holding one across a 15s call would let the
goroutines of disconnected clients pile up without bound. Concurrent callers on a cold cache wait on
a channel instead. Teamster caches a failed fetch for `negativeCacheTTL`, so a blackholed IdP costs
one timeout every 30s and not one per request.

Teamster counts every refusal through `metrics.WebhookReceived(ctx, "bot", status)` with a distinct
status string. A missing bearer, a failed signature/issuer/audience/expiry check, and an unendorsed
channel are separately countable. The unendorsed channel answers `403` and not `401`, because the
signature is valid and the token does not speak for this channel. A metadata or JWKS fetch failure
answers `502` and not `401`. The own egress of this service failed, which is not evidence of a
forged request, and a retry by the Bot Connector is worthwhile.

A JWKS key that carries no `endorsements` member speaks for no channel. This is the fail-closed
reading. We checked the live document and did not only reason about it. All 220 keys at
`login.botframework.com/v1/.well-known/keys` carry the member, none of them empty, and 74 endorse
`msteams`. Microsoft therefore does not serve an absent member. Reading it as "valid for every
channel" could only weaken the one check that the spec calls mandatory.

Once every check passes, `dispatchBotActivity` always answers `200`. The Bot Connector retries
anything else, and no failure past this point is the kind that a retry fixes:

* `conversationUpdate` with the own id of the bot among `membersAdded` replies with install
  instructions and writes nothing, because an install is not consent. The own id is the Teams id of
  the bot in this conversation, `28:<app-id>`. Teamster reads it from `recipient.id` and not from
  the configured App ID.
* `conversationUpdate` that names the bot itself among `membersRemoved` retires the link for that
  conversation and replies with nothing. The bot was just removed, so there is nowhere to reply to.
  Teamster ignores any other member that leaves. See [ADR
  0032](adr/0032-retiring-a-link-from-the-chat.md).
* `message` that *is* `unlink`, `stop` or `unsubscribe`, once Teamster strips the mention of the
  bot, retires the link for that conversation and confirms in the chat. The whole message must
  match, and Teamster does not search. `unlink` is an ordinary word where a link code is not, so
  "how do I unlink this chat?" does not match.
* `message` normalizes the text. It strips `<at>...</at>` mention markup, using `entities[]` where
  present. It unescapes HTML entities and upper-cases the text. Then it finds the first run that is
  shaped like a link code and tries to redeem it. See [Linking a chat](#linking-a-chat).
* Every activity that reaches this point refreshes the `ServiceURL` of a known recipient from the
  activity, if the conversation already belongs to one. This applies to a `message`, and to a
  `conversationUpdate` that is not the install of the bot itself. This is the only signal that Teams
  gives that a conversation moved to a different regional endpoint. `message` is what actually
  arrives for a personal-scope bot. A `conversationUpdate` beyond the initial install almost never
  arrives.

A `channel` activity is a team's, and it only records where the bot is installed (ADR 0045). It is
keyed by `channelData.team.aadGroupId`, the Graph team id that a destination stores. Teamster
ignores it without one.

* An install event (`installationUpdate` add or add-upgrade, or the bot in `membersAdded`)
  upserts the `bot_teams` row with the activity's service URL and tenant.
* A removal event (`installationUpdate` remove, the bot in `membersRemoved`, or `teamDeleted`)
  deletes the row.
* Any other verified team activity upserts too, which refreshes the service URL.

Nothing is ever sent into a team from here, and a message in a channel is not read. Link commands
stay personal.

Both retirement paths resolve the conversation to a recipient with `GetRecipientByConversation`.
They delete through `store.DeleteRecipient`, which cascades the active-event rows in its own
transaction. Controlling the chat is the whole authorization. Linking grants access, and therefore
needs a code that an admin-UI session minted. Unlinking only ever revokes, and only for the
conversation that the activity arrived on.

### Commands in the personal chat

`dispatchBotActivity` hands a personal `message` to `handleBotMessage`. There,
`parseBotCommand` (`bot_commands.go`) runs first, after the bot's mention is stripped:

* A bare word is a command only as the whole message. The manifest lists the commands this way,
  because Teams shares its `/` menu with every app
  ([ADR 0068](adr/0068-commands-are-words-addressed-to-the-bot.md)).
* A first word starting with `/` is a command too, with or without words after it.
* Anything else falls through to link-code detection, unchanged.

The commands:

* `help`
* `status`: the recipient behind the conversation, its blocked flag, and the routes naming it.
* `test`: sends a fixed alert through `deliverToRecipientOnce`, the same path an untracked routed
  alert takes. Its source is `universal`, so it renders with that webhook's default template.
* `unlink`, with `stop` and `unsubscribe` as synonyms.

Replies are Markdown through `replyText`, best effort like every other reply. A store or delivery
failure answers with the request reference rather than the error
([ADR 0048](adr/0048-bot-answers-commands-in-the-personal-chat.md)).

With `bot.global-install` on, the chat is managed
([ADR 0061](adr/0061-no-opt-out-when-installed-for-everyone.md)):

* `unlink` and its synonyms answer `managedUnlinkReply` and delete nothing, and `help` answers
  `managedHelpReply` without them.
* `status` in a chat with no linked recipient says that IT sends messages there. `test` replies with
  the test text directly.
* `unlinkNotifications` refuses with the `managed` key, and the page hides its button.

### Commands in a team channel

Teams sends a channel `message` to the bot only when it @mentions the bot ([ADR
0069](adr/0069-the-bot-answers-commands-in-team-channels.md)). `dispatchBotActivity` records the
team first, as for any team activity. Then it hands the message to `handleChannelMessage`
(`bot_channel_commands.go`). That parses the message with the same `parseBotCommand`. Teamster never
reads a link code in a channel.

The channel is `channelData.channel.id`, or the conversation id without its `;messageid=` suffix
when that field is missing. Together with `channelData.team.aadGroupId`, it picks out the
destinations that name this channel.

* `help`: the channel commands.
* `status`: the destinations naming the channel, whether one is the global default, and the routes
  that name one of them directly.
* `test`: a fixed alert through `deliverToChannelOnce`, posted to the first destination by name. It
  goes through the same untracked path and the same `bot /test` metric label as the personal
  `test`.
* `unlink`: says that unlinking is personal.

Replies go into the thread of the mention, because the conversation id carries `;messageid=`.

### Personal installs

`activityShapeRefusal` admits personal `installationUpdate`. Whatever the setting,
`dispatchBotActivity`:

* records an install (`installationUpdate` add or add-upgrade, or the bot in `membersAdded`) on
  the sender's `directory_users` row through `recordDirectoryChat`, creating a bare row when no
  run has listed them;
* marks the row `removed` on a removal, so the next run reinstalls;
* refreshes the row's conversation and service URL from every other personal activity
  (`refreshDirectoryChat`).

Only the `conversationUpdate` greets. It sends the link instructions, or with global install on,
`bot.welcome-message` when it is set. With global install on, a removal no longer calls
`retireLink`.

## Linking a chat

With `bot.global-install` on, none of the codes in this section are used. Teamster binds the chat
from the sign-in ([ADR 0065](adr/0065-your-own-chat-is-found-from-your-sign-in.md)). `verifyIDToken`
keeps `object_id` (from `auth.object-id-claim`, which the same `claimLookup` finds as for the
roles), `username` and `email_verified` in the identity of the session.

`bindOwnChat` matches them against the directory through the `peopleFinder`, in this order: object
id, username equal to the UPN, verified email. It then upserts a recipient keyed by the session
subject with the chat of the person. It runs after the callback and from the notifications page,
both without installing. **Set up my chat now** (`/admin/notifications/setup`) runs it with
installing allowed. A local login never binds. Teamster refuses minting, cancelling,
`POST /api/recipients/link` and a code typed into the chat. `followPersonsChat` moves every
recipient with the object id of a person onto the chat that the bot records for them. It uses
`UpdateRecipientChatsForObjectID` and the index that SQLite `0022` / Postgres `0019` add.

`POST /api/recipients/link` mints a one-time code that is bound to the own subject of the caller.
The person types or pastes the code to the bot in their 1:1 Teams chat. The endpoint requires a real
session: `currentSession`, and not the principal that a middleware already attached to the request.
`basicAuth` authenticates every script as the *configured admin username*. Minting a code under that
subject would bind a chat to "the admin account" and not to whoever holds the shared password. A
basic-auth caller gets a `403` that names the reason.

Authorization maps the path to `authz.ActionLink` on a `Recipient` resource, which `Role::"viewer"`
and up have. The on-call person that this feature is for is typically not an editor.
`requestAuthorization` special-cases the path. Without that, the path would fall to the generic
`Page`/`edit` mapping, and a viewer is refused there.

The code is twelve symbols from a 31-symbol alphabet that excludes `0/O` and `1/I/L` (~59.4 bits).
Teamster draws it with `crypto/rand` via the rejection sampling of `math/big.Int`. Rejection
sampling is needed because 31 does not divide evenly into 256, and it keeps the draw unbiased.
Teamster displays the code grouped as `XXXX-XXXX-XXXX`, and stores and matches it without the
dashes.

Minting a code first deletes every code that the subject already had outstanding. Otherwise old
codes pile up until the hourly sweep, and each live code widens what a guess has to beat. Minting
retries on a primary-key collision (`store.ErrConflict`) and does not surface it as a `500`. The
code expires after ten minutes. The transcript that it sits in is reason enough to keep it short.

Redemption spends the code first. `TakeLinkFlow` runs on the plain store and not inside a
transaction, so Teamster deletes the row whether or not anything after it succeeds. Nesting it
inside a transaction that could later roll back would silently un-spend the code, and someone could
retry the same code. A rollback could come from an expired code, or from a failure in the
create/update that follows. `GetRecipientBySubject`, then an update or a create, then runs inside
one `store.WithSerializableTx`. Two live codes for the same subject that are redeemed concurrently
would both miss the lookup and both try to insert. Only the unique index on `subject` catches that,
after the fact.

`Subject` on the resulting `Recipient` comes from the redeemed `LinkFlow` alone and never from the
activity. The activity is only ever the phone that somebody happened to be holding. An unrecognised
or expired code gets the same neutral reply either way, so a guess learns nothing about how close it
was.

Redemption also carries two updates for whoever already held the link of the subject. First, an
absent tenant in `channelData` (Teams omits it for some activity shapes) never overwrites a
previously-known-good tenant. Second, a redemption that moves the conversation sends the *previous*
conversation a notice that it was displaced. This is the shape that a leaked code takes when it
hijacks the alert stream of someone else. Teamster sends the notice via the bot client, once the new
binding has committed. See [ADR 0026](adr/0026-alerts-in-a-persons-chat.md) for why this feature
exists at all. An adversarial review of the previous PR found unlinking, below, missing from it. A
person can unlink themselves there. An admin can unlink anyone from [Managing
recipients](#managing-recipients).

### Self-service: `/admin/notifications`

`GET /admin/notifications` is a page like any other under `requireSession`, offered to `viewer` and
up. Linking or unlinking a chat is a person who manages their own membership and does not administer
anyone else's. For this reason Teamster does not fold it into the configuration pages or gate it
behind `CanManage`, as it does for the configuration and permissions panels. Teamster registers or
renders the page, its two POST actions and its user menu entry (`usermenu.templ`, gated on
`Viewer.NotificationsEnabled`) only when `config.BotConfig.Configured()` reports that the bot is on.
See the bot configuration section above for why. Nobody can redeem a code that is minted here on a
deployment that never registered the endpoint where the code is typed.

`handleNotificationsPage`, `handleMintLink`, `cancelLink` and `unlinkNotifications`
(`internal/httpserver/notifications_page.go`) resolve *who* is asking from
`currentSession(r).Subject`. They never use the principal that a middleware already attached, and
never use an id that a form carries. The reason is the same as for `handleLinkRecipient`.
`basicAuth` authenticates every script as the configured admin username, and nothing under `/admin/`
treats it as a session in the first place. `requireSession` therefore redirects a basic-auth-only
request to sign in before it reaches these handlers.

`TestNotificationsHandlersResolveIdentityFromTheSessionNotThePrincipal` pins this. It calls the
handlers directly with a principal that it manufactured to disagree with the session. Through the
real mux the two are always equal, because `requireSession` is the only thing that sets the
principal, and it always sets it from that same session. No request that is built through the mux
can tell a `currentSession(r)` implementation apart from a `principalSubject(r)` one.

`requestAuthorization` maps every path that is `/admin/notifications` or starts with
`/admin/notifications/` to `Recipient`. The match is anchored on the trailing slash and is not a
bare prefix. An unrelated future path that merely starts with the same characters, such as
`/admin/notification-rules`, therefore does not inherit this mapping by accident. A `GET` falls
through to the generic method-based mapping below it. It gets `authz.ActionView`, the same as any
other page that a viewer can read. Only the two POSTs (mint, and unlink) plus the cancel action get
`authz.ActionLink`, the mapping that `/api/recipients/link` already used.

Mapping the read to `view` and not to `link` matters for a deployment that defines its own role and
permits `view` without `link`. That role sees the nav link, which is unguarded because Teamster
offers it to every signed-in person. It must not then get a bare `403` when it reads the page.

The page never renders `Recipient.ConversationID` or `.AADObjectID`. Both are opaque Bot Framework
and Azure AD identifiers, and there is no reason for them to be in a screenshot or a support ticket.
`Recipient.Name` is the Teams display name of whoever last redeemed a code. An attacker controls it,
and its length is unbounded. Teamster truncates it to `maxDisplayNameLength` (80 runes) before it
reaches the page.

The page shows the truncated name and `CreatedAt` ("linked since"). It shows `UpdatedAt` ("last
changed") only when it differs from `CreatedAt`. The wording says plainly that a service-url refresh
(`refreshRecipientServiceURL`) updates the same field that a new redemption does. A change there
alone is therefore not proof of a takeover, and it is only something to notice. The page offers a
button that calls `handleMintLink` and one that posts to `cancelLink`. Once the chat is linked, it
also offers one that posts to `unlinkNotifications`.

Every response that `renderNotifications` writes carries `Cache-Control: no-store` and
`Pragma: no-cache`. This matters for the same reason that minting renders inline and not through a
redirect (see below). A code that the page shows once is still in the response *body*. no-store
keeps a body out of the disk cache of a shared machine and out of the Back button of a signed-out
browser. A clean URL or a quiet access log does nothing about either.

Minting renders the result **in the same response**. It does not use the redirect-with-notice
pattern that every other admin form in this package uses (`formPost`/`redirectTo`,
`internal/httpserver/admin_ui.go`). A minted code is live for ten minutes. Putting it in the query
string of a redirect would leave it in the URL and in any access log for that whole window. A page
that shows a person their own credential is not meant to do that. `formPostTo` generalises
`formPost` to redirect somewhere other than `/admin`. `cancelLink` and `unlinkNotifications` use it.
Neither notice holds anything sensitive, so the ordinary pattern applies there.

`?notice=` and `?error=` on this page are a **closed set**. This differs from `Page` in
`admin_ui.go`, whose same-named parameters carry whatever text a handler in that file composed, and
Teamster renders them verbatim. `notificationsQueryNotice`/`notificationsQueryError` map a handful
of recognised values (`unlinked`, `canceled`, `nothing_to_unlink`, `unlink_failed`, `cancel_failed`,
`sign_in_required`) to catalog text. They render nothing for anything else.

The entire purpose of this page is to instruct someone to type a credential into a chat. That is
exactly the shape of a phishing link: "click here, then send the code below to the bot". The page
would render such text in its own trusted `role="alert"` styling to whoever follows the link while
signed in. `cancelLink` and `unlinkNotifications` therefore return one of the recognised keys above
and never catalog text. Nothing free-form ever reaches the query string that this page reads back.

`Recipient == nil` alone makes a lookup failure and "not linked" look the same. That is the wrong
thing to tell someone who is linked but whose lookup just failed. In that case `notificationsPage`
sets `Notifications.StatusUnknown` alongside `Error`. The template renders a third, distinct message
and does not fall back to "not linked". `handleMintLink` checks the same flag before it touches
`page.Notice`/`page.Error`. The page already reported a load failure. A mint outcome says nothing
about whether that earlier lookup can be trusted, so it leaves the load failure alone. This holds
whether the mint itself then succeeds or fails.

`cancelLink` calls `DeleteLinkFlowsForSubject(session.Subject)`. The page offers it regardless of
whether the caller is currently linked. It is the only way to invalidate a code once it is minted.
`createLinkFlow` already retires the outstanding code of a subject the moment it draws a new one.
But that does not help if someone pasted a code into the wrong window and nobody wants a replacement
yet. Until now there was no way to kill such a code before its ten-minute TTL ran out.

`unlinkNotifications` deletes exactly the row that `GetRecipientBySubject(session.Subject)`
resolves. Then it tells that conversation, on a best-effort basis, that it was unlinked, via the bot
client. This is the same fire-and-forget shape that `notifyConversationDisplaced` already uses for a
displaced link. Teamster logs a failure and does not surface it, because the unlink itself has
already committed. Naming the id of another row in the form, or on the query string, reaches
nothing, because nothing here reads one.

[`manifest/`](../manifest/) holds the Teams app package, `manifest.json` plus two icons. An operator
uploads it to Teams admin center so that the bot can be installed at all. It is packaging metadata
for the Teams catalog. `internal/config` does not read it at startup. See
[`manifest/README.md`](../manifest/README.md) for what to replace before packaging.

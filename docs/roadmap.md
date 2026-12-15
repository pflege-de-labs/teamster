# Roadmap

Planned work that is not implemented yet, in the order we intend to build it. We design each feature
before we implement it. A feature pull request has a short design note, and an [ADR](adr/) when it
changes how components are structured. One pull request holds one feature.

This file records intent, not commitments. When a milestone ships it is removed from here and
recorded in the [changelog](../CHANGELOG.md), and its behaviour is documented in the
[README](../README.md). Milestones keep their numbers, because ADRs cite them. The design notes
of milestones 1–19 and 20.1, which ADRs also refer to, are in this file as of commit `241cd4c`.

Every milestone works within the [constraints in the architecture](architecture.md#constraints).

## Milestone 20 — Talking to the bot

Commands in the personal chat shipped in 0.8.0
([ADR 0048](adr/0048-bot-answers-commands-in-the-personal-chat.md)). Commands in team channels
followed ([ADR 0069](adr/0069-the-bot-answers-commands-in-team-channels.md)).

### 20.3 `route key=value,…`

Creates a route from the chat to the chat it was sent in, a channel or the sender's own personal
chat. The selector is parsed into the same `map[string]string` that `parseSelector` produces. Commands
are named without a slash ([ADR 0068](adr/0068-commands-are-words-addressed-to-the-bot.md)), so the
parser has to accept `route` followed by arguments. Today a bare word counts only as the whole
message.

* **Team owners** create the route directly. Ownership is read from the Graph team members
  (`roles` contains `owner`). This needs `TeamMember.Read.All`, and a destination for the channel,
  created on demand.
* **Everyone else** gets a proposal card. Its button links to `/admin/routing` with the selector and
  target filled in. An editor approves it through the normal `formPost` and Cedar path.

### 20.4 More commands

* `alerts`: the alerts currently active in this chat or channel. Needs a per-recipient query on
  `active_alert_recipients`.
* `routes`: the routes that reach here, inherited ones included.
* `whoami`: the AAD object id, tenant and conversation id, for support.
* `mute <duration> [selector]`: needs a table of its own.
* `ack`: needs Alertmanager silences.

## Milestone 21 — The Teams app package from teamster

A `teamster manifest` subcommand and a download on `/admin/teams` build the app zip from one shared
builder.

* Inputs: `bot.client-id`, `bot.app-id` (added for milestone 23), the developer fields, and a
  version derived from the release. With `bot.global-install` on, `unlink` is left out of the
  command list.
* The app ID and bot ID then cannot drift apart from the running configuration, and every release
  is newer than the installed app.
* The download is admin-only through Cedar.
* Needs an ADR, because configuration replaces the hand-edited `manifest/manifest.json`.

## Milestone 22 — Personal routes for others, by grant

Grant a user or a group the right to route to someone else's chat. This is a permission row
`deliverToRecipient` on `User::"<subject>"`
([ADR 0075](adr/0075-own-and-share-records-through-generated-policies.md)). What is left is offering
it on the notifications page, and letting `User` be a permissioned type.

## Milestone 23 — Messages to individual people

Three parts are built: installing the app for everyone, messages addressed to the people they name,
and binding a user's own chat from their sign-in ([ADR
0059](adr/0059-install-the-teams-app-for-every-member.md) to [ADR
0065](adr/0065-your-own-chat-is-found-from-your-sign-in.md)). See the [changelog](../CHANGELOG.md).
What is left:

### 23.4 Idempotent one-shot fan-out

A one-shot event (no `state`) retried after a 502 reaches everyone again. An explicit `key` can
serve as an idempotency key for a short window. Build it only if senders need it.

### 23.5 Verify against a real tenant

Four questions are open:

* Does the Bot Connector accept an Entra object id as the member of a new personal conversation?
* Does the public service URL work before any activity has arrived?
* Does `From.aadObjectId` on a personal install event name the person when Graph did the install?
* How long does a first run on a large tenant take under Graph's throttling?

## Milestone 24 — Announcements

Broadcasts to everyone the bot can reach are built. A broadcast uses `"broadcast": true`. Teamster
accepts it with 202 and delivers it in a leased background run with progress. It has its own Cedar
action ([ADR 0083](adr/0083-broadcasts-run-in-the-background.md)). See the
[changelog](../CHANGELOG.md). What is left:

### 24.1 Each person exactly once

A takeover repeats the chunk the previous owner was sending, so up to 25 people get a broadcast
twice. Two ways to close it, to be decided in an ADR:

* **Completion tracked in the database.** A row per person and broadcast. Teamster claims it before
  the send and completes it after, as `active_event_recipients` does for a tracked event ([ADR
  0064](adr/0064-chat-claims-for-people-share-the-recipient-table.md)). A takeover skips completed
  rows and waits out claims in flight. It costs two writes per person.
* **NATS JetStream as the queue.** One message per person, published with a `Nats-Msg-Id` of
  broadcast and person. A durable work-queue consumer with explicit acks reads it, and every replica
  shares that consumer. Redelivery replaces the lease and the cursor. It makes NATS a delivery
  dependency rather than an export ([ADR 0071](adr/0071-publish-audit-events-to-nats-jetstream.md)),
  and the chart can declare the stream and consumer ([ADR
  0079](adr/0079-the-chart-declares-the-audit-stream-through-nack.md)).

Either one must also retry a failed send instead of only counting it.

### 24.2 The rest

* Cancelling a broadcast that is waiting or running.
* An Entra group as the audience instead of everyone.
* An audit event of who broadcast what, and to how many.

## Milestone 25 — Pacing across replicas

Every Bot Connector call is paced per process, and a 429 holds back the calls behind it ([ADR
0085](adr/0085-pace-bot-connector-calls.md)). Each replica has a budget of its own, so the operator
divides the tenant's budget by the replica count. Two more values for `bot.pacing.strategy` can
share one budget:

### 25.1 `database`

One budget for every replica, shared through Postgres. A row per time slot holds the tokens that a
call claims. A 429 writes a pause for everyone. It is exact, but it costs a round trip per call.
SQLite has only one replica and does not need it.

### 25.2 `nats`

Every send is published to a JetStream work queue and drained by one paced consumer. It shares
both the budget and the pause, and it is the same queue 24.1 weighs for sending to each person
exactly once. It makes NATS a delivery dependency
([ADR 0071](adr/0071-publish-audit-events-to-nats-jetstream.md)).

## Milestone 26 — Record pages for every resource

The other resources get list, record and new pages on the frame of [ADR
0105](adr/0105-give-each-record-a-page-of-its-own.md). Each resource gets one pull request, in this
order:

1. Routes: a tree in the list, and the new page takes `?parent=<id>`.
2. Groups.
3. Access tokens: the secret is shown once.
4. Recipients and users: unlink or disable only.
5. Delivery permissions: list and new only.

Each keeps its old `?edit=` link working with a 301.

## Milestone 27 — MCP

Tokens, settings, the `/mcp` endpoint and the Claude Code plugin have shipped
([ADR 0106](adr/0106-mcp-tokens-answer-to-their-creator.md),
[ADR 0107](adr/0107-mcp-endpoint-over-the-admin-api.md),
[ADR 0108](adr/0108-claude-code-plugin-marketplace.md)). Still to come, one pull request each:

* Cedar caps for MCP: policies that match on `context.via == "mcp"`, so an operator can hold an
  assistant back further than its user.
* The MCP OAuth authorization flow: protected resource metadata, browser sign-in and consent, so
  a client needs no pasted token.
* Further tools: webhooks, sharing and grants, global defaults, import and export.

## Milestone 28 — Universal endpoints, plugins and admin pages

Endpoints with verifiers and jq transformers have shipped
([ADR 0113](adr/0113-transform-foreign-senders-at-universal-endpoints.md)). Still to come, one pull
request each. The design is in
`docs/superpowers/specs/2026-12-14-universal-webhook-plugins-design.md`.

* **Plugins.** A plugin is a named, versioned JSON document with a verifier, settings and a jq
  program. Built-in plugins ship in the binary, with an Anthropic plugin first. Admins install more
  at runtime through `/api/webhook-plugins`, and an endpoint pins one version. `teamster export`
  and `import` carry plugins and endpoints without secrets.
* **Admin UI and MCP.** Pages for plugins and inbound endpoints, with the preview. MCP tools for
  plugins and endpoints that never return a secret.

## Follow-ups from shipped work

Smaller items left open when a milestone shipped. Each is picked up on its own.

* **Preview from sampled labels.** Build the preview event from the labels in `event_samples`, so
  the preview shows what a template renders for the events a deployment really gets
  ([ADR 0041](adr/0041-editor-completion-from-sampled-labels.md)).
* **Retire `X-Teamster-Token`.** Remove the header in a breaking release, and decide whether
  `webhook.token` stays as the declarative bootstrap token
  ([ADR 0044](adr/0044-webhook-access-tokens.md)).
* **Bearer tokens on `/api`.** Scoped tokens can admit scripts to the admin API, with the same
  double check as the webhooks ([ADR 0077](adr/0077-scoped-tokens-answer-to-their-creator.md)).
  Basic auth with the local credentials is the only way in today. MCP tokens do not open `/api`.
* **Install the Teams app into a team from Teamster.** Graph allows it. A separate ADR must decide
  whether Teamster does it ([ADR 0045](adr/0045-channel-delivery-through-the-bot.md)). Installing
  for people is milestone 23.
* **Verify bot delivery against a real tenant.** Three questions are open. Does an edit through the
  stored conversation id update the channel post? Does an app upgrade re-send install events? Can
  the bot post to private and shared channels?
* **Where Cedar policies live.** Grants are generated policies ([ADR
  0075](adr/0075-own-and-share-records-through-generated-policies.md)). The role policies are still
  embedded. An operator file of extra policies is still open ([ADR
  0012](adr/0012-role-based-authorization.md)).
* **Activity-feed notifications.** Route C from milestone 13: `sendActivityNotification` with
  `TeamsActivity.Send`, a notification rather than a chat message. Use it if you want a lighter
  option than the bot ([ADR 0026](adr/0026-alerts-in-a-persons-chat.md)).
* **Stop closing per-alert Alertmanager cards.** Remove `closeLegacyAlertCards` once no
  installation can still hold a card posted per alert before
  [ADR 0084](adr/0084-an-alertmanager-notification-is-one-event.md).
* **Visual card designer.** Not planned. [ADR 0014](adr/0014-card-editor.md) records why. A case to
  supersede it goes in that ADR.

## Sequencing

| Order | Item | Depends on | Blocked by |
| --- | --- | --- | --- |
| 1 | 20.3 `route` from a chat | — | `TeamMember.Read.All` consent |
| 2 | 21 App package from teamster | — | — |
| 3 | 22 Personal routes by grant | — | — |
| 4 | 20.4 More commands | — | — |
| 5 | 23.4–23.5 Messages to individual people, the rest | 23 | a test tenant for 23.5 |
| 6 | 24.1 Broadcasts exactly once | 24 | — |
| 7 | 24.2 Announcements, the rest | 24 | — |
| 8 | 25 Pacing across replicas | — | the 24.1 decision for 25.2 |
| 9 | 26 Record pages for every resource | — | — |
| 10 | 27 MCP | — | — |

Follow-ups are unordered and can be pulled in between milestones.

## Open questions

* Does a message that carries only text still update in place when an event closes? Or is editing a
  plain message in Teams confusing in a way that editing a card is not?
* Read replicas. Nothing routes a read anywhere in particular, and `target_session_attrs` is only
  reachable through the connection-URL escape hatch. Is it worth a first-class setting, or is the
  read load too small to matter?
* The directory cache is per-process, so every replica warms its own and each pays Graph for it. A
  shared table, or leave it?
* `sweepSessions` runs hourly in every replica against the same tables. It is an idempotent set
  delete with no user-visible effect, so running it twice is harmless. Leader election adds a lease,
  renewal and clock assumptions to protect a `DELETE`. Do we leave it, or is the waste worth
  removing?
* Nothing stops two routes claiming `is_default`. `selectRoots` takes whichever sorts first. A
  partial unique index can express it, but it is a new rule rather than a race. A migration fails on
  an installation that already has two, so it needs its own thought. Destinations already have such
  an index, since the global default was introduced with it ([ADR
  0038](adr/0038-global-default-destination.md)).
* pgbouncer in transaction-pooling mode: safe, or does the store hold session state? Prepared
  statements and advisory locks are session-scoped, so this needs an answer before it is documented
  as supported.

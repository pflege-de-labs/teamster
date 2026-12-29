# Changelog

Notable changes to the Teamster service, one entry per release tag `vX.Y.Z`. The Helm chart is
versioned separately; see [charts/teamster/CHANGELOG.md](charts/teamster/CHANGELOG.md).

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/). Before 1.0.0 a minor release may break things; those
entries are marked **Breaking**. How each feature works is in the [README](README.md) and the
reasoning behind it in the [ADRs](docs/adr/).

## [Unreleased]

## [0.23.2] — 2026-12-29

### Fixed

* Closing an event no longer fails with `502` when its routes stopped delivering to a chat or a
  channel while the event was open. The sender retried without end, and Alertmanager reported
  `AlertmanagerFailedToSendAlerts`. The close now goes out with the default template of the source.

## [0.23.1] — 2026-12-15

### Fixed

* Signing in, through the identity provider or with the local login, now lands on the page that
  asked for it, not on the routing page. See [ADR
  0115](docs/adr/0115-return-to-the-requested-page-after-sign-in.md).

## [0.23.0] — 2026-12-15

### Added

* `POST /webhook/universal/{endpoint}` takes the body of a sender that cannot be reshaped. The
  endpoint verifies the sender (`bearer`, `standard-webhooks` or `hmac-sha256`), turns the body into
  universal payloads with a jq program, and delivers them through the normal universal path. A retry
  of a message without `state` is not posted twice. `/api/universal-endpoints` manages endpoints and
  previews a program. Routes can select on the label `teamster_inbound`, and templates read the name
  as `.Event.Universal.Endpoint` and the key as `.Event.Key`, `<endpoint>:<key>`. New settings:
  `webhook.secret-key`, `webhook.transform-timeout` and `webhook.max-transform-outputs`. See [ADR
  0113](docs/adr/0113-transform-foreign-senders-at-universal-endpoints.md).

### Fixed

* A destination or webhook endpoint shared with an Editor or Viewer whose role is limited to other
  Teams no longer answers `404`. The record now shows in the list, on its page and in the API. The
  grant decides what else the holder can do: an owner can rename or delete the destination. Routing
  into it still needs the role's delivery permission. See [ADR
  0114](docs/adr/0114-a-record-grant-shows-the-record-past-the-role-scope.md).

### Security

* An Editor whose role is limited to some Teams was able to delete any destination outside them
  through the form `POST /admin/destinations/delete`. The form now checks the scope like the API.
* The image is built with Go 1.27.5, which fixes standard-library advisories in `encoding/json`,
  `encoding/json/v2`, `mime`, `mime/multipart` and `net/http`.

## [0.22.0] — 2026-11-25

### Changed

* The template preview offers only the samples of the webhooks a template is ticked for, and has
  new ones that read differently: an Alertmanager alert resolved, a universal disk alert in place
  of the memory alert, a maintenance notice as the general message, and a password reminder to one
  person. The sample keys the preview API takes are unchanged; `alertmanager-resolved` and
  `password-reminder` are new.

* The webhook and message level forms on `/admin/access` and the **Add member** form of a group
  pick the principal from a searchable list of users, groups, provider groups and roles instead of
  taking an id typed by hand. Someone who has not signed in yet is entered under **Someone not
  listed**. The JSON APIs are unchanged
  ([ADR 0109](docs/adr/0109-principals-with-one-searchable-picker.md)).

* A group's page is split into **Members**, **What this group may do** and **Who may manage this
  group**. The middle section lists the records the group reaches that the reader may read,
  directly or through a parent group or role, with the reason, and for admins its webhook and
  message levels. A direct grant can be edited in place. `/admin/access?grant_to=group:ID` starts
  the batch picker on the group
  ([ADR 0110](docs/adr/0110-answer-access-questions-with-the-authorizer.md)).

* The access check on `/admin/access` answers two questions in tabs. **Who can ...?** takes an
  action and a record and lists every signed-in user who may, with the deciding policies, optionally
  narrowed to one principal; it asks every signed-in user, page by page. **What may ... do?**
  does the same for a user, group, provider group or role. A reason names a group only to someone
  who may read it, and says "another group" otherwise. Old `?subject=` links
  still work ([ADR 0110](docs/adr/0110-answer-access-questions-with-the-authorizer.md)).

* The admin UI credits the gopher image to Renée French under CC BY 4.0, at the foot of the
  sidebar and below the sign-in page.

### Fixed

* A route label in the routing graph that has keyboard focus, or was clicked, was drawn with a
  garbled second line under it. The focus is now a ring around the node instead of an underline.

* With more than 200 signed-in users, grants, levels and group members named the users past the
  first 200 by their subject, and the principal pickers could not offer them. Names now resolve
  for every user, and typing in a picker searches all users
  ([ADR 0111](docs/adr/0111-look-up-principals-past-the-first-page.md)).

* Choosing the **Universal webhook** preset in the template editor left the preview on the
  Alertmanager sample, so it failed with `nil pointer evaluating *models.UniversalEvent.Attributes`.
  It now switches to the open-event sample.

* The webhook and message level forms on `/admin/access`, and `PUT /api/access/webhooks` and
  `/api/access/messages`, saved a level for a group that does not exist — typically a group typed
  by its name instead of its id. The grant matched nobody but was listed as if it worked. They now
  refuse an unknown group; setting such a row to `none` still clears it.

* The webhook and message level lists on `/admin/access` name a group without its id; the id shows
  on hover.

* A webhook or message level could only be removed by retyping the principal's id and saving
  `none`. Each row in those lists now has a **Revoke** button.

## [0.21.1] — 2026-11-11

### Fixed

* The MCP section of `/admin/tokens` showed the endpoint on the webhook host (`server.webhook-url`),
  which a deployment with separate hostnames does not route `/mcp` to. It now shows the admin UI's
  host, `server.external-url` when set.
* An MCP client that was refused looked for OAuth metadata under `/.well-known/` and was redirected
  to the login page, which it reported as a failure to connect. Those paths now answer 404.

## [0.21.0] — 2026-11-11

### Added

* MCP tokens: with `mcp.enabled` on, every signed-in user can mint a `tmcp_` token at
  `/admin/tokens`, read or write, that acts as its creator and never further. Minting and revoking
  are audited
  ([ADR 0106](docs/adr/0106-mcp-tokens-answer-to-their-creator.md)).
* `/mcp`, an MCP endpoint for AI assistants, with 20 tools over templates, destinations, routes,
  routing dry-runs and Teams lookups. It runs each tool as the token's creator through the admin
  API, so permissions, grants and audit apply unchanged; `mcp.read-only` withdraws every write tool
  ([ADR 0107](docs/adr/0107-mcp-endpoint-over-the-admin-api.md)).
* A Claude Code plugin marketplace in this repository: `/plugin install teamster@teamster` adds the
  MCP server, asking for the URL and token, and a skill that teaches the routing workflow
  ([ADR 0108](docs/adr/0108-claude-code-plugin-marketplace.md)).
* Alertmanager events carry the label `teamster_receiver`, the receiver Alertmanager sent them
  through, so a route can follow the channel an Alertmanager route tree picked
  ([ADR 0104](docs/adr/0104-the-alertmanager-receiver-is-a-label.md)).
* The admin UI shows a progress bar under the header while a page takes longer than a moment to
  load, so following a link to a slow page — **Teams**, which asks Microsoft Graph first — visibly
  does something.

### Changed

* The admin sidebar has four collapsible groups: Configuration, Delivery, Access and Administration.
  A group you close stays closed
  ([ADR 0103](docs/adr/0103-group-the-admin-sidebar-and-give-each-resource-a-page.md)).
* Routes, templates, destinations, webhooks and delivery permissions each have a page of their own
  instead of tabs on `/admin`. Old `/admin?tab=` and `/admin?edit=` links redirect to them.
* Destinations have a list, a read-only record page and a create page. **Edit** switches the record
  to its form without a reload, and a failed save keeps what you typed. The record shows the Team
  and channel names, where the destination is used and its sharing. Old `?edit=` links redirect
  ([ADR 0105](docs/adr/0105-give-each-record-a-page-of-its-own.md)).
* Templates have the same list, record and create pages. The record shows the rendered template
  beside its summary, its source, and the routes, webhooks and defaults that use it; **Edit** opens
  the editor with the live preview in place. The default template per webhook stays on the list.
* Teams V2 webhooks have the same list, record and create pages. The record links the endpoint's
  destination, template and route, and carries **New token**. A failed save keeps what you typed.
  Reloading the page that shows a new webhook URL no longer creates a second endpoint.
* Notifications moved to the user menu as **My notifications**; "Permissions" is now **Channel
  scopes** and the grants page **Delivery permissions**.

### Fixed

* The heading of the destination list read "Destinations — Teamster", the browser tab's title.
* A template that routes or Teams V2 webhooks still use could be deleted, after which every
  delivery through them failed. Deleting it is now refused with the routes and webhooks that use
  it, by name where you may read them; `DELETE /api/templates/{id}` answers `409 Conflict`.
* A role limited to some Teams could read, delete or move into its own Teams a destination outside
  them by its id. `/api/destinations/{id}` now answers 404 for it, as the list already leaves it
  out, and the destination form refuses the move.
* The same held for Teams V2 webhooks: such a role could read, repoint into its own Teams, replace
  the token of or delete an endpoint posting outside them by its id, and take over that channel's
  messages. `/api/webhooks/{id}` now answers 404 for it, and the webhook form refuses the move.

## [0.20.0] — 2026-11-09

### Changed

* The routing graph orders each column so that fewer lines cross, and puts the global default and
  default routes on top, so their line to the default channel runs straight. Routes no longer
  appear in evaluation order; their priority is on the label
  ([ADR 0100](docs/adr/0100-order-the-routing-graph-to-cross-fewer-lines.md)).
* Clicking a node on the routing graph draws only what leads to it and from it, laid out afresh,
  instead of fading the rest. Click the background, press `Esc` or use **Show the whole graph** to
  go back ([ADR 0101](docs/adr/0101-a-click-draws-only-the-nodes-paths.md)).
* A line on the routing graph that skips a column runs in a row of its own there, so it no longer
  crosses the labels of that column, and a label is shortened to end before the next column's lines
  ([ADR 0102](docs/adr/0102-a-link-that-skips-columns-gets-a-lane.md)).

## [0.19.0] — 2026-11-09

### Added

* Templates can take a sender's Adaptive Card apart with `cardParts`, which returns its texts,
  facts and links as plain lists. Two new presets use it for Teams V2 cards that Teams renders
  badly: **Teams V2 webhook message as text** puts the facts in a code block, **Teams V2 webhook
  card, facts stacked** shows each fact as a heading over its value. The preview has a matching
  sample ([ADR 0099](docs/adr/0099-a-template-takes-a-card-apart.md)).

### Changed

* The routing graph fills the page and is drawn as a tangled tree: links with the same parents
  share a track, every line has the colour of the webhook its alerts come from, and an icon tells
  webhooks, routes and channels apart. Hovering explains a node or a line, clicking a node lights
  up everything connected to it and zooms there. The label probe and the legend float over the
  graph and can be moved, folded and hidden; the help sits behind an info button, and the template
  graph has its own tab. Nodes can no longer be dragged
  ([ADR 0097](docs/adr/0097-lay-out-the-routing-graph-as-a-tangled-tree.md)).

## [0.18.0] — 2026-11-06

### Added

* A route can keep its child routes from replacing it: marked **Child routes deliver as well as
  this route, never instead of it**, a greedy child below it is refused and one saved before
  delivers as well as it. Every Teams V2 webhook's route has the mark, locked, so a child route can
  no longer stop the webhook's own channel from getting its messages
  ([ADR 0096](docs/adr/0096-a-route-can-keep-its-children-from-replacing-it.md)).

### Changed

* **Breaking:** an empty label selector matches every alert. A root route without a selector, which
  never fired, now receives every alert and leaves the default route nothing to catch; startup logs
  a warning naming each such route. A child route without a selector receives everything its
  parent does and cannot be greedy
  ([ADR 0095](docs/adr/0095-an-empty-selector-matches-every-alert.md)).

## [0.17.0] — 2026-11-06

### Added

* A Teams V2 message is routed: the URL's team and channel become the labels `teamster_team` and
  `teamster_channel`, and every webhook endpoint gets a route, locked on the routes page, that
  delivers to its destination. Further routes can select the same message
  ([ADR 0094](docs/adr/0094-a-teams-v2-message-is-routed.md)).
* `server.webhook-url` sets the address the Teams V2 webhook URLs and the Alertmanager snippet in
  the admin UI start with
  ([ADR 0093](docs/adr/0093-configurable-webhook-url.md)).

### Changed

* **Breaking:** a Teams V2 message fans out to every matching root route, and one failing
  delivery answers 502, so a sender retry can duplicate deliveries that succeeded. The success body
  is the universal webhook's report instead of `{"status":"ok"}`, and the delivery metric label is
  the route label instead of `teamsv2:<team>/<channel>`. Routes selecting
  `teamster_source=teamsv2`, which never fired, now fire. Linked routes and their children are left
  out of export bundles
  ([ADR 0094](docs/adr/0094-a-teams-v2-message-is-routed.md)).

### Fixed

* A deployment that publishes the admin UI and the webhooks under different hostnames no longer
  hands out webhook URLs naming the admin UI's host, which senders cannot reach. Set
  `server.webhook-url` to the webhooks' address; left empty, the URL still uses the host the admin
  UI is read on.

## [0.16.0] — 2026-10-28

### Changed

* The delegated Teams picker fetches the admin's Entra token through Keycloak's Identity Brokering
  API V2 (Keycloak 26.6 and later) and falls back to V1, so Keycloak can switch to V2 without a
  Teamster change. V2 needs a confidential `teamster` client that may retrieve external tokens
  from the Entra link
  ([ADR 0092](docs/adr/0092-identity-brokering-api-v2-with-v1-fallback.md)).

### Fixed

* The access page heads a non-admin's grants "Grants you may change" instead of "Every grant": the
  table lists only the grants on records they may share.
* When a grant to several records in `/admin/access` is refused, the error names the record as the
  list shows it rather than by its ID ([#232](https://github.com/pflege-de-labs/teamster/issues/232)).
* Sharing warns about a provider group nobody has signed in as yet, not only about such a person,
  and a record's own sharing panel now warns like `/admin/access` does and refuses a local group
  that does not exist.

### Security

* `golang.org/x/net` 0.62.0 fixes GO-2026-6860, which Markdown rendering in templates reached
  through `html.ParseFragment`.

## [0.15.0] — 2026-10-22

### Added

* Templates can call [sprig](https://masterminds.github.io/sprig/)'s functions for strings,
  regular expressions, lists and more. `env`, `expandenv`, `getHostByName`, the functions that
  read the clock or randomness and the crypto functions are left out, and teamster's `default`
  keeps its `(value, fallback)` order ([ADR 0091](docs/adr/0091-sprig-template-functions.md)).

### Security

* The image is built with Go 1.27.3, which fixes GO-2026-6809 in `crypto/x509`.

## [0.14.1] — 2026-10-09

Carries everything in 0.14.0, which was tagged but never published: its release run failed the
vulnerability check fixed here.

### Security

* `golang.org/x/net` 0.60.0 fixes GO-2026-6617, and the image is built with Go 1.27.2, which fixes
  eleven standard-library advisories in `net/http`, `crypto/tls`, `net/textproto` and
  `html/template`.

## [0.14.0] — 2026-10-09

Not published; use 0.14.1.

### Added

* `/admin/access` opens to anyone who may share a record: pick a kind of resource, tick several
  records and grant one user, group, provider group or role the same actions on all of them, saved
  all or nothing. The principal is chosen from a list, and grants are edited in place
  ([ADR 0088](docs/adr/0088-open-the-access-page-to-whoever-may-share.md)).
* `/admin/me` lists the records shared with you, with links and through whom, and what your roles
  allow on whole collections.

### Changed

* "Who can?" takes an action and a record from lists, and the grants table shows record names with
  links. The raw policy text moves behind a disclosure.
* The sharing panel's principal field is a list instead of free text; a user who has not signed in
  yet is entered in a separate field.
* Images and release binaries are signed by the shared release workflows in
  `pflege-de-labs/github-workflows`, with teamster as the calling repository. Verify them with the
  new `--certificate-identity-regexp` and `--certificate-github-workflow-repository` shown in the
  README; releases up to 0.13.0 keep the old identity. Builds of `main` are now signed too
  ([ADR 0090](docs/adr/0090-ci-and-release-use-shared-workflows.md)).

### Fixed

* The bot's `/test` command no longer fails with "Something went wrong" in a chat delivered
  through the default universal template.

## [0.13.0] — 2026-10-03

### Added

* Every Bot Connector call is paced: `bot.pacing.rate` and `.burst` per replica, and
  `.conversation-rate` and `.conversation-burst` per conversation. A call the Connector refuses with
  `429` or `503` is retried up to `bot.pacing.retries` times after its `Retry-After`, and a `429`
  holds back every other call until then. Messages and broadcasts slow down instead of failing when
  Teams throttles the bot ([ADR 0085](docs/adr/0085-pace-bot-connector-calls.md)).
* `teamster.throttled`, by `api`, counts each `429` and `503` from Graph or the Bot Connector, and
  `teamster.pacing.wait` records how long each call waited for its turn.
* `.Recipient` carries the person's Entra profile: `JobTitle`, `Department`, `CompanyName`,
  `OfficeLocation`, `EmployeeID`, `Address` (`Street`, `PostalCode`, `City`, `State`, `Country`),
  `BusinessPhones`, `MobilePhone`, `PreferredLanguage` and `UsageLocation`. A linked chat has them
  too when its person is in the directory. People already known get them at the next install run
  ([ADR 0086](docs/adr/0086-a-personal-message-names-only-its-recipient.md)).

### Changed

* Listing teams and channels and checking a team's apps in Graph retry while Graph throttles, like
  the directory calls already did.
* A message to the people it names shows each person only themselves: their address in
  `.Event.Universal.Recipients` and the `teamster_recipient` label, and of an Alertmanager group only
  the alerts that name them or nobody. A template could previously print every recipient.
* Anyone who may edit routes may create a route to **Any person named in the message**, formerly
  *People named in the message* and admins only. Whom it reaches is still bounded by the sender's
  message level ([ADR 0087](docs/adr/0087-anyone-may-route-to-the-people-a-message-names.md)).

## [0.12.0] — 2026-10-02

### Changed

* **Breaking:** a message naming people, in `recipients` or the `teamster_recipient` label, needs a
  token whose message level allows it, and is refused with `403` otherwise. `webhook.token` and
  tokens from before 0.11 cannot name people any more; mint a token with a message level for such a
  sender ([ADR 0082](docs/adr/0082-naming-people-takes-permission.md)).

### Added

* A token's message level, chosen at `/admin/tokens` or as `messages` in `POST /api/tokens`:
  **only me** names only its creator, **anyone** names anyone in the tenant. Admins grant
  **anyone** to users, groups, provider groups or roles at `/admin/access` or with
  `PUT /api/access/messages`. `/admin/me` shows whom you may message.
* `"broadcast": true` on the universal webhook sends a message to everyone the bot can reach,
  without listing them. It needs the message level **everyone**, which includes **anyone**. The
  webhook answers `202`, a background run shared across replicas delivers it, and
  `GET /webhook/broadcasts/{id}` and `/admin/broadcasts` show its progress
  ([ADR 0083](docs/adr/0083-broadcasts-run-in-the-background.md)).

### Fixed

* A mail address more than one person carries is reported as `ambiguous-address` in `undelivered`
  instead of failing the message with `502`, which made the sender retry what could never succeed.
* An Alertmanager notification is one message again, not one per alert: one card per `groupKey`,
  routed on `commonLabels`, and edited as alerts join, change and resolve. Templates find the
  alerts in `.Event.Alertmanager.Alerts`. `Annotations`, `StartsAt`, `EndsAt` and `GeneratorURL`
  are only filled for a group of one alert, and `len .Event.Alertmanager.Alerts` tells the two
  apart. The Alertmanager preset lists a group's alerts, and the palette has an **Alert list**
  snippet. Cards posted per alert by an earlier release are closed as their alerts resolve. A
  default template seeded by an earlier release does not list alerts until the preset is applied
  again ([ADR 0084](docs/adr/0084-an-alertmanager-notification-is-one-event.md)).

## [0.11.0] — 2026-10-01

### Added

* `audit.nats.backfill` publishes audit events to NATS from the database trail, so events missed
  while NATS was unreachable are sent once it is back
  ([ADR 0078](docs/adr/0078-the-trail-buffers-the-nats-export.md)).
* [Configuring Keycloak](docs/keycloak.md#as-code) sets up the delegated Teams picker's broker
  token with Terraform or Crossplane. It uses a generic OpenID Connect link to Entra, covers
  *Full Scope Allowed* off and on, and grants `read-token` through an identity provider mapper or a
  group, without changing the realm's default roles.
* The bot answers `help`, `status` and `test` in team channels where the app is installed, when
  it is mentioned. `status` lists the destinations and routes for the channel, and `test` posts a
  test alert there. Upload the app package with a higher `version` to show the channel command
  menu ([ADR 0069](docs/adr/0069-the-bot-answers-commands-in-team-channels.md)).
* An audit trail of configuration changes, off until configured (`audit.database: true` is
  enough): who changed a template, destination, route, webhook endpoint, access token, grant or
  default, when, and what the record held before and after. Admins read it at `/admin/audit` and
  `GET /api/audit`. It can also be appended to a JSON lines file (`audit.file`). The database copy
  is bounded by `audit.retention-age` (90 days) and `audit.retention-count` (100000 events)
  ([ADR 0070](docs/adr/0070-audit-configuration-changes-at-the-store.md)).
* Audit events can be published to NATS JetStream (`audit.nats.*`), one subject per resource type
  and action, deduplicated by event id
  ([ADR 0071](docs/adr/0071-publish-audit-events-to-nats-jetstream.md)).
* Users mint their own webhook tokens at `/admin/tokens`, scoped to the webhooks they may use.
  Every use checks the token's scope and its creator's current permission in Cedar, so disabling
  the creator, or taking away their group or webhook level, revokes their tokens. Tokens from
  earlier releases keep working unscoped
  ([ADR 0077](docs/adr/0077-scoped-tokens-answer-to-their-creator.md)).
* `/admin/access` gives admins an overview of every grant, the Cedar policies in force, and "Who
  can?". `/admin/me` shows each user their own access. Who may use each webhook can be set per
  user, group, provider group or role
  ([ADR 0076](docs/adr/0076-webhook-permissions-and-access-overviews.md)).
* Records have owners. Whoever creates a template, destination, route, webhook endpoint or group
  owns it, and can share `read`, `update`, `delete`, `attach` or ownership with users, groups,
  provider groups or roles. Someone with no role but a shared record sees what was shared with them
  ([ADR 0075](docs/adr/0075-own-and-share-records-through-generated-policies.md)).
* Local groups at `/admin/groups`. A group's members are users, other groups, or groups from the
  identity provider's groups claim. Membership changes are audited in their own transaction
  ([ADR 0074](docs/adr/0074-local-groups-and-provider-groups.md)).
* `/admin/users` lists everyone who has signed in. An admin can disable a user, which ends their
  sessions and refuses their next sign-in ([ADR 0072](docs/adr/0072-remember-who-signed-in.md)).

### Changed

* The bot's commands are named `help`, `status`, `test` and `unlink`, without a slash. Teams shares
  its `/` menu with every app, so `/status` collided with other apps' commands. Typing `/status`
  still works. Upload the app package with a higher `version` to update the command menu
  ([ADR 0068](docs/adr/0068-commands-are-words-addressed-to-the-bot.md)).
* `/webhook/*` answers `403` when a scoped token is used beyond its scope or its creator's
  permissions. Unscoped tokens are not affected.
* Issuing a webhook token is no longer limited to admins (see Added).
* Authorization reads a versioned policy snapshot. Who may do what is unchanged, but if the database
  cannot be read, admin and API requests are now refused with `503`
  ([ADR 0073](docs/adr/0073-authorize-from-a-versioned-policy-snapshot.md)).
* The binary in a CI image reports `git describe --tags --always` as its version, such as
  `v0.10.0-3-gabc1234`, instead of the bare commit sha. The image is still tagged with the short
  sha, and releases still report their tag.

### Fixed

* `/test` in a linked chat sends the test alert again instead of answering "Something went wrong".
  It renders with the default template for universal webhooks.

## [0.10.0] — 2026-09-30

### Added

* [Entra permissions and how to minimise them](docs/permissions.md) documents every permission
  Teamster can use, what a leaked secret exposes, and smaller permission profiles. It also records
  why the Graph and bot registrations stay separate
  ([ADR 0066](docs/adr/0066-keep-separate-graph-and-bot-registrations.md)).
* Times in the admin UI name their zone, and the user menu switches them between UTC and the
  browser's zone ([ADR 0067](docs/adr/0067-times-in-the-admin-ui-follow-a-chosen-zone.md)).

### Fixed

* A run started with **Install for all users** retries every failed and ineligible install at once
  instead of waiting out each person's backoff, so granting a permission takes effect with one run.

## [0.9.1] — 2026-09-30

### Fixed

* A global install run refused for a missing permission now names `User.Read.All` in its error,
  and the README explains why `User.ReadBasic.All` is not enough.
* An install Graph refused for a missing `TeamsAppInstallation.*ForUser*` permission stops installs
  for the run instead of marking each person `ineligible`.
* People marked `ineligible` are retried on their backoff, one hour doubling up to a week, so those
  marked by the permission bug above recover once the permission is granted.

## [0.9.0] — 2026-09-30

### Added

* `bot.global-install` installs the bot's Teams app for every enabled member of the tenant, on a
  periodic run shared across replicas
  ([ADR 0059](docs/adr/0059-install-the-teams-app-for-every-member.md)). Four metrics follow it:
  `teamster.app.installs`, `teamster.directory.lookups`, `teamster.directory.runs` and
  `teamster.directory.users`.
* With `bot.global-install` on, nobody can opt out: `/unlink` and the Notifications page's Unlink
  are refused, and removing the app no longer retires the link
  ([ADR 0061](docs/adr/0061-no-opt-out-when-installed-for-everyone.md)). The bot records personal
  installs and removals, and greets a new install with `bot.welcome-message`.
* A route may deliver to the people a message names, picked as **People named in the message** in
  **Delivers to**. Only admins may create one
  ([ADR 0062](docs/adr/0062-a-route-may-deliver-to-the-people-a-message-names.md)).
* A universal message names its people in `recipients`, and any message in the
  `teamster_recipient` label. Each person gets their own message, rendered with `.Recipient`, and
  the answer lists who was not reached: `200 partial`, or `422` when nobody was
  ([ADR 0063](docs/adr/0063-a-message-names-its-recipients.md),
  [ADR 0064](docs/adr/0064-chat-claims-for-people-share-the-recipient-table.md)).
* With `bot.global-install` on, a signed-in user's own Teams chat is found from their Entra object id
  (`auth.object-id-claim`), their UPN or a verified email, instead of a link code; Notifications
  offers **Set up my chat now** when there is no chat yet
  ([ADR 0065](docs/adr/0065-your-own-chat-is-found-from-your-sign-in.md)).
* **People** (`/admin/people`, admins only) shows install progress for the whole tenant and starts
  a run on demand; `GET /api/people/runs/latest` and `POST /api/people/install` are the same over
  the API.
* Each webhook has a default template, used before the built-in message. A new installation is
  seeded with a preset per webhook, and the template editor offers the same presets as starting
  points ([ADR 0055](docs/adr/0055-each-webhook-has-a-default-template.md)).
* The routing graph draws one origin per webhook, feeding the root routes its `teamster_source`
  pin allows, and draws each Teams V2 endpoint straight to its channel. The template graph shows
  each webhook's default template.
* The sidebar footer shows the build version.
* `/admin` shows templates, destinations, webhooks, routes and grants as tabs rather than one long
  page. `?tab=` opens one, and a save lands back on the tab it came from.
* The template preview can show the JSON the bot would send to the Bot Connector, for a channel
  post and for a chat, besides the rendered message
  ([ADR 0058](docs/adr/0058-preview-shows-the-wire-payload.md)).

### Changed

* **Breaking:** what arrives is an event, not an alert
  ([ADR 0056](docs/adr/0056-events-not-alerts.md)). Templates read `.Event` instead of `.Alert`,
  with `State` (`open`/`closed`) and `Key` in place of `Status` and `Fingerprint`. What only one
  webhook knows is under `.Event.Alertmanager` or `.Event.Universal`, and Alertmanager's group
  fields are now available there. Stored templates are rewritten by the migration.
* **Breaking:** `/webhook/universal` takes `key`, `state`, `attributes`, `time` and `url` instead
  of `fingerprint`, `status`, `annotations`, `starts_at` and `generator`; `ends_at` is gone. An
  unknown `state` is refused with 400.
* **Breaking:** the metric `teamster.active_alerts` is now `teamster.active_events`, and the
  `status` attribute of `teamster.webhook.receipts` is now `state`.
* **Breaking:** the schema migration renames the alert tables and cannot be run by the previous
  release.

### Fixed

* The routing picture no longer draws a child that names a person or a channel as delivering to its
  parent's target too; it follows the same rule as routing (ADR 0047).
* The header no longer shifts after the page loads; the sidebar state is applied before first
  paint ([ADR 0054](docs/adr/0054-apply-sidebar-state-before-first-paint.md)).
* A channel post with a card shows its title in the Teams activity feed again, instead of `Card`.
  Every bot message now sends the title, or the first line of its text, as the activity `summary`
  ([ADR 0057](docs/adr/0057-channel-posts-carry-a-feed-summary.md)).

## [0.8.0] — 2026-09-29

### Added

* The bot answers `/help`, `/status`, `/test` and `/unlink` in the personal chat
  ([ADR 0048](docs/adr/0048-bot-answers-commands-in-the-personal-chat.md)).
* Every alert carries a `teamster_source` label (`alertmanager`, `universal` or `teamsv2`), so
  routes can tell the webhooks apart ([ADR 0052](docs/adr/0052-the-receiving-webhook-is-a-label.md)).
* A template lists the webhooks it handles; pickers offer only matching templates, and a
  mismatch at delivery sends the built-in message
  ([ADR 0053](docs/adr/0053-templates-name-the-webhooks-they-handle.md)).
* The global default route can render with a chosen template, set on its row or through
  `GET`/`PUT /api/routes/global-default`, and carried in the export bundle
  ([ADR 0050](docs/adr/0050-catch-all-template-is-a-setting.md)).
* The template preview sits beside the editor.
* `make manifest` builds the Teams app zip, named by version.
* `log.level` and `log.format` (`text` or `json`); every request carries an `X-Request-ID`
  that its log lines repeat.

### Changed

* **Breaking:** a route delivers to a channel *or* a person, chosen in one "Delivers to" field.
  Editors may route only to their own chat; admins to anyone's. A child naming a person no longer
  also posts to its parent's channel. Routes saved with both targets keep delivering to both and
  are badged ([ADR 0047](docs/adr/0047-a-route-targets-a-channel-or-yourself.md)).
* **Breaking:** logging moved to structured `log/slog`. A 5xx answers with the status and request
  id only, no longer the store's or Graph's error text; an import that fails in the store is now
  a 500 rather than a 400
  ([ADR 0046](docs/adr/0046-structured-logging-and-error-boundary.md)).
* A root route needs a target, and a child route that only refines needs a template of its own
  ([ADR 0051](docs/adr/0051-root-routes-need-a-target-refinements-a-template.md)).

### Fixed

* A channel post is one Teams message rather than several
  ([ADR 0049](docs/adr/0049-a-channel-post-is-one-teams-message.md)).
* The request log no longer records the Teams V2 token from the path.
* The app manifest declares `supportsChannelFeatures` for the team scope and refuses a package
  version starting with 0.

## [0.7.0] — 2026-09-28

### Added

* Webhooks accept `Authorization: Bearer`. Admins issue and revoke named tokens at
  `/admin/tokens` or `/api/tokens`; `webhook.token` is optional
  ([ADR 0044](docs/adr/0044-webhook-access-tokens.md)).
* `/admin/teams` shows where the bot's Teams app is installed and what depends on each team. The
  Team picker groups installed and not-installed Teams, and missing installs are marked on
  destinations and counted in metrics.
* Navigation moved to a sidebar, account controls and the language flag to a user menu
  ([ADR 0042](docs/adr/0042-sidebar-navigation-and-user-menu.md)).

### Changed

* **Breaking:** channel cards are posted and edited through the Teams bot, because Microsoft
  Graph refuses app-only channel posts. The bot must be configured and its app installed in each
  team it posts to; Graph is used only to read Teams and channels. The Teams V2 endpoints post
  through the bot too. A card posted by an earlier release is replaced on re-fire
  ([ADR 0045](docs/adr/0045-channel-delivery-through-the-bot.md)).
* `X-Teamster-Token` is deprecated in favour of `Authorization: Bearer`.

## [0.6.0] — 2026-09-23

### Added

* A global default destination catches every message no route claims
  ([ADR 0038](docs/adr/0038-global-default-destination.md)).
* A route with no template sends a built-in message: title and text, the rest of the payload as
  JSON, and a hint card linking to `server.external-url`
  ([ADR 0039](docs/adr/0039-built-in-default-message.md)).
* A Teams V2 endpoint may render through a template
  ([ADR 0040](docs/adr/0040-teams-v2-endpoint-templates.md)).
* "My Teams" in the Destinations picker lists the signed-in admin's own Teams when Keycloak
  brokers the login against Entra (`auth.broker`)
  ([ADR 0037](docs/adr/0037-delegated-teams-via-keycloak-broker-token.md)).
* The template and route editors complete template fields, card properties and the label keys
  and values seen in incoming alerts (`samples.*`)
  ([ADR 0041](docs/adr/0041-editor-completion-from-sampled-labels.md)).

## [0.5.0] — 2026-09-23

### Added

* Alerts in a person's chat: a Teams bot, a linking flow that lets a person opt their own chat in
  and out, routes that deliver to a person, and `/admin/recipients`
  ([ADR 0026](docs/adr/0026-alerts-in-a-persons-chat.md)).
* Uninstalling the bot or sending `unlink`, `stop` or `unsubscribe` retires the link
  ([ADR 0032](docs/adr/0032-retiring-a-link-from-the-chat.md)).
* `POST /teamsv2/{team}/{channel}/{token}` accepts Teams V2 (Power Automate) payloads and posts
  them straight to a channel ([ADR 0030](docs/adr/0030-teams-v2-compatible-webhooks.md)).
* `/webhook/universal` accepts messages without an Alertmanager status; they are delivered once
  and not tracked ([ADR 0035](docs/adr/0035-a-message-without-a-status-is-delivered-once.md)).
* A route without a template sends the payload's own title, text or card
  ([ADR 0036](docs/adr/0036-direct-content-when-a-route-has-no-template.md)).
* `teamster completion` for bash, zsh and fish
  ([ADR 0025](docs/adr/0025-shell-completion.md)).

### Changed

* Every matching root route delivers, not only the highest-priority one; the default route still
  catches only what nothing else matched
  ([ADR 0034](docs/adr/0034-fan-out-across-independent-routes.md)).
* Message text is Markdown ([ADR 0029](docs/adr/0029-templates-are-markdown.md)).

### Fixed

* `teamster migrate` sets `busy_timeout` on SQLite.
* Vendored browser libraries are pinned by version and checksum in `manifest.json`
  ([ADR 0031](docs/adr/0031-vendored-browser-libraries-pinned-and-verified.md)).
* Dependencies updated past GO-2026-5208.

## [0.4.0] — 2026-09-14

### Added

* Postgres as a second store, chosen by `database.driver`, so several instances can share one
  database ([ADR 0022](docs/adr/0022-postgres-second-backend.md)).
* `teamster migrate up|down|status`, and `database.migrate` to verify the schema instead of
  applying it on start ([ADR 0019](docs/adr/0019-goose-migrations.md)).
* The Graph token endpoint and scope are configurable, for clouds other than the public one.

### Fixed

* Two concurrent requests for one alert no longer post two cards
  ([ADR 0021](docs/adr/0021-claim-a-card-before-posting.md)).
* Admin writes that two admins could race are guarded by the database.

## [0.3.0] — 2026-09-14

### Added

* Metrics through OpenTelemetry: a Prometheus `/metrics` listener with native histograms, and
  OTLP export ([ADR 0017](docs/adr/0017-metrics-through-opentelemetry.md)).

## [0.2.0] — 2026-09-11

### Added

* Server-rendered admin UI ([ADR 0008](docs/adr/0008-templ-tailwind-admin-ui.md)) with select
  lists, fuller record lists, and Team and channel pickers by name.
* Template preview against a sample alert, and a card editor with a palette, a starter card and
  live preview ([ADR 0014](docs/adr/0014-card-editor.md)).
* Templates with a title, text and an optional card, so the Teams activity feed shows a readable
  line ([ADR 0010](docs/adr/0010-message-shape.md)).
* Nested routes with inheritance and fan-out
  ([ADR 0011](docs/adr/0011-nested-routes.md)).
* Routing visualization at `/admin/routing`, with a check that explains which route an alert
  takes and highlights its path.
* OIDC login for the admin UI, with basic auth kept as the bootstrap path
  ([ADR 0009](docs/adr/0009-admin-authentication.md)).
* Roles `admin`, `editor` and `viewer`, enforced with Cedar, and grants that limit a role to
  Teams and channels ([ADR 0012](docs/adr/0012-role-based-authorization.md)).
* Configuration export and import as a versioned bundle, over the API and as `teamster export`
  and `teamster import` ([ADR 0013](docs/adr/0013-configuration-transfer.md)).
* A localizable UI, in English and German, chosen by `Accept-Language` or the user, with
  `ui.locale-dir` for overrides ([ADR 0015](docs/adr/0015-localizable-ui.md)).
* Liveness and readiness probes.

### Fixed

* Server connections have bounded lifetimes.
* Teams and channels sort by name with collation.

## [0.1.0] — 2026-09-09

First release: Alertmanager and universal webhooks, label-selector routing with a default route,
Adaptive Cards posted to Teams channels, alert state in SQLite so a resolve updates its card, and
an admin UI for templates, destinations and routes. Released as a signed container image and
binaries with SBOMs ([ADR 0006](docs/adr/0006-release-rebuild-sbom-signing.md)).

[Unreleased]: https://github.com/pflege-de-labs/teamster/compare/v0.23.2...HEAD
[0.23.2]: https://github.com/pflege-de-labs/teamster/compare/v0.23.1...v0.23.2
[0.23.1]: https://github.com/pflege-de-labs/teamster/compare/v0.23.0...v0.23.1
[0.23.0]: https://github.com/pflege-de-labs/teamster/compare/v0.22.0...v0.23.0
[0.22.0]: https://github.com/pflege-de-labs/teamster/compare/v0.21.1...v0.22.0
[0.21.1]: https://github.com/pflege-de-labs/teamster/compare/v0.21.0...v0.21.1
[0.21.0]: https://github.com/pflege-de-labs/teamster/compare/v0.20.0...v0.21.0
[0.20.0]: https://github.com/pflege-de-labs/teamster/compare/v0.19.0...v0.20.0
[0.19.0]: https://github.com/pflege-de-labs/teamster/compare/v0.18.0...v0.19.0
[0.18.0]: https://github.com/pflege-de-labs/teamster/compare/v0.17.0...v0.18.0
[0.17.0]: https://github.com/pflege-de-labs/teamster/compare/v0.16.0...v0.17.0
[0.16.0]: https://github.com/pflege-de-labs/teamster/compare/v0.15.0...v0.16.0
[0.15.0]: https://github.com/pflege-de-labs/teamster/compare/v0.14.1...v0.15.0
[0.14.1]: https://github.com/pflege-de-labs/teamster/compare/v0.14.0...v0.14.1
[0.14.0]: https://github.com/pflege-de-labs/teamster/compare/v0.13.0...v0.14.0
[0.13.0]: https://github.com/pflege-de-labs/teamster/compare/v0.12.0...v0.13.0
[0.12.0]: https://github.com/pflege-de-labs/teamster/compare/v0.11.0...v0.12.0
[0.11.0]: https://github.com/pflege-de-labs/teamster/compare/v0.10.0...v0.11.0
[0.10.0]: https://github.com/pflege-de-labs/teamster/compare/v0.9.1...v0.10.0
[0.9.1]: https://github.com/pflege-de-labs/teamster/compare/v0.9.0...v0.9.1
[0.9.0]: https://github.com/pflege-de-labs/teamster/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/pflege-de-labs/teamster/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/pflege-de-labs/teamster/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/pflege-de-labs/teamster/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/pflege-de-labs/teamster/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/pflege-de-labs/teamster/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/pflege-de-labs/teamster/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/pflege-de-labs/teamster/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/pflege-de-labs/teamster/releases/tag/v0.1.0

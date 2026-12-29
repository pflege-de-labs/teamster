# Chart changelog

Notable changes to the teamster Helm chart, one entry per release tag `teamster-X.Y.Z`. Changes
to the application itself are in the [service changelog](../../CHANGELOG.md).

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.22.2] — 2026-12-29

App version 0.23.2: closing an event no longer fails with `502` when its routes stopped delivering to
a chat or a channel while the event was open. See the [service changelog](../../CHANGELOG.md).

### Fixed

* `httpRoute.external` matches `/webhook/universal` as a prefix, so universal endpoints at
  `/webhook/universal/{endpoint}` are reachable. The exact match made the gateway answer 404. If
  you set `httpRoute.external.matches` yourself, change the match there too.

## [0.22.1] — 2026-12-15

App version 0.23.1: signing in returns to the admin page that asked for it. See the [service
changelog](../../CHANGELOG.md).

## [0.22.0] — 2026-12-15

App version 0.23.0: universal endpoints at `/webhook/universal/{endpoint}` with sender verifiers,
jq transforms and de-duplication, and an image built with Go 1.27.5. The credentials secret takes
the optional key `TEAMSTER_WEBHOOK_SECRET_KEY`, which seals endpoint secrets. See the [service
changelog](../../CHANGELOG.md).

## [0.21.0] — 2026-11-25

App version 0.22.0: the principal pickers on `/admin/access` and a group's page, a group page split
into members, rights and managers, the access check in two tabs, and template preview samples
per webhook; see the [service changelog](../../CHANGELOG.md).

## [0.20.1] — 2026-11-11

App version 0.21.1: the MCP snippet on `/admin/tokens` points at the admin UI's host instead of the
webhook host, and `/.well-known/` answers 404 instead of redirecting to the login page; see the
[service changelog](../../CHANGELOG.md).

## [0.20.0] — 2026-11-11

App version 0.21.0: an opt-in MCP endpoint (`mcp.enabled`) with MCP tokens and a Claude Code
plugin, Alertmanager's receiver as the label `teamster_receiver`, and a page of its own for each
admin resource; see the [service changelog](../../CHANGELOG.md).

## [0.19.0] — 2026-11-09

App version 0.20.0: the routing graph orders its columns to cross fewer lines, draws only a clicked
node's paths, and gives a line that skips a column a row of its own; see the
[service changelog](../../CHANGELOG.md).

## [0.18.0] — 2026-11-09

App version 0.19.0: templates can take a sender's Adaptive Card apart with `cardParts`, and the
routing graph fills the page as a tangled tree; see the [service changelog](../../CHANGELOG.md).

## [0.17.0] — 2026-11-06

App version 0.18.0: an empty label selector matches every alert, which is **breaking** for a root
route left without a selector, and a route can keep its child routes from replacing it, which every
Teams V2 webhook's route does; see the [service changelog](../../CHANGELOG.md).

## [0.16.0] — 2026-11-06

App version 0.17.0: Teams V2 messages are routed by label, which is **breaking** for senders and
dashboards, and `server.webhook-url` sets the address webhook URLs start with; see the
[service changelog](../../CHANGELOG.md).

### Added

* `config.settings.server.webhook-url`, for a deployment whose `httpRoute.internal` puts the admin
  UI on a hostname senders cannot reach; see the [service changelog](../../CHANGELOG.md).

## [0.15.0] — 2026-10-28

App version 0.16.0: the delegated Teams picker uses Keycloak's Identity Brokering API V2 and falls
back to V1, and `golang.org/x/net` 0.62.0 fixes GO-2026-6860; see the
[service changelog](../../CHANGELOG.md).

## [0.14.0] — 2026-10-22

App version 0.15.0: templates can call sprig's functions, and the image is built with Go 1.27.3,
which fixes GO-2026-6809; see the [service changelog](../../CHANGELOG.md).

## [0.13.1] — 2026-10-09

App version 0.14.1: the 0.14.0 release was never published, and 0.14.1 also fixes GO-2026-6617
and the Go 1.27.2 standard-library advisories; see the [service changelog](../../CHANGELOG.md).

### Fixed

* `appVersion` points at an image that exists. Chart 0.13.0 defaults to the 0.14.0 image, which
  was never published; install 0.13.1 instead, or set `image.tag`.

## [0.13.0] — 2026-10-09

App version 0.14.0: `/admin/access` opens to anyone who may share a record and grants on several
records at once, `/admin/me` lists what is shared with you, and the bot's `/test` works in a
personal chat again; see the [service changelog](../../CHANGELOG.md).

### Changed

* `pdb.enabled` creates a PodDisruptionBudget only when `replicaCount` is above 1, whatever the
  database driver; with a single replica `helm install` prints a note that none was created.

## [0.12.0] — 2026-10-03

App version 0.13.0: Bot Connector calls are paced and throttled ones retried, personal messages
carry the recipient's Entra profile and name only them, and anyone who may edit routes may route
to any person a message names; see the [service changelog](../../CHANGELOG.md).

### Added

* `values.yaml` lists `config.settings.bot.pacing` commented out with its defaults, and says to
  divide the tenant's budget by `replicaCount`.

### Changed

* The chart README names the route target by its new label, **Any person named in the message**.

## [0.11.0] — 2026-10-02

App version 0.12.0: naming people in a message takes permission (**breaking** for senders whose
token has no message level), broadcasts to everyone the bot can reach, and an Alertmanager
notification is one card per alert group again; see the [service changelog](../../CHANGELOG.md).

### Added

* `values.yaml` lists the remaining settings commented out with their defaults:
  `config.settings.database.migrate` and `.connect-timeout`, the sovereign-cloud endpoints
  `graph.token-url` and `.scope` and `bot.token-url`, `.scope` and `.metadata-url`, and
  `ui.locale-dir`.

### Changed

* The comment on `config.settings.auth.object-id-claim` says it also identifies the creator of a
  token that may message only them.

## [0.10.0] — 2026-10-01

App version 0.11.0: an audit trail with NATS export, local groups, record ownership and sharing,
webhook permissions and self-service scoped tokens; see the [service changelog](../../CHANGELOG.md).

### Changed

* The comment on `config.settings.auth.groups-claim` says what the claim is now used for: local
  groups can name its values.

### Added

* `config.settings.audit` documents the audit trail's settings. `file: "-"` sends the JSON lines to
  the pod's stdout, for the cluster's log pipeline. `audit.nats` publishes to NATS JetStream. A URL
  with credentials goes in `credentials.extra.TEAMSTER_AUDIT_NATS_URL`. `audit.nats.backfill`
  catches up from the database after NATS was unreachable.
* `nack` declares the audit stream, durable consumers and an `Account` as
  [NACK](https://github.com/nats-io/nack) resources. The stream's name and subjects follow
  `audit.nats`, and it keeps its history on uninstall. NACK's CRDs and controller have to be
  installed and configured separately. The chart refuses `nack.stream.enabled` with
  `audit.nats.create-stream` ([ADR 0079](../../docs/adr/0079-the-chart-declares-the-audit-stream-through-nack.md)).
* `values.yaml` lists every audit setting commented out, with its default, and shows how to mount
  a NATS creds file.

## [0.9.0] — 2026-09-30

App version 0.10.0: the admin UI names the zone of every time and can show them in the browser's
zone, and a manual run retries failed installs at once; see the
[service changelog](../../CHANGELOG.md).

## [0.8.1] — 2026-09-30

App version 0.9.1, which fixes global install when a Graph permission is missing; see the
[service changelog](../../CHANGELOG.md).

## [0.8.0] — 2026-09-30

App version 0.9.0, which is a breaking release: the universal webhook's fields, the template data
and the schema changed; see the [service changelog](../../CHANGELOG.md).

### Added

* The global-install keys under `config.settings.bot`, `config.settings.webhook`, and
  `config.settings.auth.object-id-claim` are documented in `values.yaml`.

### Changed

* The README's install example configures the bot and no longer asks for a webhook token, and new
  sections cover the bot and messages to individual people.

## [0.7.1] — 2026-09-29

App version 0.8.0.

### Fixed

* The headless Service is rendered when the StatefulSet shape is derived from
  `database.driver` rather than set by hand.

## [0.7.0] — 2026-09-29

App version 0.8.0.

### Added

* `commonLabels`, and `labels` on each component, for every resource the chart renders; see
  [Labels](README.md#labels).
* `config.settings.log` documented in `values.yaml`.

## [0.6.0] — 2026-09-28

App version 0.7.0.

### Changed

* The bot configuration is required for any delivery: channel cards are posted through the bot
  from app 0.7.0 on. `config.settings.bot.service-url` is documented.
* `credentials.webhookToken` is optional; tokens issued at `/admin/tokens` work without it.

## [0.5.0] — 2026-09-23

App version 0.6.0.

### Added

* `config.settings.auth.broker` and `credentials.brokerTokenEncryptionKey` for the delegated
  Teams/Channels picker.
* `config.settings.samples` for editor completion.
* `config.settings.server.external-url` for the link in the built-in message.

## [0.4.0] — 2026-09-23

App version 0.5.0.

## [0.3.0] — 2026-09-21

App version 0.3.0. Postgres needs app 0.4.0 and the bot app 0.5.0; the chart shipped ahead.

### Added

* `config.settings.bot` and `credentials.botClientSecret` for the Teams bot.
* `httpRoute.external` and `httpRoute.internal`, so the webhooks and the admin UI can sit on
  different Gateway listeners ([ADR 0033](../../docs/adr/0033-split-httproute-external-and-internal.md)).
* Postgres: a Deployment with any replica count and a disruption budget for `postgres`, a
  StatefulSet for `sqlite`; see [Choosing a backend](README.md#choosing-a-backend)
  ([ADR 0023](../../docs/adr/0023-chart-deploys-either-shape.md)).

### Changed

* Updated the busybox image.

## [0.2.0] — 2026-09-14

App version 0.3.0.

### Added

* Metrics: `config.settings.metrics.enabled` publishes the metrics port and can render a
  ServiceMonitor, or pushes over OTLP; see [Metrics](README.md#metrics).

## [0.1.0] — 2026-09-11

App version 0.2.0. First release: teamster with SQLite as a StatefulSet or Deployment, a Service,
an Ingress or HTTPRoute, configuration and credentials from values, `extraObjects`, probes with
an optional startupProbe, and `helm test`
([ADR 0016](../../docs/adr/0016-helm-chart.md)).

[Unreleased]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.22.2...HEAD
[0.22.2]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.22.1...teamster-0.22.2
[0.22.1]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.22.0...teamster-0.22.1
[0.22.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.21.0...teamster-0.22.0
[0.21.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.20.1...teamster-0.21.0
[0.20.1]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.20.0...teamster-0.20.1
[0.20.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.19.0...teamster-0.20.0
[0.19.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.18.0...teamster-0.19.0
[0.18.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.17.0...teamster-0.18.0
[0.17.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.16.0...teamster-0.17.0
[0.16.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.15.0...teamster-0.16.0
[0.15.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.14.0...teamster-0.15.0
[0.14.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.13.1...teamster-0.14.0
[0.13.1]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.13.0...teamster-0.13.1
[0.13.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.12.0...teamster-0.13.0
[0.12.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.11.0...teamster-0.12.0
[0.11.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.10.0...teamster-0.11.0
[0.10.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.9.0...teamster-0.10.0
[0.9.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.8.1...teamster-0.9.0
[0.8.1]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.8.0...teamster-0.8.1
[0.8.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.7.1...teamster-0.8.0
[0.7.1]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.7.0...teamster-0.7.1
[0.7.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.6.0...teamster-0.7.0
[0.6.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.5.0...teamster-0.6.0
[0.5.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.4.0...teamster-0.5.0
[0.4.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.3.0...teamster-0.4.0
[0.3.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.2.0...teamster-0.3.0
[0.2.0]: https://github.com/pflege-de-labs/teamster/compare/teamster-0.1.0...teamster-0.2.0
[0.1.0]: https://github.com/pflege-de-labs/teamster/releases/tag/teamster-0.1.0

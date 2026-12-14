<p align="center">
  <img src="images/teamster-header.png" alt="" width="500" />
</p>

# Teamster

Go service that accepts Alertmanager or universal webhooks, routes alerts to Teams channels, and
posts Adaptive Cards through Microsoft Graph.

## Quick start

1. Copy config example:

```bash
cp config.example.yaml config.yaml
```

2. Start the server:

```bash
make run                                     # picks up ./config.yaml
go run ./cmd/teamster serve                    # same thing, command named
go run ./cmd/teamster -c /etc/teamster.yaml    # or point at any file
```

`serve` is the default command, so it runs when no command is given. `teamster --help` lists the
others.

The server stops on SIGINT or SIGTERM: it stops accepting connections and drains in-flight
requests for up to `server.shutdown-timeout` (default 15s) before closing the database. A second
signal kills it immediately.

3. Open the admin UI at `http://localhost:8080/admin` (basic auth from config) and configure:

- Templates (Adaptive Card JSON with Go templating)
- Destinations (Team ID, Channel ID)
- Routes (label selector -> destination + template)
- Access tokens for the senders (see [Authenticating a sender](#authenticating-a-sender))
- MCP tokens for AI assistants (see [MCP tokens](#mcp-tokens))

The admin sidebar groups the pages (Configuration, Delivery, Access, Administration). Routes,
templates, destinations and webhooks each have a page, such as `/admin/routes` ([ADR
0103](docs/adr/0103-group-the-admin-sidebar-and-give-each-resource-a-page.md)). Destinations,
templates and webhooks are a list such as `/admin/destinations`, a record page per record and a
create page. **Edit** on a record switches it to its form in place. A failed save keeps what you
typed ([ADR 0105](docs/adr/0105-give-each-record-a-page-of-its-own.md)).

## Configuration

Configuration comes from YAML files, environment variables and flags. `teamster --help` lists
every setting.

Config files are searched in this order, following the XDG Base Directory Specification:

1. `$XDG_CONFIG_DIRS/teamster/config.yaml` (default `/etc/xdg/teamster/config.yaml`)
2. `$XDG_CONFIG_HOME/teamster/config.yaml` (default `~/.config/teamster/config.yaml`)
3. `./config.yaml`

Later files override earlier ones. `--config FILE` (`-c`, `$TEAMSTER_CONFIG`) overrides the whole
search, and command line flags override everything. Environment variables named after the flags
apply only when no config file sets the value. Examples are `TEAMSTER_SERVER_ADDR` and
`TEAMSTER_GRAPH_CLIENT_SECRET`.

YAML keys match the flag names, so nested keys are hyphenated:

```yaml
graph:
  tenant-id: "your-tenant-id"
  client-secret: "your-client-secret"
```

Teamster ignores unknown keys silently, so a misspelled key shows up as a startup failure in
validation. See [config.example.yaml](config.example.yaml) for the full set.

### Talking to something other than the public Graph

`graph.base-url`, `graph.token-url` and `graph.scope` are the three settings that decide which Graph
Teamster talks to. If you leave `token-url` empty, Teamster derives
`https://login.microsoftonline.com/<tenant-id>/oauth2/v2.0/token`. A normal deployment wants this
value.

Change all three together for a sovereign cloud. You can also point them at a server you control, to
test delivery without a Microsoft tenant:

```yaml
graph:
  base-url: "http://127.0.0.1:18500"
  token-url: "http://127.0.0.1:18500/token"
  scope: "http://127.0.0.1:18500/.default"
```

### Microsoft Graph permissions

The `graph` registration signs in as the application itself (client credentials), so it needs
**application** permissions with tenant admin consent:

| Permission | Used for |
| --- | --- |
| `Team.ReadBasic.All` | the Team picker, and naming Teams in the routing graph, export and import |
| `Channel.ReadBasic.All` | the channel picker, and naming channels in the same places |
| `TeamsAppInstallation.ReadForTeam.All` (optional) | whether the bot's Teams app is installed in a team that has not told the bot itself |
| `User.Read.All` (with `bot.global-install`) | listing the tenant's members, and finding a person by UPN or mail |
| `TeamsAppInstallation.ReadWriteForUser.All` (with `bot.global-install`, optional) | installing the bot's Teams app for each member; without it, only people who already have the app are found |
| `AppCatalog.Read.All` (with `bot.global-install`, unless `bot.catalog-app-id` is set) | finding the app in the organization catalog |

`User.ReadBasic.All` is not enough for `bot.global-install`. It cannot read or filter
`accountEnabled` and `userType`, and Graph answers the member listing with
`403 Authorization_RequestDenied`. From the install permissions that Graph lists in a refusal, grant
`TeamsAppInstallation.ReadWriteForUser.All`. The `Self` variants cover only a Teams app tied to the
`graph` registration, and Teamster's app belongs to the bot registration. The access token contains
the roles. After you grant consent, restart Teamster. If you do not, it keeps the old token for up
to an hour.

[Entra permissions and how to minimise them](docs/permissions.md) covers three topics. They are what
each permission reaches beyond Teamster's use, what a leaked secret exposes, and how to run with
fewer permissions.

**Graph does not post anything.** Microsoft Graph does not let an application post or edit
channel messages:

- Posting as an application is limited to `Teamwork.Migrate.All`, which is for importing message
  history. Do not grant it for this.
- Editing as an application is limited to `ChannelMessage.UpdatePolicyViolation.All`, which can
  change only a message's `policyViolation` field.

So the bot below posts and edits channel cards instead
([ADR 0045](docs/adr/0045-channel-delivery-through-the-bot.md)).

### The Teams bot

`bot.tenant-id`, `bot.client-id` and `bot.client-secret` configure a second, separate Entra
registration for a Teams bot. The bot posts and edits every channel card. It can also send an alert
directly to a person ([ADR 0045](docs/adr/0045-channel-delivery-through-the-bot.md), [ADR
0026](docs/adr/0026-alerts-in-a-persons-chat.md)). This is unrelated to the `graph` credential
above. Revoking or rotating one never touches the other. The registration must also be a Bot
Framework bot with the Microsoft Teams channel enabled. See [Registering the
bot](manifest/README.md#registering-the-bot).

**Without the bot nothing reaches a channel.** Startup logs that, and each channel delivery fails
with `502` saying so. Set all three together. Teamster rejects a single one at startup.

**Every team a route posts to needs the Teams app installed** — see
[`manifest/README.md`](manifest/README.md). When someone adds the app to a team, the bot records
that team's regional Bot Connector endpoint. Teamster reaches a team that installed the app before
this release through `bot.service-url` (default `https://smba.trafficmanager.net/teams/`). It does
so until the team sends the bot any activity. A post to a team without the app fails with a message
asking whether it is installed.

**`/admin/teams` shows where the app is installed**, and what depends on each team: its destinations
and the routes that use them. Teams that destinations use but that lack the app come first, with the
steps to install it. The Team picker groups Teams the same way. It warns when the chosen one lacks
the app. The destinations list and the routing graph mark a destination whose team lacks the app. A
team is:

- **installed** once the bot has heard from it, or once Graph confirms the app is there;
- **missing** when Graph says the app is not there;
- **unknown** when neither can tell. Without `TeamsAppInstallation.ReadForTeam.All`, that is every
  team that installed the app before Teamster was listening.

Graph finds the app by its bot, so the id it matches is `bot.client-id`: the manifest's own `id`
does not matter.

Teamster asks Graph about at most eight teams at a time, for at most five seconds per page. It keeps
each answer for five minutes.

Teamster cannot install the app into a team itself. A team owner or a Teams admin does that in
Teams. Three things are not yet confirmed against a real tenant:

- Posting to private and shared channels.
- Editing a card through its stored conversation id.
- Whether an app upgrade re-sends install events.

`bot.tenant-type` is `single` (the default) or `multi`. `single` is a registration that only ever
signs in this tenant's users. `multi` is a registration that accepts any tenant's users. It
authenticates through a shared Microsoft endpoint, not this tenant's own. `bot.metadata-url`
defaults to Microsoft's public endpoint and must stay `https`. It is the trust anchor that Teamster
checks every inbound activity against. If you turn the feature on with it cleared or pointed at
plain `http`, Teamster rejects the configuration at startup. Otherwise it would register a route
that never validates anything.

Turning the feature on also registers `POST /bot/messages`, the endpoint the bot receives Teams
activities on. It also registers `/admin/notifications` and its actions, described below, and the
**My notifications** user menu entry. If you leave the feature off, Teamster registers none of that.
An unconfigured deployment then exposes nothing new. It also offers nobody a page that tells them to
talk to a bot that does not exist.

Once a chat is linked, point a route at that person and alerts arrive there. See the routing notes
for how a route addresses a channel or a person.

#### Linking your chat

With [`bot.global-install`](#installing-the-bot-for-everyone) on, there is nothing to link: signing
in finds your Teams chat from your Entra account, and **Notifications** says whether it did. If the
bot has no chat with you yet, **Set up my chat now** installs it. Link codes are not used then
([ADR 0065](docs/adr/0065-your-own-chat-is-found-from-your-sign-in.md)). With Keycloak in front of
Entra, see [Finding each user's own Teams chat](docs/keycloak.md#finding-each-users-own-teams-chat).

Otherwise:

1. Any signed-in person (`viewer` and up) opens **My notifications** (`/admin/notifications`, in the
   user menu) in the admin UI and asks for a code. A script can do the same with
   `POST /api/recipients/link`, which returns the code as JSON:

   ```json
   { "code": "AB3D-EFGH-J2MN", "expires_at": "2026-09-16T10:30:00Z" }
   ```

      Both the API endpoint and the page's own controls refuse basic auth, although it works
      everywhere else in the admin API. Basic auth authenticates every script as the same configured
      admin username. A code must bind the person who is actually asking, not whoever holds that
      shared password.
2. That person opens a 1:1 chat with the bot in Teams and sends the code. If they have not added the
   bot yet, they add it first. They can send the code with the mention markup included. Pasting it
   after `@`-mentioning the bot works.
3. The bot confirms in the same chat. The code is single-use and expires after ten minutes. If the
   code is expired or already used, the bot replies without saying which.
4. A route picks that chat in **Delivers to**. An editor can pick only their own chat. An admin can
   pick anyone's. A route delivers to one channel or one person, never both.

If you redeem a code for a subject that is already linked, the alert stream moves to the new chat.
The bot tells the *old* chat that it was displaced. A code that leaks therefore cannot silently
steal someone else's alerts.

In the chat, a repeated open event edits the message that is already there. A close arrives as a new
message. The notification that matters is therefore the one that says the alert cleared.

**Notifications** also shows whether a chat is linked already. For a linked chat, it shows:

- The display name captured at link time. Teamster truncates it if Teams handed back an implausibly
  long one. That name is whoever redeemed the code, not something this person chose.
- When the link was first established.
- When the link last changed. The wording makes clear that a service-url refresh updates the same
  field a new redemption does. A change there alone is therefore not proof of a takeover.

It never shows the raw Bot Framework conversation id or Azure AD object id. These are opaque
identifiers with no reason to be in a screenshot or a support ticket.

The page offers **Unlink**, which removes the caller's own recipient and stops delivery there.
Teamster resolves the recipient from the signed-in session, not from anything the form carries. It
can therefore only ever remove the caller's own link.

The page also offers **Cancel my code**. It is available whether or not the caller is currently
linked. It invalidates every code outstanding for their subject. Minting a new code already
supersedes an old one, but only once the replacement exists. That does not help if someone pasted a
code into the wrong window and nobody wants a replacement yet.

Teamster sends every response on this page with `Cache-Control: no-store`, including the page
itself. The page can show a live code or who currently holds one. Unlike the URL or an access log,
the response body is what a shared machine's cache or a signed-out browser's Back button would
otherwise replay.

Teamster's own webhook token, admin password or session cookie does not authenticate this endpoint.
`POST /bot/messages` is public. **Microsoft's** own signature authenticates every request on it
entirely. Teamster checks the signature against the Bot Framework's published metadata document
(`bot.metadata-url`) per its [authentication spec][bot-auth-spec]. Teamster checks these items
before it acts on anything in the request body:

- Issuer
- Audience
- Signature
- Expiry
- The activity's `serviceUrl` claim
- The channel the signing key is endorsed for

[bot-auth-spec]: https://learn.microsoft.com/en-us/azure/bot-service/rest-api/bot-framework-rest-connector-authentication

#### Talking to the bot

In the personal chat the bot answers:

| Command | What it does |
| --- | --- |
| `help` | Lists the commands. |
| `status` | Shows whether this chat is linked, to whom and since when, and which routes deliver to it. |
| `test` | Sends a test alert to this chat through the real delivery path, rendered with the universal webhook's default template. |
| `unlink` | Stops alerts arriving here (see below). |

Pick them from the bot's command menu above the compose box, or type them. A command is the whole
message. `/help` with a slash works too, but Teams' own `/` menu can get there first. The bot reads
anything else as a link code. If `test` gets no answer at all, the bot cannot send. Check the
`bot reply` and `bot test` lines in the log. Also check that `bot.tenant-type` matches the bot
registration.

In a team channel where the app is installed, mention the bot: `@Teamster help`,
`@Teamster status` or `@Teamster test`. There, `status` shows the destinations naming that
channel and the routes posting to them, and `test` posts a test alert to the channel. Both
need a destination for the channel under **Destinations**. The answer arrives in the thread of
your message. Group chats are not supported
([ADR 0069](docs/adr/0069-the-bot-answers-commands-in-team-channels.md)).

#### Leaving

Three ways out. The first two need no admin UI at all:

- **Send `unlink` to the bot**, or `stop`, or `unsubscribe`. The message has to *be* the word. "how
  do I unlink this chat?" is a question, not a command, and the bot treats it as one. The bot
  confirms. A new link code reconnects whenever you want it back.
- **Uninstall the bot.** Teams reports the removal and the link retires itself. Alerts then stop and
  do not pile up as permanent send failures.
- **Unlink in the admin UI**. Unlink your own chat from **Notifications**. If you administer
  recipients, unlink anyone's from **Recipients**.

Whichever way, the recipient row and any alert cards still tracked for it go together.

With [`bot.global-install`](#installing-the-bot-for-everyone) on, the first two are gone. The bot
answers `unlink` by saying IT manages the chat. **Notifications** has no Unlink button. The next run
reinstalls a removed app. An admin can still remove a recipient from **Recipients** ([ADR
0061](docs/adr/0061-no-opt-out-when-installed-for-everyone.md)).

#### Managing recipients

**Recipients** (`/admin/recipients`) lists everybody who has linked a chat. It shows their display
name (or subject, when Teams gave no name), when they linked, and which routes deliver to them by
name. So an admin about to unlink somebody can see what stops arriving before doing it, not after.
Viewing needs the `viewer` role and up. Unlinking needs `editor` and up, the same split every other
admin list uses. The page hides the button from a viewer and does not merely refuse the click.
Unlinking removes the recipient even if a route still names them, the same as deleting a
destination. A route left pointing at nobody shows up as a "missing recipient" in `/admin/routing`
and does not fail silently.

A permanent send failure means the person uninstalled or blocked the bot. Teamster records it on the
row as **blocked**, with the reason and when. The page shows it plainly, not as an icon to hover
over. This flag is informational only. It never stops Teamster from attempting the next alert, and a
successful send or update clears it automatically. A switch that turns delivery off would trade a
visible problem (this flag, and the metric behind it) for an invisible one. A person who reinstalled
the bot would then receive nothing again until an admin happened to notice and clear it by hand.
`GET /api/recipients` and `DELETE /api/recipients/{id}` are the same list and unlink action over the
API. The response omits the Bot Framework conversation reference, because nothing an admin does with
this API needs it.

#### Installing the bot for everyone

With `bot.global-install: true`, Teamster installs the bot's Teams app for every enabled member of
the tenant (not guests). IT can then message anyone without them linking a chat first ([ADR
0059](docs/adr/0059-install-the-teams-app-for-every-member.md)).

- The app has to be **published to the organization catalog**. Set `bot.app-id` to the manifest's
  `id`, or `bot.catalog-app-id` to the catalog id, so Teamster can find it.
- A **periodic run** every `bot.reconcile-interval` (default `6h`) installs for new members and
  reinstalls for anyone who removed the app. Only one replica runs at a time.
- People who already have the app, from a Teams **setup policy** for example, are only looked up.
  Without `TeamsAppInstallation.ReadWriteForUser.All` Teamster installs nothing and only finds the
  chats of people who already have the app.
- A person who left is marked departed once a listing no longer returns them, and removed 30 days
  later.
- **Nobody can opt out**. See [Leaving](#leaving). A person who removes the app gets it back with
  the next run.
- The bot records every personal install it hears about, and greets a new install with
  `bot.welcome-message` when that is set. It says nothing otherwise.

**People** (`/admin/people`, admins only) shows how many people have the app, the latest run with
its progress, and the installs that failed and why. **Install for all users** starts a run now, not
at the next interval. `POST /api/people/install` does the same, and `GET /api/people/runs/latest`
reports progress. A run started this way retries every failed and ineligible install at once,
without waiting for its next attempt. Use it after you grant a permission.

A route can deliver to **Any person named in the message** instead of a channel or one person: pick
it in **Delivers to**. Anyone who can edit routes can create one ([ADR
0087](docs/adr/0087-anyone-may-route-to-the-people-a-message-names.md)). The sender's message level
decides whom it reaches, not the route. A token that can message only its creator reaches only them
through it, however broad the selector. A message names the people in `recipients` or the
`teamster_recipient` label. See [Messages to individual people](#messages-to-individual-people).

Turning this on also needs a Teams app package, separate from the runtime configuration above.
[`manifest/`](manifest/) holds the `manifest.json` and icons that an operator uploads to Teams admin
center. Without them, nobody can install the bot. See [`manifest/README.md`](manifest/README.md) for
what to replace before packaging and how to build the zip.

#### Pacing

Teams throttles the bot as a whole, across every message, broadcast and install. Teamster paces each
call to stay under that limit. It does not find the limit by hitting it ([ADR
0085](docs/adr/0085-pace-bot-connector-calls.md)):

```yaml
bot:
  pacing:
    strategy: "process"       # each replica paces itself
    rate: 20                  # calls per second for this replica
    burst: 20
    conversation-rate: 0.5    # Teams allows a conversation 7 a second and 1800 an hour
    conversation-burst: 7
    retries: 3                # a 429 or 503 is sent again, after its Retry-After
    max-retry-wait: "30s"
```

- With several replicas, each one has its own budget. Divide the tenant's budget by their number.
- A `429` holds back **every** call until its `Retry-After` has passed, not only the one that got it.
- Nothing but a `429` or `503` is retried. After a `502` the message can have arrived already.
- A message that names people still has to finish within `server.write-timeout`. A send that would
  wait longer fails as transient (`502`). The sender then retries it.
- `teamster.throttled` and `teamster.pacing.wait` show how often Microsoft pushed back and how long
  calls waited (see [Metrics](#metrics)).

## Storage

| `database.driver` | What it is |
| --- | --- |
| `sqlite` | One file, no other runtime dependency, and exactly one instance: SQLite takes a single writer. The default. |
| `postgres` | Several instances sharing one database. |

Several instances means a few replicas behind one Service, each able to take any request. There is
no queue, no leader election and no sharding.

You configure Postgres with discrete settings, not a connection string. A config file value beats an
environment variable, so a URL in the file would take the password with it:

```yaml
database:
  driver: postgres
  postgres:
    host: pg.internal
    dbname: teamster
    user: teamster
    sslmode: require
```

The password is the fifth value that must stay out of the config file, alongside the webhook token,
the admin password and the two client secrets. Set `TEAMSTER_DATABASE_POSTGRES_PASSWORD`.

`sslmode` defaults to `require`. `verify-ca` and `verify-full` check the server against
`database.postgres.sslrootcert`. A managed Postgres usually needs this, because the container image
carries the public roots and not the provider's own.

### Moving from SQLite to Postgres

Take a bundle with `teamster export` (or `GET /api/config/export`), point the configuration at
Postgres, run `teamster migrate up`, and import it. **The bundle carries configuration, not runtime
state**: sessions, login flows and active events stay behind. So everyone signs in again. Any event
open at the moment you cut over has a card in Teams that the new instance has never heard of. The
next `open` posts a second card, and the eventual `closed` never edits the first. Close what you can
first.

## Shell completion

```bash
teamster completion bash > /etc/bash_completion.d/teamster
teamster completion zsh  > "${fpath[1]}/_teamster"
teamster completion fish > ~/.config/fish/completions/teamster.fish
```

Teamster generates the script from the command tree itself, so it knows every command, every flag,
and the values an enum flag accepts. For example, `--database-driver <TAB>` offers `sqlite` and
`postgres`. Regenerate it after you upgrade, and it picks up whatever the new release added.

Bash behaves differently. Every flag here also reads an environment variable, so an enum flag
completes to that variable's current value and not to the values the flag accepts. When the variable
is unset, nothing completes. When it is set, the completion is whatever it says, valid or not.
Commands and flags complete normally, and zsh and fish offer the real values. Reported upstream.

## Schema migrations

The schema is versioned. Starting the server applies whatever is missing. A single instance wants
this, and every earlier release did it implicitly. Upgrading needs nothing extra.

To make it a step of its own instead:

```bash
teamster migrate status      # what has been applied, and what has not
teamster migrate up          # apply everything pending
teamster migrate down        # roll back one migration
```

`database.migrate` decides what the server does when it opens a database that is behind:

| Value | What happens |
| --- | --- |
| `auto` | Apply the missing migrations. The default. |
| `verify` | Refuse to start, naming `teamster migrate up`. |
| `off` | Open it as it is. |

Set `verify` when you want to watch a schema change. Two examples are a deployment that runs
`teamster migrate up` as its own step before it rolls out the new version, and an installation whose
database user is not allowed to change the schema.

`teamster export` never migrates, whatever the setting: taking a backup must not be the thing that
changes an installation.

## Webhooks

### Alertmanager (0.31)

`POST /webhook/alertmanager`, authenticated with `Authorization: Bearer <token>`. See
[Authenticating a sender](#authenticating-a-sender).

A notification is one message, however many alerts Alertmanager grouped into it: one card per
`groupKey`, edited as alerts join, change and resolve. It routes on `commonLabels` (for a group of
one alert, that alert's labels) and on `teamster_receiver`, the receiver that sent it. It opens
while the group's `status` is `firing` and closes when it is `resolved`. A template finds the alerts
in `.Event.Alertmanager.Alerts`. See [Groups of alerts](#groups-of-alerts). Teamster closes cards
that an earlier release posted per alert as their alerts resolve ([ADR
0084](docs/adr/0084-an-alertmanager-notification-is-one-event.md)).

### Universal webhook

`POST /webhook/universal`, authenticated the same way. It routes on `labels` and renders its
`attributes` the way an Alertmanager alert's annotations are rendered. `state` is optional. A
`state` of `open` or `closed` opts into the tracked lifecycle. A repeat post with the same `key`
edits the card in place, and `closed` clears it. A message with no `state` is for a sender with no
such lifecycle. Teamster delivers it once and tracks it nowhere. This is the same fire-and-forget
contract that the Teams V2 webhook below has, but Teamster routes and templates the message first.
Any other `state` is refused with `400`. Alertmanager's `firing` and `resolved` arrive as `open` and
`closed`. See [ADR 0056](docs/adr/0056-events-not-alerts.md).

### Universal endpoints

`POST /webhook/universal/{endpoint}` takes the body of a sender that cannot be reshaped, such as a
provider that signs its requests and allows no custom headers. The endpoint verifies the sender,
turns the body into universal payloads with a jq program, and delivers them as `/webhook/universal`
does, so routes and templates stay the same ([ADR
0113](docs/adr/0113-transform-foreign-senders-at-universal-endpoints.md)). Manage endpoints with
`/api/universal-endpoints`. Whoever may use the universal webhook manages their own endpoints, and
webhook admins manage all of them. A name is lower case letters, digits and inner hyphens, at most
63 characters, and cannot change.

**Verifiers.** Each endpoint has one:

| `verifier.type` | Checks | Secrets |
| --- | --- | --- |
| `bearer` | `Authorization: Bearer` against the access tokens, as on `/webhook/universal`. The token's creator is the sender | none |
| `standard-webhooks` | The [Standard Webhooks](https://www.standardwebhooks.com/) signature in `webhook-id`, `webhook-timestamp` and `webhook-signature`, within 5 minutes | `signing_secret` (`whsec_` and a base64 key) |
| `hmac-sha256` | HMAC-SHA256 of the raw body in the header `verifier.header`, with an optional `verifier.prefix` such as `sha256=` and `verifier.encoding` `hex` (default) or `base64` | `secret` |

A secret takes one or two values, the current one and the next during a rotation at the sender.
Secrets are write-only: the API answers with their names only. A signed sender has no token. It
speaks for the endpoint's creator, and Teamster checks on every request that the creator may still
use the universal webhook.

**jq input.** The program reads one object and emits zero, one or several universal payloads:

```json
{"body": {}, "headers": {"webhook-id": "msg_1"}, "endpoint": {"name": "anthropic"}, "settings": {}}
```

- `headers` are lower-cased. `authorization`, `proxy-authorization`, `cookie`, `x-teamster-token`
  and the verifier's signature headers are removed. For `standard-webhooks` only
  `webhook-signature` goes, so `.headers["webhook-id"]` can serve as the `key`.
- `settings` are the endpoint's non-secret values. Never put a secret there: the program sees them
  and the `422` answer can quote them.
- Zero outputs answer `200 {"status":"ignored"}`. This is how a program drops events it does not
  want.
- An output must not set `recipients`, `broadcast` or the label `teamster_recipient`, and label
  values must be strings. Teamster sets the label `teamster_inbound` to the endpoint name, so a
  route can select on it. Templates see the name as `.Event.Universal.Endpoint`.
- An output's `key` reaches templates as `.Event.Key` with the endpoint name in front:
  `{key: "K"}` at endpoint `shop` is `shop:K`. An output without `key` gets a derived key that also
  includes the endpoint. Two endpoints therefore never share a card.

**Limits.** The body is at most 1 MiB. A program runs for at most `webhook.transform-timeout`
(default `200ms`) and emits at most `webhook.max-transform-outputs` (default `20`) outputs, each at
most 256 KiB and 1 MiB together. The programs have no environment, no `input` and no modules.
`webhook.secret-key` (`TEAMSTER_WEBHOOK_SECRET_KEY`, 32 bytes, base64) seals the secrets. It is
separate from the broker key. Without it an endpoint cannot hold secrets: the API answers `400`
and a stored one answers `503`.

**Duplicates.** A sender that signs its requests retries. An output with a `key` and no `state` is
claimed per endpoint and `key`, so a retry is not posted twice. If the delivery fails and no
destination received the output, the claim is released and the retry delivers. If at least one
destination received it, the claim stays: a retry would post a second copy there. The answer is
`502` in both cases. Two outputs with the same `key` in one request count as one: the second is a
duplicate. An output with `state` is tracked as `open` and `closed` events are, so a retried `open`
updates its card. An output with no `key` is delivered every time. Claims are kept for 24 hours.

**Answers.**

| Status | Meaning |
| --- | --- |
| `200` | Delivered, `{"status":"ignored"}` (no output) or `{"status":"duplicate"}` (every output was a repeat) |
| `400` | Body is not JSON or cannot be read |
| `401` | Signature or token not verified |
| `403` | The creator of the endpoint, or of the token, may not use the universal webhook |
| `404` | No such endpoint, or it is disabled |
| `409` | Another request is delivering the same event: retry later |
| `413` | Body larger than 1 MiB |
| `422` | The program failed, or an output is not valid. The body names the error |
| `503` | The endpoint has secrets and `webhook.secret-key` is not set |

Delivery errors answer as on `/webhook/universal`, for example `502`. `413` and the `400` for an
unreadable body come before the signature check, because verifying needs the body. A `401` instead
of a `404` already shows that an enabled endpoint of that name exists.

**Example.** An endpoint `shop` with `hmac-sha256` over `X-Signature` and `sha256=` in hex, and the
program `{key: .body.id, title: .body.event, labels: {event: .body.event}}`:

```sh
body='{"id":"evt_1","event":"order.paid"}'
sig=$(printf '%s' "$body" | openssl dgst -sha256 -hmac "$SECRET" -hex | sed 's/^.* //')
curl -X POST https://teamster.example.com/webhook/universal/shop \
  -H "X-Signature: sha256=$sig" -H 'Content-Type: application/json' -d "$body"
```

`POST /api/universal-endpoints/{id}/preview` takes `{"body": …, "headers": {…}}`, runs the program
and answers the payloads with one `/api/routing/match` answer each in `matches`. `matches` is left
out for a caller who may not view routing. The preview skips the verifier and delivers nothing.

### Messages to individual people

A message names the people it is for in a top-level `recipients` list: UPNs, mail addresses or Entra
object ids. A sender without such a field, such as Alertmanager, sets the label `teamster_recipient`
instead. It holds several addresses separated by commas. The list wins when both are there. A route
whose **Delivers to** is **Any person named in the message** sends each of them their own message,
rendered for them. A template can therefore greet them by `{{ .Recipient.GivenName }}` ([ADR
0063](docs/adr/0063-a-message-names-its-recipients.md)). See
[samples/universal-password-expiry.json](samples/universal-password-expiry.json).

**Naming people takes permission** ([ADR 0082](docs/adr/0082-naming-people-takes-permission.md)).
Teamster refuses a message that names anyone, in `recipients` or in the label, with `403` unless its
token can name them:

- The token needs a message level, chosen when it is minted: **only me**, **anyone**, or **anyone,
  and broadcast** (see [Broadcasts](#broadcasts)). It can never be higher than its creator's own
  level. Every use checks the creator's level as it is now.
- **Only me** is open to everyone who can use the webhook. Every address must be the token's
  creator: their Entra object id from their last sign-in (`auth.object-id-claim`), or the chat they
  linked. Teamster refuses a message that names anyone else.
- **Anyone** needs the level *anyone* under [Who may do what](#who-may-do-what), granted to a
  user, a group, a provider group or a role. Admins have it.
- `webhook.token` and tokens from before 0.11 have no creator, so they cannot name people. For such
  a sender, mint a token with a message level.

- An address is an Entra object id (a GUID), a UPN, or a mail address. A mail address matches the
  primary mail or any SMTP alias when no UPN does. Case is ignored. Anything else is
  `invalid-address`.
- Teamster looks a person up in the directory it keeps. It also looks them up in Graph when they are
  not there or the entry is older than `bot.directory-ttl`. Teamster finds aliases through Graph
  only. It does not ask Graph again for 10 minutes about an address that Graph does not know.
  Teamster does not reach guests, disabled accounts and people who left (`ineligible`).
- A mail address that two people share names nobody for certain. Teamster reports it as
  `ambiguous-address`. Name the person by UPN or object id instead.
- Alertmanager sets the label in the alerting rule, from another label or as a fixed list. For
  example: `teamster_recipient: "{{ $labels.owner_email }}"`.
- The bot needs a chat with them. With `bot.global-install` on, a message can install the app for up
  to `bot.inline-install-budget` people who lack it. The rest wait for the next run.
- A message can name at most `webhook.max-recipients` people (default 100). Teamster refuses a
  longer list with `400`. Up to `webhook.fanout-concurrency` people are sent to at once.
- With `state` `open`, Teamster updates each person's message in place on a repeat. A `closed` post
  with the same `key` sends each person the close. It does not need to repeat the recipients. A
  message with no `key` gets one that Teamster derives from its labels, time, url and recipients.

### Broadcasts

`"broadcast": true` sends a message to everyone the bot can reach, without listing them
([ADR 0083](docs/adr/0083-broadcasts-run-in-the-background.md)). See
[samples/universal-broadcast.json](samples/universal-broadcast.json):

```json
{
  "labels": {"kind": "notice"},
  "text": "The office is closed on Friday.",
  "broadcast": true
}
```

- It needs a token with the message level **anyone, and broadcast**. The creator of the token must
  hold the level **everyone** (see [Who may do what](#who-may-do-what)). Admins do.
- It goes through the routes like any message. Those that deliver to **People named in the message**
  send it to everyone. Channels and linked chats that it matches get it at once. Without such a
  route, Teamster sends nothing, not even to channels, and the answer is `422` with reason
  `no-addressed-route`.
- Everyone is every enabled member with the app installed, from the directory that global install
  keeps, plus everyone who linked a chat, each once. Without `bot.global-install`, that is only the
  people who linked a chat.
- Teamster delivers it once. It refuses `recipients`, the `teamster_recipient` label and `state`
  with `400`.
- The webhook answers `202` with the broadcast's `id` and a `status_url`. The run continues in the
  background, on whichever replica takes it. Another replica takes over from a replica that stops,
  within two minutes and from where it got to. Up to 25 people can therefore get the message twice.

```json
{"status": "accepted", "broadcast": {"id": "…", "state": "requested", "total": 0, …},
 "status_url": "/webhook/broadcasts/…", "delivered": 0}
```

`GET /webhook/broadcasts/{id}` needs a token of the same creator whose scope includes the universal
webhook. It answers with the state (`requested`, `running`, `done` or `failed`) and the counts
`total`, `delivered`, `unreachable` (blocked or removed the bot) and `failed`. **Broadcasts** in the
navigation (`/admin/broadcasts`, `GET /api/broadcasts`) lists your own, and everyone's for admins.
Finished broadcasts are kept for 30 days.

The answer says who was not reached:

| Answer | Means |
| --- | --- |
| `200 {"status":"ok"}` | Everything was delivered. |
| `200 {"status":"partial", "delivered": n, "undelivered": [...]}` | Some people cannot be reached, and a retry will not change that. |
| `422 {"status":"undelivered", ...}` | Nobody could be reached. Alertmanager does not retry a 4xx. |
| `502` | Something that may come right failed. Retry. |

Each entry in `undelivered` has the `recipient` as given and a `reason`. The reasons are:

- `invalid-address`
- `unknown-recipient`
- `ambiguous-address` (a mail address more than one person carries)
- `ineligible`
- `not-installed`
- `no-recipient` (the route addresses people and the message named none)
- `blocked` (the person blocked or removed the bot)

A message without a `state` that is retried after a `502` is delivered again to everybody, because
nothing identifies it as the same message. Use `state` `open` and a `key` when that matters.

### Authenticating a sender

Both webhooks take a token as `Authorization: Bearer <token>`. Two kinds of token are accepted:

- **An access token issued at `/admin/tokens`.** Anyone who may use a webhook can mint one (see
  [Who may do what](#who-may-do-what)): editors and admins for both webhooks, anyone else for the
  webhooks granted to them. Name it after the sender and choose the webhooks it may send to.
  Copy it at once: it is shown once and stored only as a digest. Revoke it when the sender goes
  away. You see and revoke your own tokens; webhook admins and admins see and revoke everyone's.
  The page lists when each token was last used. A token that should name recipients also needs a
  message level, see [Messages to individual people](#messages-to-individual-people). Scripts can
  do the same through `POST /api/tokens` with
  `{"name": "…", "scope": ["universal"], "messages": "self"}` (`messages` is `self`, `anyone`,
  `everyone` or absent), `GET /api/tokens` and `DELETE /api/tokens/{id}`.
- **`webhook.token`** (`TEAMSTER_WEBHOOK_TOKEN`), one deployment-wide token from configuration.
  It is optional. Use it when a sender has to be configured declaratively before anyone can sign
  in to issue a token. It cannot name recipients.

Prefer one issued token per sender, so each can be revoked without breaking the others. The
`X-Teamster-Token: <token>` header from earlier releases still works for either kind, but is
deprecated and will be removed in a breaking release
([ADR 0044](docs/adr/0044-webhook-access-tokens.md)).

**A token sends only where its creator may send, now.** Every use checks two things in Cedar: the
token's own scope must name the webhook, and its creator, with the roles and groups of their last
sign-in, must still be allowed to use it. Disabling the creator, removing them from a group, or
taking away their webhook level revokes their tokens at the next request. Tokens issued before this
release, and `webhook.token`, are unscoped: both webhooks, whoever made them. Mint new ones to bind
them. See [ADR 0077](docs/adr/0077-scoped-tokens-answer-to-their-creator.md).

Alertmanager, with the token in a file mounted from a Secret:

```yaml
receivers:
  - name: teamster
    webhook_configs:
      - url: http://teamster.monitoring.svc:8080/webhook/alertmanager
        send_resolved: true
        http_config:
          authorization:
            type: Bearer
            credentials_file: /etc/alertmanager/secrets/teamster/token
```

The Prometheus Operator's `AlertmanagerConfig`, with the token in a Secret key:

```yaml
receivers:
  - name: teamster
    webhookConfigs:
      - url: http://teamster.monitoring.svc:8080/webhook/alertmanager
        sendResolved: true
        httpConfig:
          authorization:
            type: Bearer
            credentials:
              name: teamster-webhook
              key: token
```

`curl`, for a quick test:

```bash
curl -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  --data @samples/alertmanager-firing.json http://localhost:8080/webhook/alertmanager
```

### When a sender is refused

- **`401`**, which Alertmanager logs as `unexpected status code 401`: Teamster did not accept the
  token. The server log says why (`msg="webhook refused" source=alertmanager reason=…`), and
  every refusal is counted in `teamster.webhook.receipts` with state `refused`. The usual causes:
  - The sender sets no `Authorization: Bearer` header, for example `basic_auth` instead of
    `authorization`. Basic auth is not accepted.
  - The token was revoked, or was never issued on this installation. Issued tokens live in the
    database, so they are not carried over by `teamster export`/`import` or to a fresh database.
  - `webhook.token` is set in a config file as well as in `TEAMSTER_WEBHOOK_TOKEN`. The config
    file wins, so the Secret's value is ignored. Remove the key from the file.
  - No token at all: with `webhook.token` unset and none issued, every sender is refused. Teamster
    logs this at startup.
- **`403 RBAC: access denied`**: this is not Teamster's answer. It is the wording of Envoy's RBAC
  filter. A service mesh (an Istio `AuthorizationPolicy`) or a gateway in front of the pod refused
  the request before it arrived. Allow the sender's workload to reach the webhook path there.
  Teamster's own `403` on `/webhook/*` is JSON:
  `{"error": "the token's scope, or its creator, does not allow this webhook"}`.
- **`403` with that JSON body**: a scoped token was used for a webhook its scope does not name, or
  its creator may no longer use it (disabled, removed from a group, or a level taken away). The
  log line `webhook refused` names the token and its creator, and the refusal is counted in
  `teamster.webhook.receipts` with state `forbidden`.
- **`403` naming recipients**: the message names people that its token may not name. Three messages
  are possible:
  - `this token may not name recipients` means the token has no message level, is `webhook.token` or
    predates 0.11, or its creator lost the level.
  - `this token may only name its creator` means an **only me** token named someone else, or
    Teamster does not know the creator's object id. In the second case, the creator signs in once or
    links their chat.
  - `this token may not broadcast` means a broadcast from a token below **anyone, and broadcast**,
    or from a token whose creator lost the level **everyone**.
- **`503`**: Teamster could not check the token because the database did not answer. The sender
  retries, as it does for any 5xx.

### What the webhook tokens protect

Only their tokens authenticate the webhook endpoints. Someone who holds a token can do more than
"file a spurious alert". The next paragraphs say what.

Alert labels and annotations are interpolated into templates, and the rendered text reaches a Teams
channel or a person's chat. The sanitizer bounds that. The markup allowlist is closed. It drops
`script` and `style` with their contents and discards every attribute except a link's `href`. An
`href` survives only for `http`, `https` and `mailto`. No scripts, no images, no pixel trackers, no
`javascript:`.

What it does **not** bound is links themselves. Message text is Markdown, so an annotation
containing `[Open the runbook](https://evil.example/login)` renders as exactly that. The visible
text says one thing and the destination is another. A service your people trust delivers it, in a
channel or a 1:1 chat they are on call for. That is a workable phishing setup. Alert traffic at
three in the morning is close to the worst context in which to ask somebody to check a URL before
they click.

The sanitizer keeps links on purpose, because templates link to runbooks and dashboards, which is
most of what message text is for. So the control is the token, not the allowlist:

- **Treat a token as a credential, not a formality.** It is the whole boundary. Revoke an issued
  token at `/admin/tokens`. Rotate `webhook.token` by changing the config and restarting.
- **Do not expose the webhook endpoints to the internet** if only in-cluster senders need them.
  Alertmanager posting from inside the same cluster needs no ingress at all.
- **Give each sender its own issued token**. You can then revoke one without breaking the others.
  Scope it to the one webhook the sender uses. A token still reaches every route behind that
  webhook, so senders in different trust boundaries still need separate deployments.
- **Terminate TLS in front of Teamster.** The token travels in a header on every request.
- A refused token is counted (`teamster.webhook.receipts`, state `refused`), so a token being
  guessed at is visible and not silent. Alert on it.

The same reasoning applies to anyone who can edit templates. They can of course write whatever link
they like. But that is an authenticated admin action, scoped by permission grants, and a far smaller
group than "whatever can reach the webhook port".

Payload shape, for an event with a lifecycle:

```json
{
  "key": "optional-stable-id",
  "state": "open",
  "labels": {"alertname": "HighCPU", "severity": "critical"},
  "attributes": {"summary": "CPU spiking"},
  "time": "2025-12-07T20:07:00Z",
  "url": "https://grafana.example/d/cpu",
  "title": "optional, sent as-is when the route has no template",
  "text": "optional, Markdown, sanitized the same way a template's text is",
  "card": {"optional": "Adaptive Card JSON, sent as-is when the route has no template"}
}
```

Every field is optional:

| Field | Meaning |
| --- | --- |
| `key` | Identifies the event across posts. Without one it is derived from the source, `url`, `time` and the sorted labels |
| `state` | `open`, `closed` or absent; anything else is a `400` |
| `labels` | What routes select on |
| `attributes` | Free text for templates, as `.Event.Universal.Attributes`; only their keys are sampled |
| `time`, `url` | When the event started and where it came from, as `.Event.Universal.Time` and `.URL` |
| `title`, `text`, `card` | Direct content, see below |

A general message needs only `labels` and `attributes`:

```json
{
  "labels": {"app": "checkout", "environment": "production"},
  "attributes": {"summary": "Deployment finished"}
}
```

See [samples/universal-message.json](samples/universal-message.json) alongside
[samples/universal-open.json](samples/universal-open.json) and
[samples/universal-closed.json](samples/universal-closed.json).

Before ADR 0056 this webhook took `status`, `fingerprint`, `annotations`, `starts_at`, `ends_at` and
`generator`. They are gone, not aliased: rename them to `state` (`firing` → `open`, `resolved` →
`closed`), `key`, `attributes`, `time` and `url`, and drop `ends_at`.

`title`, `text` and `card` matter only for a route with no `TemplateID`. A route that has one
renders through it exactly as before, and Teamster ignores these three fields for that delivery. A
route with no template sends them directly instead. A sender that already knows what it wants to say
can therefore skip writing a template. A message that has no template and carries none of the three
still goes out, with teamster's built-in default. The default has a title taken from `summary` or
`alertname`, the state and description, and the event as a JSON block. A small card that says so
follows every message sent without a template. Set `server.external-url` to the address people use
for the admin UI, and that card links straight to where templates are created. See
[samples/universal-direct-message.json](samples/universal-direct-message.json) and [ADR
0036](docs/adr/0036-direct-content-when-a-route-has-no-template.md) and [ADR
0039](docs/adr/0039-built-in-default-message.md).

### Teams V2 (Power Automate) webhook

This webhook is for migrating a sender that already posts to a Microsoft Teams "Workflows" webhook.
It accepts the payloads that webhook accepts. To move a sender, you change one URL and do not
rewrite the sender.

`POST /teamsv2/{team}/{channel}/{token}`. It needs no header, because the URL is the credential,
exactly as it was before.

Create the endpoint under **Teams V2 webhooks** on `/admin`: pick the destination to post into and
give the URL two readable segments (lower case letters, digits and hyphens). The page that answers
the form shows the full URL, token included, once. Its host is `server.webhook-url`, or the host the
page is read on when that is empty. Teamster stores only a digest of the token, so it cannot show
the token again. If the token is lost or leaks, use **New token**. It replaces the token and stops
the old URL working.

The endpoint accepts three bodies. It recognises the shape from the body itself:

```json
{
  "type": "message",
  "attachments": [
    {
      "contentType": "application/vnd.microsoft.card.adaptive",
      "content": {"type": "AdaptiveCard", "version": "1.4", "body": []}
    }
  ]
}
```

```json
{"text": "something broke on node-3"}
```

```json
{
  "@type": "MessageCard",
  "themeColor": "D70000",
  "title": "Disk almost full",
  "text": "node-3 is at 94%",
  "sections": [{"facts": [{"name": "severity", "value": "critical"}]}],
  "potentialAction": [
    {"@type": "OpenUri", "name": "Open runbook", "targets": [{"os": "default", "uri": "https://example.test/runbook"}]}
  ]
}
```

An Adaptive Card is forwarded to Teams byte for byte. Text is sanitized against the same allow-list
the templates use.

Teamster converts a MessageCard into one Adaptive Card, and the conversion loses two things.
Teamster drops actions other than `OpenUri` (`HttpPOST`, `ActionCard`, `InvokeAddInCommand`),
because each needs the connector to call the sender back and nothing here can. `themeColor` becomes
one of the five container styles that Adaptive Cards has, chosen by hue. Red reads as `attention`,
orange and yellow as `warning`, green as `good`, blue and purple as `accent`, and a grey gets none.

By default Teamster posts the payload as it came, with a small card after it that says no template
is defined. You can instead pick a **Template** for the endpoint in its form. The template then
shapes the message:

- `.Event.Title`, `.Event.Text` and `.Event.Card` hold the parsed message, and `.Event.Source` is
  `teamsv2`. `Text` is already HTML. There is no `.Event.Alertmanager` or `.Event.Universal`.
- `.Payload` is the body as it was sent, for fields the parsed form flattens, such as
  `{{ .Payload.themeColor }}` or `{{ range .Payload.sections }}`.

The template preview has a **Teams V2: build failed** sample to try this against, and a **Teams
V2: card with long facts** sample.

Some cards render badly in Teams. For example, a FactSet with long values squeezes its titles to a
letter a line. To change the layout and keep the content, take the card apart with `cardParts` in a
template. Then choose that template for the endpoint, or make it the Teams V2 default (see [Default
templates](#default-templates)). Two presets do this already. **Teams V2 webhook message as text**
sends the card's first text as the title and the facts in a code block. **Teams V2 webhook card,
facts stacked** sends a card with each fact as a heading over its value.

Teamster tracks nothing afterwards. These payloads have no state and no key, so a message sent this
way is never updated or closed. An event with a state is different, because Teamster keeps its card
up to date.

The endpoint answers with these codes:

- `200` when the message was posted.
- `404` for a team and channel nobody configured.
- `401` for a wrong token.
- `400` for a body that carries neither text nor a card.
- `413` for a body over 128 KiB.
- `502` when Teams or the database fails, or the endpoint's template does not render.

## Templates

A template can name the webhooks whose payloads it handles: **Alertmanager**, **Universal webhook**
and **Teams V2 webhook**. Leave all unticked for any.

- A Teams V2 endpoint only offers templates that handle Teams V2 payloads.
- A route whose selector pins `teamster_source` only offers templates for that webhook.
- If an event reaches a template that is not written for its webhook, the event gets its webhook's
  default template instead, or the built-in message when there is none. Teamster logs a warning.
- A template that a route or a Teams V2 endpoint still uses cannot be deleted. The refusal names the
  routes and webhooks to give another template first. It only counts those you cannot read.
  `DELETE /api/templates/{id}` answers `409 Conflict` with the same message.

### Default templates

Each webhook has a **default template**. A message from it renders with this template when its route
(or Teams V2 endpoint) names no template that handles it. Choose them under **Default template per
webhook** in the templates panel, or with `GET`/`PUT /api/templates/source-defaults`:

```json
{"templates": {"alertmanager": "<template id>", "universal": "<template id>", "teamsv2": ""}}
```

An empty id is the built-in message. Only a template that handles the webhook can be its default.

On its first start, teamster stores three presets. It makes each the default of its webhook, unless
that webhook already has a default:

| Preset | Renders |
| --- | --- |
| Alertmanager (default) | A state-coloured card: summary, severity, description, labels, start and end, and links to the generator URL and a `runbook_url` annotation |
| Universal webhook (default) | The sender's own card or text when it sent one, otherwise a state-coloured card: summary, state, description, labels and the URL |
| Teams V2 webhook (default) | The payload's card, a MessageCard converted to one, or its text alone |

They are ordinary templates. Edit them freely, or delete them once nothing uses them. Teamster does
not recreate a deleted preset. The same presets are under **Start from a preset** in the template
editor, which fills the name, title, text, card and webhooks at once. The editor also offers the two
Teams V2 layouts described under [Teams V2 (Power Automate)
webhook](#teams-v2-power-automate-webhook), which are never stored on their own.

A card body that renders to nothing sends no card and does not fail.
`{{ if .Event.Card }}…{{ end }}` does the same for a payload without a card.

A template has three optional parts. It needs at least one of them:

| Part | What it is | Where it shows |
| --- | --- | --- |
| Title | A template rendering to one line of plain text | The Teams activity feed preview |
| Message text | A template rendering to formatted text | The message body |
| Adaptive Card JSON | The card, as before | Below the text |

A message that is only a card previews in the activity feed as `Card`, which is why the title
exists. A card without a title falls back to a summary line. That line is the Alertmanager
annotation or universal attribute `summary`, then `labels.alertname`, then `Update`. So a card-only
template still previews as something readable. Teamster leaves text without a title alone, because
the feed previews the text itself.

The bot sends the title as the activity's `summary`, which is the line the feed shows. A channel
post with a card also puts the title at the top of the card. A new channel post can be only one card
([ADR 0057](docs/adr/0057-channel-posts-carry-a-feed-summary.md)).

Message text is **Markdown**. Teamster renders it to HTML and sanitizes it before it sends it. These
elements survive: `p`, `br`, `b`, `strong`, `i`, `em`, `u`, `s`, `code`, `pre`, `blockquote`, `ul`,
`ol`, `li`, `h1`–`h3` and `a`. Teamster drops `script` and `style` with their contents and unwraps
anything else to its text. A link keeps its `href` only for `http`, `https` and `mailto`.

Raw HTML passes through the Markdown parser, so **a template written as HTML keeps working** and
needs no migration. That is what the passthrough is for. The one visible difference is a fragment
that is only inline markup, like `<b>bold</b>` with no block element around it. It becomes the
paragraph that it always implied.

The same sanitized text reaches both transports. A Team channel gets the HTML. A person's chat gets
Markdown that Teamster emits from that sanitized HTML, not from the template source. One sanitizer
covers both.

An annotation or attribute ends up in that text, so you cannot trust it to be markup-free.
Sanitizing bounds what it can do: no scripts, no images, no `javascript:` or `data:` links. But it
does not make event data inert. Anyone who can POST a webhook can put a **link** in a message, with
link text that need not match where it leads. See [what the webhook tokens
protect](#what-the-webhook-tokens-protect).

## Template data

Templates receive:

- `Event` (the normalized event, below)
- `Now` (RFC3339 string)
- `Payload` (the request body as decoded JSON; Teams V2 only)
- `Recipient` (who a chat message is rendered for; empty for a channel, see
  [Personal messages](#personal-messages))

Every event has the same core, whichever webhook it arrived at:

| Field | Holds |
| --- | --- |
| `.Event.Source` | `alertmanager`, `universal` or `teamsv2` |
| `.Event.Key` | What identifies the event across posts |
| `.Event.State` | `open`, `closed` or empty for a one-shot message |
| `.Event.Labels` | What routes select on, `teamster_source` included |
| `.Event.Title`, `.Event.Text`, `.Event.Card` | Direct content, when the sender supplied it |

What only one webhook knows lives in that webhook's extension:

| Extension | Fields |
| --- | --- |
| `.Event.Alertmanager` | The group's `Alerts`, `Receiver`, `GroupKey`, `GroupLabels`, `CommonLabels`, `CommonAnnotations`, `ExternalURL`, and for a group of one alert its `Annotations`, `StartsAt`, `EndsAt`, `GeneratorURL` |
| `.Event.Universal` | `Attributes`, `Time`, `URL`, `Recipients`, `Endpoint` |

An extension is nil for every other webhook, and a template that reaches into a nil one fails to
render. A template that handles one webhook only can read its extension directly —
`{{ .Event.Alertmanager.Annotations.summary }}`. A template for any webhook wraps it in `with`:

```gotemplate
{{ with .Event.Alertmanager }}{{ .Annotations.summary }}{{ end }}
{{ with .Event.Universal }}{{ .Attributes.summary }}{{ end }}
```

The migration that introduced events rewrote stored templates written against the old `.Alert` data.
`.Alert.Status` and `.Alert.Fingerprint` became `.Event.State` and `.Event.Key`.
`.Alert.Annotations` and its siblings moved into the Universal extension for a template that handles
only the universal webhook, and into the Alertmanager one otherwise. See [ADR
0056](docs/adr/0056-events-not-alerts.md).

Helper functions:

- `toJSON` to JSON-encode structures
- `cardParts` to take an Adaptive Card apart: `{{ $p := cardParts .Event.Card }}` gives
  `$p.Texts` (every TextBlock and RichTextBlock, in order), `$p.Facts` (each with `.Title` and
  `.Value`) and `$p.Actions` (each `Action.OpenUrl` with `.Title` and `.URL`), searched through
  containers, columns and tables. A message without a card gives empty lists. Use sprig's `first`
  and `rest` rather than `index $p.Texts 0`, which fails on an empty list
  ([ADR 0099](docs/adr/0099-a-template-takes-a-card-apart.md))
- `default` to provide fallbacks, including for a key an event did not set. It takes the value
  first and the fallback second, the reverse of sprig's: write `default .x "y"`, not
  `.x | default "y"`, which always yields `"y"`
- [sprig](https://masterminds.github.io/sprig/)'s functions (strings, regular expressions, lists,
  dicts, semver and more), except `env`, `expandenv`, `getHostByName`, those that read the clock or
  randomness (`now`, `ago`, `date`, `rand…`, `uuidv4`) and the crypto functions ([ADR
  0091](docs/adr/0091-sprig-template-functions.md))

### Personal messages

A chat message is rendered for one person, and `.Recipient` is who they are in Entra
([ADR 0086](docs/adr/0086-a-personal-message-names-only-its-recipient.md)):

| Field | Holds |
| --- | --- |
| `ID`, `DisplayName`, `GivenName`, `Surname`, `UPN`, `Mail` | Who they are |
| `JobTitle`, `Department`, `CompanyName`, `OfficeLocation`, `EmployeeID` | Where they work |
| `Address.Street`, `.PostalCode`, `.City`, `.State`, `.Country` | Their business address |
| `BusinessPhones` (a list), `MobilePhone` | How to call them |
| `PreferredLanguage`, `UsageLocation` | Which language to write in, such as `de-DE` |

```gotemplate
{{ if eq .Recipient.PreferredLanguage "de-DE" }}Hallo{{ else }}Hello{{ end }} {{ .Recipient.GivenName }},
please return your laptop to {{ .Recipient.OfficeLocation }}, {{ .Recipient.Address.City }}.
```

A field Entra does not have for someone is empty. People already in the directory get these fields
at the next install run (`bot.reconcile-interval`). They also get them the next time a message reads
them after `bot.directory-ttl`. A linked chat has them when its person is in the directory. If not,
it has only `ID` and `DisplayName`.

When a route delivers to the people a message names, each person's message names only them:

- `.Event.Universal.Recipients` and the `teamster_recipient` label hold only the address that named
  them.
- An Alertmanager group holds only the alerts that name them and the alerts that name nobody. With
  one such alert left, the flat `Annotations`, `StartsAt`, `EndsAt` and `GeneratorURL` are filled.

A template therefore cannot show anybody who else got the message. A channel, and a route to one
linked chat, still sees the whole event.

### Groups of alerts

`.Event.Alertmanager.Alerts` holds every alert of the notification, each with `Status` (`firing` or
`resolved`), `Labels`, `Annotations`, `StartsAt`, `EndsAt`, `GeneratorURL` and `Fingerprint`.
`.Event.Labels` and `CommonAnnotations` are what they all share. The flat `Annotations`, `StartsAt`,
`EndsAt` and `GeneratorURL` are a shortcut for a group of one alert and empty otherwise. `len`
counts the alerts:

```gotemplate
{{ if eq (len .Event.Alertmanager.Alerts) 1 }}
  {{ .Event.Alertmanager.Annotations.summary }}
{{ else }}
  {{ range .Event.Alertmanager.Alerts }}{{ .Labels.alertname }} ({{ .Status }}): {{ .Annotations.summary }}
  {{ end }}
{{ end }}
```

The Alertmanager preset lists the alerts of a larger group, and the editor's palette has an **Alert
list** snippet. A preset only seeds a new installation. An installation seeded before ADR 0084 shows
a group with its old default template, which has no alert list and has the shared `alertname` as its
title. To update it, apply the preset again with **Start from a preset**.

## Editor completion

The template fields, a route's label selector and the label box on `/admin/routing` are code editors
with completion. Inside `{{ … }}` they offer the template data (`.Event.State`, `.Event.Labels`,
`.Now`, …), the functions above and text/template's own, and the actions (`if`, `range`, `end`, …).
After a label map such as `.Event.Labels.` or `.Event.Alertmanager.CommonLabels.`, or an attribute
map such as `.Event.Alertmanager.Annotations.` or `.Event.Universal.Attributes.`, they offer the
keys that recent events actually carried. A key that cannot follow a dot, such as
`app.kubernetes.io/name`, is inserted as `(index .Event.Labels "app.kubernetes.io/name")`. In the
card they offer Adaptive Card element types, property names and enum values, taken from the same
renderer the preview uses. A label selector and the routing check offer label keys, and then the
recent values of the key chosen. `Ctrl-Space` asks for completion anywhere. Without JavaScript the
fields are plain text boxes, as before.

The label keys and values come from the events this service receives. Teamster samples every
Alertmanager and universal event, whether or not a route matches it, and keeps the samples in the
`event_samples` table. **Attribute values are never stored**. Teamster stores only the keys of
Alertmanager annotations and universal attributes, because they are free text that can carry detail
nobody asked this service to keep. Teamster stores label values. For that reason, only a role that
can edit templates or routes can read them, at `GET /api/samples`.

```yaml
samples:
  enabled: true              # sample incoming events at all
  retention: "720h"          # forget a key or value not seen for this long
  max-values-per-key: 50     # keep only the most recently seen values of each label key
  max-value-length: 200      # do not sample a longer label value
  lru-size: 4096             # tuples held in memory to coalesce writes
  flush-interval: "5m"       # write a tuple already stored at most this often
```

Sampling never delays a delivery. Events go to a background writer that drops them if it falls
behind. A label that every event carries is written once per `flush-interval`, not once per event.
Counts are therefore approximate. Replicas sharing Postgres add to the same rows. Setting
`enabled: false` stops sampling and serving; rows kept before stay in the table until deleted.

## Notes

- A route's selector matches when every one of its labels is on the alert with the same value.
  Every matching root route delivers, highest priority first. A selector left empty matches every
  alert.
- Routes nest. A child refines its parent's match and sends the alert somewhere else. It sends it
  *as well as* its parent, or *instead of* it when marked greedy. A child that names no destination,
  person or template inherits the nearest ancestor's, so "the same card, one more channel" is a
  one-field route. A greedy child takes *both* of its parent's deliveries with it. It does not take
  just the one it shares a kind with.
- A child route without a selector receives every alert its parent does. Use it to send all of a
  route's alerts to one more channel. It cannot be greedy.
- A route marked **Child routes deliver as well as this route, never instead of it** cannot be
  replaced. Teamster refuses a greedy child below it, and a greedy child saved before delivers as
  well as it.
- A route has two targets. They are independent, not alternatives. One is a destination for a Team
  channel. The other, optional one is a person for a chat. A route naming both sends both: one card
  and one chat message. Teamster claims and tracks each on its own, so one failing does not cost the
  other its message. A route naming neither delivers nothing.
- Delivering to a person needs a linked chat and a configured bot; see the recipient section. Any
  admin or editor who can edit routes can point one at any linked person. Grants scope Teams and
  channels, and a person is neither.
- A root route must deliver to a channel or a person. A refining route either names its own target,
  or keeps its parent's and uses a different template.
- A route with children cannot be deleted. Remove or reparent them first. An orphan becomes a root
  that matches alerts its parent used to filter out.
- A database file written before the `DATETIME` timestamp fix cannot be read. Migrating it fails and
  names the file. Delete it and start again to recreate the schema.
- Every event carries the label `teamster_source`: `alertmanager`, `universal` or `teamsv2`, for the
  webhook it arrived at. The server sets it and overwrites a sender's own, so a route can select on
  it, for example `{"teamster_source": "alertmanager"}`. Teams V2 messages are routed too. Each
  endpoint has a linked route selecting `teamsv2` and the URL's `teamster_team` and
  `teamster_channel`, which only the URL can set. Child routes under it deliver as well as it, never
  instead of it.
- An Alertmanager event also carries `teamster_receiver`: the receiver Alertmanager sent it through,
  without the `<namespace>/<config>/` prefix the Prometheus Operator adds. The server sets it, so an
  Alertmanager route tree can keep picking the channel. Use one teamster route per receiver, for
  example `{"teamster_receiver": "infra"}` ([ADR
  0104](docs/adr/0104-the-alertmanager-receiver-is-a-label.md)).
- Teamster uses a default route only if no other root route matches. A root route without a selector
  therefore leaves it nothing to catch.
- Where no route matches and there is no default route, the message goes to the **global default
  destination**. The first destination you create becomes the global default. An admin can make
  another one the default from the Destinations list. Only one destination is the default at a time.
  It cannot be deleted while other destinations remain. Switch the default first. The route list and
  the routing page show it as a built-in route. Its template is chosen on that row in the Routes
  panel, or with `PUT /api/routes/global-default` and `{"template_id": "…"}`. Without one, it sends
  the built-in default message. If you delete the chosen template, it goes back to the built-in
  message.
- Open events are tracked per channel and per person, so an event that fans out updates and closes
  every message it sent. One target failing does not stop the others. The response is a `502`, and
  the sender's retry updates what already landed and does not duplicate it.
- In a chat, a repeated `open` edits the message in place, and a `closed` sends a new one. Teams
  does not re-notify on an edit. If the close edited in place, whoever is on call would never be
  told that the alert cleared.
- If somebody uninstalls or blocks the bot, Teamster counts that delivery as `blocked` and not
  `failed`. It stops retrying for that event. The next event tries again.
- Teamster claims the right to post a card before it posts the card. Two deliveries of the same
  event to the same channel therefore produce one card, not two. The one that loses gets a `502`,
  and its retry edits the card that the winner made. The next attempt takes over a claim left behind
  by a process that died, after `max(30s, 3 x graph.timeout-sec)`.
- A database written before templates had a title gains the columns the first time a newer build
  migrates it. Nothing needs to be deleted.

## Sample payloads

See the JSON examples in [samples](samples):

- [samples/alertmanager-firing.json](samples/alertmanager-firing.json)
- [samples/alertmanager-resolved.json](samples/alertmanager-resolved.json)
- [samples/alertmanager-group.json](samples/alertmanager-group.json)
- [samples/universal-open.json](samples/universal-open.json)
- [samples/universal-closed.json](samples/universal-closed.json)
- [samples/universal-message.json](samples/universal-message.json)
- [samples/universal-direct-message.json](samples/universal-direct-message.json) — direct
  content, for a route with no template
- [samples/universal-password-expiry.json](samples/universal-password-expiry.json) — a message to
  the people it names
- [samples/teamsv2-card.json](samples/teamsv2-card.json)
- [samples/teamsv2-text.json](samples/teamsv2-text.json)
- [samples/teamsv2-messagecard.json](samples/teamsv2-messagecard.json)

## Signing in

The admin UI needs a session. Configure either or both:

- **An OIDC provider.** Point `auth.oidc-discovery-url` at the provider's
  `/.well-known/openid-configuration`, and set `auth.oidc-client-id` and `auth.oidc-redirect-url`,
  then name the claim that carries the roles. For Keycloak that is usually `realm_access.roles` for
  a realm role, or `resource_access.<client>.roles` for a client role. A public client using PKCE
  needs no secret.
- **Local credentials.** `admin.username` and `admin.password` are accepted at `/admin/login`.

Teamster looks for the claim in the ID token, then at the userinfo endpoint, then in the access
token. The first hit wins. Keycloak's built-in role mappers populate the **access token** and leave
roles out of the ID token, so a realm needs no mapper changes. If you want the roles to travel in
the ID token instead, Teamster prefers them there. [Configuring Keycloak](docs/keycloak.md) covers
the client, the role and the mapper.

Signing in no longer decides access. The role does. A user whose claim names none gets
`auth.default-role` or, with none configured, nothing at all. Whether everyone in the realm can
reach this client is therefore the provider's decision. If they can, leave `auth.default-role`
empty, because that is the safe setting. Keep the local credentials configured either way. They are
the way back in if the provider is unreachable or the claim is wrong.

`/api` accepts either a session or those same credentials as HTTP basic auth. Existing automation
therefore keeps working, and the admin UI's own fetches work for a session that never saw the local
password.

### Delegated Teams/Channels (optional)

Keycloak can broker the OIDC login above against Microsoft Entra as an upstream identity provider.
In that case `auth.broker.enabled` lets the Destinations picker offer each admin their own Teams and
channels alongside the tenant-wide list. It uses the Entra token that Keycloak already stored for
that login, and does not need a delegated Entra registration of Teamster's own. See [ADR
0037](docs/adr/0037-delegated-teams-via-keycloak-broker-token.md).

```yaml
auth:
  broker:
    enabled: true
    idp-alias: "microsoft"                 # the Entra identity provider link's alias in Keycloak
    token-encryption-key: "<32 random bytes, base64>"   # e.g. openssl rand -base64 32
```

It is off by default and needs `auth.oidc-discovery-url` configured. A local login, or an OIDC login
through a realm with no Entra federation, never sees the "My Teams" toggle regardless.
`token-encryption-key` belongs to Teamster alone: it encrypts the Keycloak tokens Teamster stores in
its own database, and Keycloak never sees it.

Teamster fetches the token through Keycloak's Identity Brokering API V2 when
`auth.oidc-client-secret` is set. It falls back to V1 when V2 fails or there is no secret. Keycloak
can therefore switch from one to the other without a Teamster change ([ADR
0092](docs/adr/0092-identity-brokering-api-v2-with-v1-fallback.md)). [Configuring
Keycloak](docs/keycloak.md#delegated-teams-and-channels) describes the Keycloak side for either
version: Store Tokens, the client's external token capability for V2 or the `broker` `read-token`
role for V1, and the delegated Entra scopes.

## Roles

Three roles, in order: `admin`, `editor`, `viewer`.

| Role | May |
| --- | --- |
| `admin` | everything, including whatever later releases add |
| `editor` | read the configuration and change it |
| `viewer` | read it, and nothing else, plus [link or unlink their own chat](#linking-your-chat) |

**Every role in the claim is mapped one to one, by name.** A client or realm role called `admin`,
`editor` or `viewer` **is** that role here, and one called `auditor` arrives as `auditor`. There is
nothing to configure in between. A user who carries several roles holds all of them.

**A role only means something if a policy says so.** The rules are Cedar policies in
[`internal/authz/policies.cedar`](internal/authz/policies.cedar), embedded in the binary. A role no
policy mentions grants nothing. That makes it safe to pass every claim value through. To make a role
of your own useful, change that: define `auditor` in the provider, then add a policy for
`Role::"auditor"`.

**`admin`, `editor` and `viewer` are the required minimum.** The shipped policies define those
three. The admin UI asks about them when it decides whether to show a control, and
`auth.default-role` can be set to them. Removing or renaming them in the policy file breaks the UI.
Adding to them does not.

### Owning and sharing records

Whoever creates a template, destination, route, webhook endpoint or group **owns** it. Records that
existed before this release are owned by the admins. Editing a record shows **Who may do what**.
There an owner, or anyone holding `share`, gives a user, a group, a provider group or a role these
actions:

| Action | Lets them |
| --- | --- |
| `read` | see the record |
| `update` | change it |
| `delete` | delete it |
| `attach` | point routes and webhooks at it: a destination they can route into, a template they can render with |
| `share` | give others what they hold themselves |
| `own` | everything, including passing ownership on |

Granting `own`, or taking it away, takes ownership yourself. Nobody can give more than they hold.
Someone with no role but a shared record sees `/admin` with just what was shared. Pages built from
the whole configuration stay closed to them: the routing graph, previews and the export. Editors
keep editing everything. `create` on a whole collection is granted through the API:

```bash
curl -u admin:pw -X POST http://localhost:8080/api/sharing -d '{"principal_type": "group",
  "principal_id": "<group id>", "resource_type": "Route", "resource_id": "*", "actions": ["create"]}'
```

`GET /api/sharing?type=Template&id=…` lists a record's permissions, and `DELETE /api/sharing/{id}`
revokes one. Teamster audits every change in its own transaction. Each permission is a Cedar policy.
See [ADR 0075](docs/adr/0075-own-and-share-records-through-generated-policies.md).

A group's page in the admin UI shows three things. The first is its members. The second is **What
this group may do**. It lists every record the group reaches that you can read, directly or through
a parent group or role, with the reason. For admins it also lists the group's webhook and message
levels. The third is **Who may manage this group**. You edit a direct grant in place there.

### Who may do what

**/admin/access** is where records are shared across a class. Admins and anyone holding a grant, a
record's owner included, can open it, and only they see it in the menu. To share records:

1. Pick a kind of resource (templates, destinations, routes, webhook endpoints, groups).
2. Tick the records.
3. Choose a user, group, provider group or role from the list, and the actions to give.
4. Save.

The page lists only records that you can share. Teamster saves a batch all or nothing. You can name
a person or provider group that has not signed in yet in the field below the list. Saving warns that
the access applies once they do, here and on a record's own edit page. You can edit each record's
grants in place from the same page or from the record's own edit page ([ADR
0088](docs/adr/0088-open-the-access-page-to-whoever-may-share.md)).

Admins additionally see:

- every grant, with record names and links;
- who may send to the webhooks;
- who may message people;
- the Cedar policies in force, both the embedded ones and the ones generated from grants;
- **Access check**, with two questions. **Who can ...?** takes an action and a record. It lists the
  users who can do it, with the policies that allow it. **What may ... do?** takes a user, group,
  provider group or role. It lists what that principal reaches, and why.

**My access** in the user menu (`/admin/me`) shows anyone signed in their roles, groups, webhooks
and whom they can message. It also shows the records shared with them, with links, and through whom.

You set webhook permission per user, group, provider group or role, at one of five levels. Pick the
principal from a searchable list. Someone who has not signed in yet goes under **Someone not
listed**:

| Level | Webhooks |
| --- | --- |
| none | none |
| Alertmanager | `/webhook/alertmanager` |
| Universal | `/webhook/universal` |
| both | both |
| admin | both, and managing everyone's tokens |

Editors and admins can use both webhooks without a level. The API is `PUT /api/access/webhooks` with
`{"principal_type": "group", "principal_id": "…", "level": "alertmanager"}`. See [ADR
0076](docs/adr/0076-webhook-permissions-and-access-overviews.md).

You set who can message people the same way. Everyone signed in can name themselves:

| Level | May name | Cedar action on `People::"*"` |
| --- | --- | --- |
| none | themselves only | `messageSelf`, everyone's |
| anyone | anyone in the tenant | `message` |
| everyone | anyone, and [broadcast](#broadcasts) to everyone | `broadcast` |

Each level includes the ones above it, so granting **everyone** is enough to broadcast. Grant it
to the office admins who send notices to colleagues. Admins hold it already. The API is
`PUT /api/access/messages` with `{"principal_type": "idp_group", "principal_id": "office",
"level": "everyone"}`, and `none` takes it back. See
[ADR 0082](docs/adr/0082-naming-people-takes-permission.md) and
[ADR 0083](docs/adr/0083-broadcasts-run-in-the-background.md).

### Groups

A group at **/admin/groups** collects users, other groups, and the groups your identity provider
names in `auth.groups-claim`. Pick members from a searchable list. You type only someone who has not
signed in yet, or a provider group nobody has brought in, under **Someone not listed**. Editors
create and change groups, and everyone can see them. Groups nest, but a group can never contain
itself. Permissions on individual records are granted to groups as well as to users. Teamster
records every membership change in the [audit trail](#audit-trail) in the same transaction. If it
cannot record the change, the change does not happen. The API is `/api/groups`, `/api/groups/{id}`
and `/api/groups/{id}/members` with `{"type": "user|group|idp_group", "id": "…"}`. Groups are not
part of a configuration bundle. See [ADR 0074](docs/adr/0074-local-groups-and-provider-groups.md).

### Users

Everyone who signs in is listed at **/admin/users** (admins only), with the roles and groups their
provider sent at their last sign-in. **Disable** ends that user's sessions at once. Teamster then
refuses their next sign-in until an admin enables them again. The local login cannot be disabled,
because it is the way back in, and nobody can disable themselves. The API is `GET /api/users?q=…`,
and `POST` or `DELETE /api/users/disabled` with `{"subject": "…"}`. Both changes are recorded in the
[audit trail](#audit-trail). See [ADR 0072](docs/adr/0072-remember-who-signed-in.md).

### Limiting a role to Teams and channels

An admin can narrow where a role may deliver on **Channel scopes** (`/admin/permissions`). Pick a
role. Then tick Teams and channels in a collapsible tree, with one toggle at the top for all of
them. Ticking a Team grants its channels, including ones added later; ticking channels individually
grants only those. Saving replaces what that role had, in one transaction.

`/api/grants` still works for scripts, and `PUT /api/grants/role` is what the page posts. A grant
names a role and a Team, optionally one channel of it:

| Grant | Reaches |
| --- | --- |
| `editor` → team `platform` | every channel of that Team |
| `editor` → team `platform`, channel `alerts` | that channel only |

**A role with no grant reaches everything.** Narrowing starts the moment a grant names that role.
From then on, the role reaches what its grants name and nothing else. An installation that has never
added a grant behaves exactly as it did before they existed.

Roles map 1:1 from the provider. "The payments editors" is therefore a role there and a grant here,
with no separate notion of a group. Admins are never limited. Grants apply to what a session can
**see** as well as where it can deliver. The Team and channel pickers offer only what is granted,
and a destination outside them is absent from the lists and the API. Teamster refuses a write that
names a channel the picker did not offer, with a `403`. Hiding a control is a courtesy, and the
check is the control. Teamster refuses to point a route at a destination outside the grants in the
same way, because a route is how an alert actually reaches a channel.

`auth.default-role` is what someone gets when the claim names none of those three. If you set it to
`viewer`, everyone the provider authenticates can read the configuration. If you leave it empty,
they sign in with no access and see a page that tells them to ask an administrator for a role. Roles
of your own ride along beside the default either way. Holding `auditor` does not count as holding a
Teamster role. The local credentials administer, because they are the way back in when the provider
is wrong.

Teamster decides a role at sign-in, and the role travels with the session. A change at the provider
therefore applies the next time that person signs in. The header names who is signed in and their
Teamster role, so a missing control has a visible reason. **User info** in the menu under the name
lists everything the provider sent: every role, including ones of your own, the granted scopes, the
groups named by `auth.groups-claim` (default `groups`), and the token each was found in. The admin
UI hides the controls that a role cannot use and says why. The server refuses the request either
way. A refusal is a `403` naming the role and the resource.

The rules are three policies in [`internal/authz/policies.cedar`](internal/authz/policies.cedar),
evaluated in-process by [Cedar](https://www.cedarpolicy.com/). See [ADR
0012](docs/adr/0012-role-based-authorization.md).

## Routing visualization

`/admin/routing` draws the path an alert takes. The path runs from the webhook through the routes,
with child routes in a column to the right of their parents, to the channels they deliver to. The
page also answers "which routes match?". Paste `key=value` labels. Then every route that delivers is
named and explained, its paths stay lit and the rest fades.

The graph fills the page. Links with the same parents share one track, as in a metro map. Every line
has the colour of the webhook its alerts come from. A line that carries alerts from several webhooks
runs as several strands side by side. Within a column, the page orders nodes so that as few lines
cross as possible, with the global default and default routes on top. A route's priority is on its
label. A line that skips a column runs in a row of its own there, so it never crosses a label. The
Alertmanager and universal webhooks feed every root route. The exception is a route whose selector
pins `teamster_source`. Only that webhook feeds it. The page draws each Teams V2 endpoint below them
with its own colour and a dotted line straight to its channel. That line is the fallback for an
endpoint whose route is missing. Routed messages enter through its linked route.

An icon tells what a node is: a chevron for a webhook, a double chevron for a Teams V2 endpoint, a
fork for a route, an arrow into a bar for a channel, a person for a chat. A dashed line between two
routes is a refinement. It ends in a bar when the child delivers *instead of* its parent. Hover a
node or a line to see what it is and does: a route's selector, priority and the template it renders
with, marked when inherited. Click a node to draw only what leads to it and what it leads to. To see
everything again, click the background, press Esc or use **Show the whole graph**. The label probe
and the legend float over the graph. Drag them by their title, fold them, or hide them and bring
them back from the buttons at the top left. The info button explains the picture.

The **Templates** tab pairs templates with the routes that use them and the webhooks they are the
default of; a template with nothing beside it is unused. A route pointing at a deleted destination
or a deleted person shows up as a missing node and does not disappear.

## Backup and migration

The configuration (templates, destinations, routes and permission grants) moves as one JSON bundle.
It carries **no credentials**, and no runtime state. Webhook access tokens are credentials too, so
issue new ones where the bundle lands. The bundle can therefore live in a repository beside the rest
of a deployment's configuration.

Groups and record permissions are **not** carried either: they name people of one tenant. Records
a bundle creates are owned by the admins until someone shares them.

Linked people are **not** carried: a link binds one person to one conversation in one tenant, so it
would mean nothing where the bundle lands. Teamster refuses a bundle whose route names a person on
import. Otherwise it would import a route that looks like it delivers there and never does. Clear
the route's person before exporting.

```bash
teamster export -o teamster.json          # reads the database directly, server or no server
teamster import teamster.json             # merge: upsert what the bundle carries
teamster import teamster.json --mode replace --dry-run
```

`merge` leaves anything the bundle does not mention alone. `replace` makes the installation match
the bundle. Both validate the whole bundle first and apply it in one transaction, so a bundle that
will not apply changes nothing. `--dry-run` reports the diff by running the import and rolling it
back. The preview is therefore of the real thing.

The same over HTTP, for an admin session:

```bash
curl -u admin:pw http://localhost:8080/api/config/export > teamster.json
curl -u admin:pw -X POST --data-binary @teamster.json   'http://localhost:8080/api/config/import?mode=replace&dry-run=true'
```

Ids are preserved, so re-importing a bundle where it came from is a no-op. Team and channel ids
belong to one tenant, though. A bundle carried to another imports cleanly and then delivers nowhere.
The bundle therefore carries the Team and channel names beside the ids. The HTTP import names the
destinations this tenant cannot resolve. See [ADR 0013](docs/adr/0013-configuration-transfer.md).

## MCP tokens

Teamster serves an MCP endpoint at `/mcp` for AI assistants. It is off by default, and so is
everything about it:

```yaml
mcp:
  enabled: false   # serve /mcp and let users mint MCP tokens at /admin/tokens
  read-only: false # refuse every tool that writes, whoever the user is
```

With `mcp.enabled` on, every signed-in user, a viewer included, finds an MCP section on
**/admin/tokens**. Name a token, choose **read only** or **read and write**, and copy it at once. It
starts with `tmcp_`. Teamster shows it once and stores only a digest. Names are unique per user. You
see and revoke your own tokens; webhook admins and admins see and revoke everyone's.

An MCP token acts as the person who minted it, as they are now, and never further. It stops working
when they are disabled, and **read** cannot write whatever they can do. It does not open the
webhooks or `/api`. Minting and revoking are in the audit trail ([ADR
0106](docs/adr/0106-mcp-tokens-answer-to-their-creator.md)).

### Connecting an assistant

Point the client at `/mcp` on the admin UI's host, with the token as a bearer credential. If the
webhooks have a hostname of their own (`server.webhook-url`), that host does not serve `/mcp`. The
tokens page shows the right URL. For Claude Code:

```bash
claude mcp add --transport http teamster https://teamster.example.com/mcp \
  --header "Authorization: Bearer <token>"
```

Every call runs through the admin API as the token's creator. Roles, grants and the audit trail
therefore apply as in the UI. Audit events carry `via` = `mcp`. The tools:

- Read: `list_templates`, `get_template`, `list_destinations`, `get_destination`, `list_routes`,
  `get_route`, `preview_template`, `match_route`, `list_teams`, `list_channels`, and
  `list_sampled_labels` when sampling is on and the user may edit templates or routes.
- Write, offered only to a **write** token while `mcp.read-only` is off: `create_template`,
  `update_template`, `delete_template`, `create_destination`, `update_destination`,
  `delete_destination`, `create_route`, `update_route`, `delete_route`.

`mcp.read-only: true` withdraws every write tool for the whole deployment. The endpoint also refuses
a write if a client calls one. Label values and other users' text reach the assistant. Prefer a
**read** token unless the assistant must change things ([ADR
0107](docs/adr/0107-mcp-endpoint-over-the-admin-api.md)).

### Installing the Claude Code plugin

This repository is a Claude Code plugin marketplace. The plugin `teamster` adds the MCP server and
the skill `teamster-routing`. The skill walks an assistant through routing alerts. It reads the
sampled labels, dry-runs with `match_route`, picks a destination, previews the template, writes the
route and confirms ([ADR 0108](docs/adr/0108-claude-code-plugin-marketplace.md)):

```text
/plugin marketplace add pflege-de-labs/teamster
/plugin install teamster@teamster
```

Claude Code asks for the **Teamster URL**, the admin UI's base URL without `/mcp`, and the **MCP
token** minted at `/admin/tokens`. Claude Code keeps the token in its secure credential storage.

## Audit trail

Auditing is off until you configure it. With it on, Teamster records every change to the
configuration: templates, destinations, routes, webhook endpoints, access tokens, MCP tokens,
grants, the default template and destination, linked chats, and install runs someone asked for. An
event says who made the change, how they signed in (`session`, `basic`, `token`, `mcp` or `cli`),
the request id, and the record before and after. Events never include credentials.

Admins read the trail at **/admin/audit**, or with `GET /api/audit`. Both filter by `actor`,
`action`, `type` and `id`, and `since`/`until` filter by time (RFC 3339). Results are newest first.
To get the next page of API results, pass the `next` value back as `cursor` and `at`.

The simplest setup keeps the trail in the database:

```yaml
audit:
  database: true
```

Everything else is optional; the values shown are the defaults:

```yaml
audit:
  database: true            # the trail /admin/audit lists
  retention-age: "2160h"    # forget events older than 90 days; 0 keeps them regardless of age
  retention-count: 100000   # keep at most this many events; 0 is no limit
  prune-interval: "1h"
  file: ""                  # also append JSON lines to a file; "-" is stdout
  queue-size: 1024          # events waiting per sink (file, nats) before new ones are dropped
  nats:
    url: ""                         # publish to NATS JetStream, e.g. nats://nats:4222; empty is off
    subject-prefix: "teamster.audit"
    stream: "TEAMSTER_AUDIT"
    create-stream: false            # create or update the stream at start
    creds-file: ""                  # JWT and NKey seed, if the server wants them
    backfill: false                 # publish from the database trail, catching up after outages
    backfill-interval: "2s"
    backfill-settle: "5s"
```

Both retention limits apply, whichever is reached first. A sink such as the file or NATS receives
the events that Teamster records while the sink is configured. If you turn one on later, Teamster
does not send it older events from the database.

With `audit.nats.url` set, each event is also published to JetStream. The subject is
`<subject-prefix>.<resource type>.<action>`, for example `teamster.audit.Route.route.delete`. The
event id is the `Nats-Msg-Id`, so the stream drops a retried duplicate. Subscribe to
`teamster.audit.>` for everything, or to `teamster.audit.*.route.>` for route changes. A NATS server
that is down does not stop Teamster. Events wait in the queue, and Teamster counts them when it
drops them. Put a URL that carries credentials in `TEAMSTER_AUDIT_NATS_URL` and not in the file. See
[ADR 0071](docs/adr/0071-publish-audit-events-to-nats-jetstream.md). On Kubernetes, the Helm chart
can declare the stream and its consumers as NACK resources. See [the audit stream with
NACK](charts/teamster/README.md#the-audit-stream-with-nack).

With `audit.nats.backfill: true` the database trail is the buffer for NATS. This needs
`audit.database`. Teamster publishes events from the trail in order and keeps the position in the
database. If NATS is unreachable, Teamster catches up once it is back, including after a restart.
The running server publishes changes made by `teamster import`. Turning backfill on starts from the
newest event, so Teamster does not send history. An outage longer than the database retention loses
what retention pruned meanwhile. Size `retention-age` and `retention-count` for the longest outage
you want to ride out. See [ADR 0078](docs/adr/0078-the-trail-buffers-the-nats-export.md).

A failed audit write never fails the change. Teamster logs it and counts it in
`teamster.audit.failed`. It counts events dropped from a full queue in `teamster.audit.dropped`.
`teamster import` records its changes too. See [ADR
0070](docs/adr/0070-audit-configuration-changes-at-the-store.md).

## Logging

Teamster logs to stderr. `log.level` picks the lowest level written: `debug`, `info` (the default),
`warn` or `error`. `log.format` is `text` for reading or `json` for a log pipeline.

```yaml
log:
  level: info
  format: json
```

Every request gets an id, sent back as `X-Request-ID` and logged as `request_id` on every line of
that request. Teamster logs a failure on its own side, such as the store, Microsoft Graph or the Bot
Framework, with its cause. The client gets only the status and that id. A `5xx` from the API or a
webhook is `{"error": "internal server error", "request_id": "…"}`, and a page shows "Something went
wrong. Reference: …". Search the log for the id to find the cause. A `4xx` still says what to fix.
Teamster logs refused webhook and bot requests as warnings with the reason. Debug adds every client
error and every accepted bot activity.

## Metrics

Metrics are off by default. If you turn them on, the service exports what it is doing. It exports
over OTLP, to a Prometheus scrape, or both:

```yaml
metrics:
  enabled: true
  addr: "127.0.0.1:9090"     # its own listener, unauthenticated, loopback by default
  path: "/metrics"
  prometheus: true
  otlp-endpoint: ""          # host:port for grpc, a URL host for http; empty runs no OTLP
  otlp-protocol: "http"
  otlp-interval: "60s"
```

| Metric | Says |
| --- | --- |
| `http.server.request.duration` | how long this service took to answer, by route and status |
| `http.client.request.duration` | how long Microsoft Graph and the Bot Connector took, by host and status |
| `teamster.deliveries` | messages delivered, by route and outcome — posted, updated, failed, blocked, `app_missing` |
| `teamster.webhook.receipts` | events received, by source and state, including refused tokens |
| `teamster.render.failures` | events that never became a message, by template and stage |
| `teamster.active_events` | cards currently tracked, one per open event per channel |
| `teamster.destinations.without_app` | destinations in a team the bot's Teams app is not known to be installed in |
| `teamster.app.installs` | people the installer handled, by outcome — installed, already, failed, ineligible |
| `teamster.directory.lookups` | addresses resolved to a person, by where the answer came from |
| `teamster.directory.runs` | install runs for the tenant, by kind and outcome |
| `teamster.directory.users` | people in the directory, by install state |
| `teamster.throttled` | calls Graph or the Bot Connector refused with `429` or `503`, by `api` |
| `teamster.pacing.wait` | seconds a Bot Connector call waited for its turn ([Pacing](#pacing)) |

`app_missing` is a channel post that the Bot Connector refused. This almost always means the Teams
app is not installed in that team. Like `blocked`, it lasts until somebody acts. Alert on it and on
`teamster.destinations.without_app`.

Both gauges count rows in the database when Teamster collects them. The listener takes no
credentials, so Teamster caches the answer for a second. Scraping in a loop is therefore not
querying in a loop.

Go runtime metrics come with them. They use OpenTelemetry's names (`go_memory_used_bytes`) and not
the `go_memstats_*` names that an older dashboard can expect.

The listener is separate from the one serving the admin UI, is not authenticated, and defaults to
loopback. The attributes name routes, templates and channels. Route it to your collector
deliberately.

### Native histograms, and the scrape that silently loses them

The Prometheus exporter emits **native** histograms. Prometheus has to negotiate protobuf to receive
them:

```bash
prometheus --enable-feature=native-histograms
```

Without that flag the scrape does not fail. It degrades. A native histogram has no classic buckets,
so the text exposition carries only the synthetic `+Inf` bucket, the sum and the count. Rates and
averages keep working. Every `histogram_quantile` returns `NaN`, and the dashboard renders while
saying nothing. This alert fires exactly when that has happened:

```promql
count without(le) (http_server_request_duration_seconds_bucket) == 1
```

To check by hand, compare the two shapes:

```bash
curl -s localhost:9090/metrics | grep -c '_bucket'
curl -s -H 'Accept: application/vnd.google.protobuf;proto=io.prometheus.client.MetricFamily;encoding=delimited'   localhost:9090/metrics | wc -c
```

## Container

```bash
make image                       # builds teamster:<short-sha>, the binary reporting git describe
```

CI publishes images to `ghcr.io/pflege-de-labs/teamster`:

| Tag | Points at |
| --- | --- |
| `latest` | the newest stable release |
| `1.2.3`, `1.2`, `1` | that release |
| `<short-sha>` | the build of that commit, never moves |
| `main` | the newest build of `main` |
| `pr-<n>` | the newest build of that pull request |

A release rebuilds from its tag. The release tags therefore share one digest of their own, and the
binary inside reports the version. CI still tags an image with the short commit sha, but the binary
inside reports `git describe --tags --always --match 'v[0-9]*'`, such as `v0.10.0-3-gabc1234`. That
is the last release, how many commits past it, and the commit. Use a `<short-sha>` tag to deploy an
exact CI build.

Trivy scans every `main` build and every release. Teamster reports the scan and the image's SBOMs to
SecObserve. It does not report pull requests. A failed upload is a warning, not a failed build.
SecObserve tracks a release as its own branch, named after the tag. Its findings therefore stay
attributed to that release and do not blur into `main`'s ongoing history. See [ADR
0024](docs/adr/0024-trivy-image-scanning.md).

### Verifying a release

Images are signed keylessly with cosign, so there is no public key to distribute. The signing
identity is the shared release workflow in
[pflege-de-labs/github-workflows](https://github.com/pflege-de-labs/github-workflows), and the
certificate names teamster as the repository that ran it. Check both:

```bash
cosign verify \
  --certificate-identity-regexp '^https://github\.com/pflege-de-labs/github-workflows/\.github/workflows/image-release\.yml@' \
  --certificate-github-workflow-repository pflege-de-labs/teamster \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  ghcr.io/pflege-de-labs/teamster:1.2.3
```

Teamster's own workflow signed releases up to and including 0.13.0. Verify those with
`--certificate-identity-regexp '^https://github.com/pflege-de-labs/teamster/'` and without the
repository flag. Builds of `main` are signed too, by `image-build.yml`.

The image carries an SPDX SBOM and SLSA provenance as attestations:

```bash
docker buildx imagetools inspect ghcr.io/pflege-de-labs/teamster:1.2.3 --format '{{ json .SBOM }}'
docker buildx imagetools inspect ghcr.io/pflege-de-labs/teamster:1.2.3 --format '{{ json .Provenance }}'
```

Release binaries come with an SPDX SBOM each and a signed `checksums.txt`, which covers the
binaries and their SBOMs:

```bash
cosign verify-blob \
  --bundle checksums.txt.bundle \
  --certificate-identity-regexp '^https://github\.com/pflege-de-labs/github-workflows/\.github/workflows/go-binaries\.yml@' \
  --certificate-github-workflow-repository pflege-de-labs/teamster \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt
sha256sum -c checksums.txt
```

Run it with the configuration mounted at the system-wide XDG location the binary searches, and
the database on a volume:

```bash
docker run --rm -p 8080:8080 --read-only \
  -v "$PWD/config.yaml:/etc/xdg/teamster/config.yaml:ro" \
  -v teamster-data:/data \
  teamster:latest
```

`server.external-url` is the address people reach the admin UI at, for example
`https://teamster.example.com`. Messages sent without a template link there. It must be an absolute
`http` or `https` URL.

`server.webhook-url` is the address senders reach the webhooks at. The Teams V2 webhook URLs and the
Alertmanager snippet that the admin UI hands out start with it. If you leave it empty, they use the
host the admin UI is read on. That is wrong when the admin UI has a hostname of its own that senders
cannot reach. It must be an absolute `http` or `https` URL.

`server.read-timeout`, `server.write-timeout` and `server.idle-timeout` bound connections. If you
raise `graph.timeout-sec`, raise the write timeout past it. Otherwise Teamster cuts off a handler
that waits on Microsoft Graph first.

### Probes

| Path | Answers |
| --- | --- |
| `GET /healthz` | the process is running |
| `GET /readyz` | it can serve: not shutting down, and the database answers |

Both are unauthenticated, because a probe carries no credentials. Both answer `HEAD` as well as
`GET`. Liveness deliberately ignores the database. Restarting the process does not bring a database
back. It only turns an outage into a crash loop. Readiness deliberately ignores Microsoft Graph,
which is somebody else's service. If Graph is unreachable and readiness took the instance out of
rotation, the admin UI would close exactly when an operator wants to see why delivery is failing.

Readiness starts failing as soon as a shutdown begins. A rolling update therefore stops traffic
arriving before the process stops accepting it.

```yaml
livenessProbe:
  httpGet: { path: /healthz, port: http }
readinessProbe:
  httpGet: { path: /readyz, port: http }
```

`--read-only` works because `/data` is the only path the service writes. See
[SECURITY.md](SECURITY.md) for the rest of the deployment expectations.

`make image-run` does exactly that. Settings can also come from `TEAMSTER_*` variables instead of a
mounted file. A mounted file wins over them.

The image runs as uid 65532 with no shell or package manager, so there is nothing to exec into;
diagnose through the container logs. `/data` is the only writable path, and
`TEAMSTER_DATABASE_PATH` already points the database at it.

## Kubernetes

The [Helm chart](charts/teamster) deploys the image, published as an OCI artifact:

```bash
helm install teamster oci://ghcr.io/pflege-de-labs/charts/teamster \
  --namespace monitoring --create-namespace \
  --set credentials.webhookToken=... \
  --set credentials.adminPassword=... \
  --set credentials.graphClientSecret=... \
  --set config.settings.graph.tenant-id=... \
  --set config.settings.graph.client-id=...
```

The chart runs a single-replica StatefulSet with the SQLite file on its own volume. It mounts the
config as a Secret at `/etc/xdg/teamster/config.yaml`. It injects the credentials as `TEAMSTER_*`
variables from a second secret. `credentials.existingSecret` points at one that the cluster manages
instead. `ingress.enabled` and `httpRoute.enabled` publish the service through an Ingress or a
Gateway API HTTPRoute. `extraObjects` carries arbitrary resources alongside the release.

With SQLite there is no multi-replica mode, because teamster keeps its state in SQLite, which takes
a single writer. See the [chart README](charts/teamster/README.md) for the full set of values.
Metrics there are a values key and an optional ServiceMonitor. The chart publishes the port and
refuses a loopback address. For more than one replica, point it at a Postgres:

```bash
helm upgrade teamster oci://ghcr.io/pflege-de-labs/charts/teamster \
  --reuse-values \
  --set database.driver=postgres \
  --set database.postgres.host=teamster-pg-rw \
  --set database.postgres.passwordFrom.secretName=teamster-pg-app \
  --set replicaCount=3
```

The chart deploys no Postgres of its own. A single-pod database bundled into the release would be
less available than the StatefulSet it replaced. The chart reads the secret that your Postgres
operator or cloud provider already made. See the [chart README](charts/teamster/README.md) for the
full set of values.

## Development

```bash
make hooks          # install the git hooks, once per clone
make generate       # regenerate the queries, the templ components and the stylesheet
make icons          # copy the favicon set the binary serves from images/
make vendor         # verify the browser libraries under web/vendor against manifest.json
make vendor-record  # re-record a checksum after bumping a version in manifest.json
make test           # go test ./...
make test-js        # the browser scripts' layout logic, with Node's built-in test runner
make coverage       # coverage report, fails below 75%
make coverage-html  # writes coverage.html
make lint           # golangci-lint
make build          # builds bin/teamster
make db-up test-postgres  # the store suite against Postgres in a container
make nats-up test-nats    # the audit sink against NATS JetStream in a container
```

Contributions must meet the definition of done in [AGENTS.md](AGENTS.md): 75% coverage, clean
lint, and current documentation.

The hooks format Go with the same settings CI checks, lint Markdown, and reject commit messages
that are not [Conventional Commits](https://www.conventionalcommits.org). They need
[pre-commit](https://pre-commit.com) on your PATH.

You configure destinations by picking a Team and a channel by name once Microsoft Graph answers. The
fields fall back to accepting ids typed by hand. Listing requires the `Team.ReadBasic.All` and
`Channel.ReadBasic.All` application permissions with tenant admin consent. See [Microsoft Graph
permissions](#microsoft-graph-permissions).

The template form has a card palette and a preview. The palette inserts the elements our own
templates use at the cursor. These are text, facts, columns, a link action, all labels and a
conditional block. **Start from an example** replaces the card with a complete one to edit down. The
preview sits in a column beside the editor on a wide screen and below it on a narrow one. It renders
on the server against a sample event, and the browser draws the result, as you type or on demand.
You can therefore check a template before any event arrives. The sample list shows the samples of
the webhooks that the template is ticked for:

- Alertmanager: an alert firing, the same alert resolved and a group of alerts.
- Universal: a disk alert open and closed, a maintenance notice and a password reminder to one
  person.
- Teams V2: a build failure and an Adaptive Card with long facts.

Every sample renders with the same `.Recipient`. A template that greets its reader therefore shows
what they would read.

The preview switches between **Rendered**, **Channel JSON** and **Chat JSON**. The two JSON views
are the exact bodies that the bot sends to the Bot Connector for a channel post and for a personal
chat, apart from the tenant and channel IDs, which are placeholders. They show what a channel post
does to a template. A card takes the title and text into itself, and the title becomes the
activity's `summary`.

The fragments are defined in `internal/cards`. A test renders them against a sample event and an
empty one, so the palette cannot offer something that the renderer rejects. They also show the
quoting idiom worth copying. Write `{{ toJSON .Event.Title }}` with no surrounding quotes, not
`"{{ .Event.Title }}"`. `toJSON` adds the quotes and escapes what is inside them. An event
containing a quotation mark then produces a card and not broken JSON.

The renderer, and the CodeMirror modules behind the editors, are vendored in
`internal/httpserver/web/vendor`. The `manifest.json` in that directory pins them by version and
checksum. `make vendor` refreshes them, and `make vendor-record` re-records a checksum after a
version bump. See the README there.

The favicon set is generated from a logo with `scripts/make-favicons.sh` into
`images/favicons/<logo>/`, and the binary serves copies of it under `internal/httpserver/web/`,
because `go:embed` reads only from its own package directory. `make icons` refreshes those copies
from `images/favicons/logo-teamster-1`. The admin UI wears logo 1, and the README header logo 2. A
test fails when the two drift apart. That is how they came to be a release behind in the first
place.

The admin UI is rendered from [templ](https://github.com/a-h/templ) components in
`internal/httpserver/views`, styled with Tailwind. Every generator runs through `make generate` and
its output is committed. Building or testing the service therefore needs none of them. Only changing
the thing they generate does. The same is true of the store: the SQL in
`internal/store/queries/sqlite` is the source, and sqlc generates the Go that runs it. `make tools`
fetches the pinned Tailwind and sqlc binaries; templ comes from `go.mod`. `air` runs the generators
before each rebuild, so editing a `.templ` file reloads the running server.

Renovate keeps dependencies current. It groups Go and Actions updates and merges the routine ones
itself once CI and branch protection allow it.

## Language

The admin UI reads its text from catalogs and not from the components. It ships English and German.
A browser's `Accept-Language` picks between them. `ui.language` says what to use when the header
names neither.

The flags in the user menu, or the picker in the header of the login page, change it for whoever is
looking. A cookie remembers the choice. **Browser default** (the globe) puts it back to
`Accept-Language`.

`ui.locale-dir` points at a directory of JSON files named for their language, such as `de.json` or
`pt-BR.json`. Their entries override the built-in text, entry by entry. Use this to retune wording,
or add a language, without waiting for a release:

```json
{ "nav.routing": "Wegefindung" }
```

A key that no catalog carries renders as the key itself. That is a visible fault and not an empty
space. Webhook responses, API errors and log lines are deliberately not translated. Machines read
them, and so does whoever is reading a log at three in the morning.

## Time zone

Times in the admin UI carry their zone, and are in UTC unless you pick otherwise. **Browser time**
in the user menu switches to your browser's zone, and **UTC** switches back. A cookie remembers the
choice, like the language. It needs JavaScript to read the browser's zone. Without JavaScript, times
stay in UTC. API responses and logs are always in UTC ([ADR
0067](docs/adr/0067-times-in-the-admin-ui-follow-a-chosen-zone.md)).

## Documentation

- [User documentation](https://pflege-de-labs.github.io/teamster/), per release
- [Changelog](CHANGELOG.md)
- [Architecture](docs/architecture.md)
- [Helm chart](charts/teamster/README.md) and its [changelog](charts/teamster/CHANGELOG.md)
- [Configuring Keycloak for the admin login](docs/keycloak.md)
- [Entra permissions and how to minimise them](docs/permissions.md)
- [Roadmap](docs/roadmap.md)
- [Architecture Decision Records](docs/adr/)
- [Contribution rules and definition of done](AGENTS.md)
- [Security policy](SECURITY.md)

## License

[Apache License 2.0](LICENSE).

Gopher image adapted from the original Go gopher by
[Renée French](https://reneefrench.blogspot.com/), licensed under
[CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).

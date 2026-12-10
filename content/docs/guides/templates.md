---
title: Write templates
weight: 16
---

Write a template that turns an event into a Teams message. Choose which webhook's events it handles.
Set the default that each webhook falls back to.

Templates live under **Configuration → Templates** (`/admin/templates`). The page lists each
template. Open one to see its page with a summary, its source, **Used by** (the routes, webhooks and
defaults that use it) and the rendered preview. Every field a template can read is listed in
[Template data](../../reference/template-data/).

## Write a template

{{% steps %}}

### Start from a preset

Press **New template** and pick one under **Start from a preset**. It fills the name, title, text,
card and webhooks in one go, which is quicker than starting empty.

Two further presets for Teams V2 payloads are offered here but never stored as defaults. They lay
out a sender's card differently. See [Fix a card that Teams renders
badly](../teams-v2-webhook/#fix-a-card-that-teams-renders-badly).

### Fill in the parts

A template has three optional parts and needs at least one:

| Part | What it is | Where it shows |
| --- | --- | --- |
| Title | A Go template rendering to one line of plain text | The Teams activity feed preview |
| Message text | A Go template rendering to Markdown | The message body |
| Adaptive Card JSON | An Adaptive Card, as a Go template | Below the text |

Write a title when the message is only a card. Otherwise the feed previews it as `Card`. Without a
title, Teamster falls back to the `summary` annotation or attribute. For an Alertmanager group, it
uses the common `summary` annotation, then `alertname`, then `Update`. A channel post with a card
also shows the title at the top of the card.

A minimal message text for an Alertmanager group of one alert:

```gotemplate
**{{ .Event.Alertmanager.Annotations.summary }}** is {{ .Event.State }}

{{ default .Event.Alertmanager.Annotations.description "No description." }}
```

### Choose the webhooks it handles

Tick **Alertmanager**, **Universal webhook** or **Teams V2 webhook** for the payloads the template
is written for, or leave all unticked for any.

* A Teams V2 endpoint offers only templates that handle Teams V2 payloads.
* A route whose selector pins `teamster_source` offers only templates for that webhook.
* If an event reaches a template that was not written for its webhook, the event gets the default
  template of its webhook instead. If there is none, it gets the built-in message. Teamster logs a
  warning.

### Preview it

A template's page shows the rendered preview against a sample event. Press **Edit** to change the
template: the page switches to the editor without reloading, with the presets, the card palette and
a live preview. **Cancel** goes back to the page. If a save fails, the editor keeps what you typed.
**Delete** is on the template's page.

The preview renders the template against a sample payload for each webhook. It can show the JSON
that the bot sends for a channel post and for a chat. Every sample is rendered for the same sample
person, so a template that greets its reader shows what the reader sees.

The sample list offers only the samples of the webhooks the template is ticked for, and all of them
when none is ticked. Choosing a preset ticks its webhook and switches to one of its samples. The
samples are:

* Alertmanager: **Alertmanager: alert firing**, **Alertmanager: alert resolved** and
  **Alertmanager: several alerts in one notification**.
* Universal: **Universal: disk almost full, open**, **Universal: disk almost full, closed**,
  **Universal: maintenance notice (one-off)** and **Universal: password reminder to one person**.
  The last sample is a one-off message to one recipient with the attributes `expires_at` and
  `reset_url`.
* Teams V2: **Teams V2: build failed** and **Teams V2: card with long facts**.

### Attach it

Pick the template on a route, the global default route, or a Teams V2 endpoint. See
[How routing works](../../concepts/routing/).

{{% /steps %}}

## Read webhook-specific fields safely

Fields only one webhook knows live in its extension: `.Event.Alertmanager` or `.Event.Universal`.
The extension is nil for every other webhook, and reaching into a nil one fails to render.

A template that handles one webhook can read its extension directly:

```gotemplate
{{ .Event.Alertmanager.Annotations.summary }}
```

A template for any webhook wraps it in `with`:

```gotemplate
{{ with .Event.Alertmanager }}{{ .Annotations.summary }}{{ end }}
{{ with .Event.Universal }}{{ .Attributes.summary }}{{ end }}
```

A label key that cannot follow a dot needs `index`:

```gotemplate
{{ index .Event.Labels "app.kubernetes.io/name" }}
```

Use `default` for a key that an event does not always set, and `toJSON` to embed a structure in a
card. To take a value apart (split lines, match a pattern, strip a prefix), use the [sprig
functions](../../reference/template-data/#functions).

## List the alerts of a group

Alertmanager sends a group of alerts as one notification, and Teamster posts one card for it. The
alerts are in `.Event.Alertmanager.Alerts`, each with `Status`, `Labels`, `Annotations`,
`StartsAt`, `EndsAt`, `GeneratorURL` and `Fingerprint`. `.Event.Labels` and
`.Event.Alertmanager.CommonAnnotations` hold what all of them share.

The flat `.Event.Alertmanager.Annotations`, `StartsAt`, `EndsAt` and `GeneratorURL` are a shortcut
for a group of one alert, and empty for a larger group. Count the alerts with `len` to handle both:

```gotemplate
{{ if eq (len .Event.Alertmanager.Alerts) 1 }}
  {{ .Event.Alertmanager.Annotations.summary }}
{{ else }}
  {{ range .Event.Alertmanager.Alerts }}{{ .Labels.alertname }} ({{ .Status }}): {{ .Annotations.summary }}
  {{ end }}
{{ end }}
```

In a card, the **Alert list** snippet in the editor's palette inserts a `FactSet` with one fact
per alert. The Alertmanager preset lists a larger group's alerts the same way and counts them in
the title.

{{< callout type="warning" >}}
A preset only seeds a new installation. An installation seeded by 0.11.0 or earlier keeps its old
**Alertmanager (default)** template. That template shows a group without its alerts and with the
shared `alertname` as its title. To update it, open the template, pick **Alertmanager alert** under
**Start from a preset**, confirm, and save. This replaces the title, text and card, so copy any
changes of your own first.
{{< /callout >}}

## Know what the text may contain

Message text is Markdown. Teamster renders it to HTML and sanitizes it:

* `p`, `br`, `b`, `strong`, `i`, `em`, `u`, `s`, `code`, `pre`, `blockquote`, `ul`, `ol`, `li`,
  `h1` to `h3` and `a` survive.
* `script`, `style` and similar elements are dropped with their contents. Anything else is unwrapped
  to its text.
* A link keeps its `href` only for `http`, `https` and `mailto`. Every other attribute is dropped.

Raw HTML passes through the Markdown parser, so a template written as HTML keeps working. A Team
channel receives the sanitized HTML. A person's chat receives Markdown emitted from that sanitized
HTML.

A card body that renders to nothing sends no card rather than failing, so
`{{ if .Event.Card }}…{{ end }}` is safe for a payload without a card.

{{< callout type="warning" >}}
Annotations and attributes come from whoever can post to the webhook. Sanitizing removes scripts
and images, but not links whose text and target differ. See
[What the tokens protect](../webhook-tokens/#what-the-tokens-protect).
{{< /callout >}}

## Set the default template per webhook

Each webhook has a default template, used when a route or Teams V2 endpoint names no template that
handles its events. Choose them under **Default template per webhook**, below the templates on the
Templates page, or through the API:

```bash
curl -u <admin-user>:<admin-password> -X PUT http://localhost:8080/api/templates/source-defaults \
  -d '{"templates": {"alertmanager": "<template id>", "universal": "<template id>", "teamsv2": ""}}'
```

An empty id is the built-in message. Only a template that handles the webhook can be its default.
`GET` on the same path returns the current choice.

On its first start, Teamster stores three presets and makes each the default of its webhook, unless
that webhook already has one:

| Preset | Renders |
| --- | --- |
| Alertmanager (default) | A state-coloured card: summary, severity, description, labels, start and end, or for a group of several alerts one line per alert, and links to the generator URL and a `runbook_url` annotation |
| Universal webhook (default) | The sender's own card or text when it sent one, otherwise a state-coloured card: summary, state, description, labels and the URL |
| Teams V2 webhook (default) | The payload's card, a MessageCard converted to one, or its text alone |

They are ordinary templates. You can edit them freely. Teamster does not recreate a deleted preset.

A template that a route or a Teams V2 webhook still uses cannot be deleted. Teamster names the
routes and webhooks instead, so you can choose another template there first. It only counts the ones
you cannot read. `DELETE /api/templates/{id}` answers `409 Conflict` with the same message.

The global default route has its own template, chosen on its row in the Routes panel or with
`PUT /api/routes/global-default` and `{"template_id": "…"}`. Without one it sends the built-in
message.

## Use editor completion

The template fields, a route's label selector and the label box on **/admin/routing** complete as
you type. Press `Ctrl-Space` to ask for completion anywhere.

* Inside `{{ … }}` they offer the template data, the functions and the actions (`if`, `range`,
  `end`, …).
* After a label map such as `.Event.Labels.`, or an attribute map such as
  `.Event.Universal.Attributes.`, they offer the keys recent events carried. A key that cannot
  follow a dot is inserted as `(index .Event.Labels "app.kubernetes.io/name")`.
* In the card they offer Adaptive Card element types, property names and enum values.
* A label selector offers label keys, then the recent values of the chosen key.

Without JavaScript the fields are plain text boxes.

The keys and values come from sampling every Alertmanager and universal event, whether or not a
route matches it. Attribute and annotation **values are never stored**, only their keys. Label
values are stored, so only a role that can edit templates or routes can read them, at
`GET /api/samples`.

Sampling is on by default. The values shown are the defaults:

```yaml
samples:
  enabled: true              # sample incoming events at all
  retention: "720h"          # forget a key or value not seen for this long
  max-values-per-key: 50     # keep only the most recently seen values of each label key
  max-value-length: 200      # do not sample a longer label value
  lru-size: 4096             # samples held in memory to coalesce writes
  flush-interval: "5m"       # write a sample already stored at most this often
```

Sampling never delays a delivery: a background writer drops samples when it falls behind, so the
counts are approximate. `enabled: false` (`TEAMSTER_SAMPLES_ENABLED=false`) stops sampling and
completion. Rows kept before stay in the `event_samples` table until deleted.

## Try templates against sample payloads

The repository's
[`samples/`](https://github.com/pflege-de-labs/teamster/tree/main/samples) directory has a payload
for each webhook and state. Post one with `curl` to see the template on a real message:

```bash
curl -H "Authorization: Bearer <token>" -H 'Content-Type: application/json' \
  --data @samples/alertmanager-firing.json http://localhost:8080/webhook/alertmanager
```

| Sample | Shows |
| --- | --- |
| `alertmanager-firing.json`, `alertmanager-resolved.json` | An Alertmanager alert opening and resolving |
| `alertmanager-group.json` | An Alertmanager group of two alerts, one firing and one resolved |
| `universal-open.json`, `universal-closed.json` | A tracked universal event |
| `universal-message.json` | A one-off universal message |
| `universal-direct-message.json` | Direct content, for a route with no template |
| `universal-password-expiry.json` | A message to the people it names |
| `teamsv2-card.json`, `teamsv2-text.json`, `teamsv2-messagecard.json` | The three Teams V2 shapes |
| `teamsv2-exception.json` | A Teams V2 card whose long facts Teams renders badly |

## Migrate templates from before 0.9.0

The migration that introduced events rewrote templates written against the old `.Alert` data.
`.Alert.Status` became `.Event.State`, and `.Alert.Fingerprint` became `.Event.Key`.
`.Alert.Annotations` and its siblings moved into `.Event.Alertmanager`, or into `.Event.Universal`
for a template that handles only the universal webhook. Templates you keep outside Teamster need the
same change. See [ADR
0056](https://github.com/pflege-de-labs/teamster/blob/main/docs/adr/0056-events-not-alerts.md).

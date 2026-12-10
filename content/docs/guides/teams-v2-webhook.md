---
title: Move a sender off a Teams Workflows webhook
weight: 15
---

Replace a Microsoft Teams "Workflows" (Power Automate) webhook URL with a Teamster one. Teamster
accepts the payloads that webhook accepts, so moving a sender means changing one URL.

The endpoint is `POST /teamsv2/{team}/{channel}/{token}`. There is no header: the URL is the
credential, as it was before.

## Move the sender

{{% steps %}}

### Create the destination

The channel the sender posts into must exist as a destination in Teamster. Create it under
**Configuration → Destinations** with **New destination** if it does not.

### Create the endpoint

Under **Configuration → Webhooks**, press **New webhook**, pick the destination and give the URL two
readable segments for the team and the channel. Segments are lower case letters, digits and hyphens,
up to 64 characters. They start and end with a letter or digit.

Saving opens the webhook's page, with the full URL, token included, in a banner. It is shown once.
Teamster stores only a digest of the token and cannot show it again, so copy it now. Reloading the
page shows the webhook without the token, and does not create a second one.

The URL starts with `server.webhook-url` when it is set, and otherwise with the scheme and host you
read the admin UI on. If the admin UI sits on its own hostname, set `server.webhook-url` to the
address senders reach. Otherwise the URL names a host that they cannot reach. A URL already handed
out with the wrong host needs correcting in the sender. The token stays the same.

### Point the sender at it

Replace the old Workflows URL in the sender's configuration with the new one, for example
`https://teamster.example/teamsv2/platform/alerts/<token>`. Keep it as secret as the old one.

### Test it

```bash
curl -H 'Content-Type: application/json' -d '{"text": "something broke on node-3"}' \
  https://teamster.example/teamsv2/platform/alerts/<token>
```

A `200` means the message was delivered. The body is the universal webhook's report, such as
`{"status":"ok"}`.

{{% /steps %}}

If the URL is lost or leaks, press **New token** on the endpoint's page. It replaces the token, and
the old URL stops working at once. The page shows the new URL once, as it did on creation.

## Change, share or delete an endpoint

Open the endpoint from the list under **Configuration → Webhooks**. Its page shows the URL path
without the token, the destination and the template, each linked to its page. It also links to the
route Teamster keeps for it.

* **Edit** turns the page into the form, in place. Changing the segments changes the URL path. The
  token stays. If saving fails, the form keeps what you typed.
* **Delete** removes the endpoint.
* The page also shows who the endpoint is shared with and lets you change it. See [Ownership and
  sharing](../../concepts/ownership/).

## What the sender may post

Teamster recognises the shape from the body:

{{< tabs >}}
{{< tab name="Adaptive Card" >}}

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

The card is forwarded to Teams byte for byte.

{{< /tab >}}
{{< tab name="Text" >}}

```json
{"text": "something broke on node-3"}
```

The text is sanitized against the same allowlist templates use.

{{< /tab >}}
{{< tab name="MessageCard" >}}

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

The legacy connector card is converted into one Adaptive Card. Two things are lost:

* Actions other than `OpenUri` (`HttpPOST`, `ActionCard`, `InvokeAddInCommand`) are dropped. Each
  needs the connector to call the sender back.
* `themeColor` becomes one of Adaptive Cards' container styles, by hue: red is `attention`, orange
  and yellow `warning`, green `good`, blue and purple `accent`, grey none.

{{< /tab >}}
{{< /tabs >}}

The samples
[`teamsv2-card.json`](https://github.com/pflege-de-labs/teamster/blob/main/samples/teamsv2-card.json),
[`teamsv2-text.json`](https://github.com/pflege-de-labs/teamster/blob/main/samples/teamsv2-text.json)
and
[`teamsv2-messagecard.json`](https://github.com/pflege-de-labs/teamster/blob/main/samples/teamsv2-messagecard.json)
are in the repository.

## Shape the message with a template

By default the payload is posted as it came, followed by a small card saying that no template is
defined. To shape it, pick a **Template** when you create or edit the endpoint. Only templates that
handle Teams V2 payloads are offered. See [Write templates](../templates/).

In such a template:

* `.Event.Title`, `.Event.Text` and `.Event.Card` hold the parsed message. `.Event.Text` is already
  HTML.
* `.Event.Source` is `teamsv2`. There is no `.Event.Alertmanager` or `.Event.Universal`.
* `.Payload` is the body as sent, for fields the parsed form flattens, such as
  `{{ .Payload.themeColor }}` or `{{ range .Payload.sections }}`.

The template preview has a **Teams V2 webhook** sample to try it against, and a **Teams V2 webhook
card with long facts** sample.

## Fix a card that Teams renders badly

Teams squeezes the title column of a FactSet to one letter per line when the values are long. You
cannot change the sender's card, but a template can take it apart with `cardParts` and lay the same
content out differently. Two presets do this:

| Preset | Sends |
| --- | --- |
| **Teams V2 webhook message as text** | The card's first text as the title, the other texts, the facts in a code block, and the links |
| **Teams V2 webhook card, facts stacked** | A card with each fact as a heading over its value |

{{% steps %}}

### Create the template

Press **New template** under **Configuration → Templates** and pick one of the presets under **Start
from a preset**. Check it in the preview against **Teams V2 webhook card with long facts**.

### Use it

Choose the template in the endpoint's form. Or choose it as the Teams V2 template under **Default
template per webhook**. That fixes every endpoint without a template of its own. See [Write
templates](../templates/#set-the-default-template-per-webhook).

{{% /steps %}}

The presets are never stored on their own: a new installation's Teams V2 default still passes the
card through. Only the card's texts, facts and `Action.OpenUrl` links survive. See
[`cardParts`](../../reference/template-data/#cardparts).

## Send the messages to more channels

Every endpoint has a route that sends its messages to the endpoint's own destination. Add routes
that select the same messages to deliver them somewhere else as well.

{{% steps %}}

### Find the endpoint's route

Open **Configuration → Routes**. The route named `webhook <team>/<channel>` is marked
**Managed by webhook `<team>/<channel>`**. Its selector is `teamster_source=teamsv2`,
`teamster_team=<team>` and `teamster_channel=<channel>`. The endpoint's page links to it as
**Route of this webhook**.

### Add a route

Create a route with a selector of the three labels, or with `teamster_source=teamsv2` and one of
the others to match several endpoints. Pick the destination and template. Both routes now deliver
the message.

To add a condition, make the route a child of the endpoint's route and add a label of its own to the
selector. To receive everything that the endpoint's route receives, leave the selector empty. A
child delivers as well as its parent. It cannot be greedy.

{{% /steps %}}

{{< callout type="info" >}}
A child of the endpoint's route always delivers as well as it, so the endpoint's own channel keeps
receiving its messages. The route has **Child routes deliver as well as this route, never instead of
it** ticked and locked. Teamster refuses to save a greedy child under it. A greedy child that
existed before this rule now delivers as well as the route, and saving it again is refused until you
clear greedy. The endpoint cannot be deleted while it has child routes. See
[Routing]({{< ref "/docs/concepts/routing" >}}).
{{< /callout >}}

If one delivery fails, the answer is `502`, and a sender that retries can duplicate the deliveries
that succeeded.

## What it does not do

* **No tracking.** The payloads carry no key and no state, so a message is never updated or closed.
  Use the [universal webhook](../universal-webhook/) for that.

## Check the answer

| Status | Means |
| --- | --- |
| `200` | Posted. |
| `400` | The body carries neither text nor a card. |
| `401` | Wrong token. |
| `404` | No endpoint is configured for that team and channel. |
| `413` | The body is over 128 KiB. |
| `502` | Teams or the database failed, or the endpoint's template did not render. |

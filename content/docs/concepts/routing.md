---
title: Routing
weight: 1
---

Routing decides, for each incoming event, where it is delivered and which template renders it.
It looks only at the event's labels.

## Label selectors

A route has a label selector: a set of `key: value` pairs, such as `{"severity": "critical"}`. A
selector matches an event when every key in it is present among the event's labels with exactly
the same value. Extra labels on the event do not matter.

* Matching is exact. There are no wildcards, regular expressions or negations.
* An empty selector matches every alert. A root route without a selector receives every alert from
  every webhook, alongside any other root that matches. The default route stays a fallback, so a
  selector-less root leaves it nothing to catch. See [Fallbacks](#fallbacks).

For an Alertmanager notification, the labels are its `commonLabels`: the labels that every alert in
the group shares. For a group of one alert, they are the labels of that alert. For a universal
event, they are its `labels` object.

### The `teamster_source` label

Before routing, Teamster sets the label `teamster_source` to the webhook the event arrived at:
`alertmanager` or `universal`. It overwrites any value the sender set. A route can therefore
select on the source, for example `{"teamster_source": "alertmanager"}`.

### The `teamster_receiver` label

An Alertmanager event gets the label `teamster_receiver`: the notification's `receiver` after the
last `/`, because the Prometheus Operator sends `<namespace>/<config>/<name>`. It overwrites any
value the sender set, and is absent when the notification has no receiver. Other webhooks never
carry it. A route can select on it to give each Alertmanager receiver its own channel. See
[Send each receiver to its own channel](../../guides/alertmanager/#send-each-receiver-to-its-own-channel).

### The `teamster_team` and `teamster_channel` labels

A Teams V2 message arrives with `teamster_source=teamsv2` and the two URL segments it was posted to
as `teamster_team` and `teamster_channel`. Only the URL sets them: Teamster removes all three from
a sender's labels on every other webhook.

Teams V2 messages are routed like any other event. Each Teams V2 endpoint has a linked route that
selects these three labels and delivers to the endpoint's destination with its template. Teamster
creates, updates and deletes it with the endpoint, and the Routes panel marks it **Managed by
webhook `<team>/<channel>`**. These fields of the route are locked: its selector, target, template,
parent, default flag and the "child routes deliver as well as this route" setting (see [Nested
routes](#nested-routes)). You can change its name, priority and greedy flag. You cannot delete it
while its endpoint exists, and you cannot delete the endpoint while the route has child routes.

Because the message goes through routing, any other route that selects the same labels also
delivers it. See
[Send the messages to more channels](../../guides/teams-v2-webhook/#send-the-messages-to-more-channels).
A child of the linked route always delivers as well as it, so the endpoint's own channel always
receives the message.

An endpoint without a linked route, such as one created by an earlier release, posts straight to
its destination. Teamster creates the missing route when it starts.

## Root routes and priority

A route without a parent is a root route. Teamster evaluates every root route, in descending
priority, with ties ordered by name. **Every root whose selector matches delivers.** Priority sets
the order of the deliveries and of the routes in the admin UI. It does not make one match suppress
another.

So two independent roots that both select `severity=critical` both fire. If you want one route to
take over from another, nest it under that route and mark it greedy, as described next.

## Nested routes

A route can refine another route. Teamster considers a child only when its parent matched. The child
applies when its own selector matches too. A child without a selector receives everything its parent
receives: the way to send all of a route's alerts to one more channel. It must still add a target or
a template, and it cannot be greedy. Otherwise, Teamster refuses to save it.

* **As well as.** By default a matching child delivers in addition to its parent.
* **Instead of.** A *greedy* child delivers instead of its parent. It suppresses all of its parent's
  deliveries, also those of a different kind.
* **Inheritance.** A child that names no target or no template uses the nearest ancestor's. "The
  same card, to one more channel" is a child with a single field set.
* **Keep a route from being replaced.** Tick **Child routes deliver as well as this route, never
  instead of it** on a route. Then every child below it delivers as well as it. If you save a greedy
  child under such a route, Teamster refuses it with `route "<name>" keeps its own deliveries, so a
  child route can only deliver as well as it`. You can set the box on a route that already has
  greedy children. They then deliver as well as it, and the route list shows them as *as well as*.
  The box protects only that route. A greedy grandchild still replaces its own parent. In the API
  the field is `no_greedy_children`, and export and import carry it.
* Every matching child delivers, not only the first.
* Routes nest at most five levels deep.

You cannot delete a route that has children. Remove or reparent the children first. An orphan
becomes a root and matches alerts that its parent filtered out.

## Targets

A route delivers to exactly one kind of target:

| Target | Delivers to |
| --- | --- |
| A destination | a Teams channel |
| A person | that person's chat with the bot, once they linked it |
| Any person named in the message | everyone the event names in `recipients` or the `teamster_recipient` label |

A root route must name a target. A child that keeps its parent's target must use a different
template. Otherwise, it adds nothing. Unless you are an admin, a route can name only your own chat
as its person.

Anyone who can edit routes can create a route to **Any person named in the message**. The sender
decides whom it reaches, not the route. A token that can name only its creator reaches only that
person through the route, however broad the selector is. See [Send messages to individual
people](../../guides/direct-messages/).

Routes are global, though. Such a route matches every message its selector matches, whoever sent it,
and renders them with its author's template. A route with a broad selector, such as
`{"teamster_source": "universal"}`, therefore sends an extra message, in its author's words, to the
people other senders name. It reaches no one that those senders cannot message already. Look for
such routes in the [routing picture](#seeing-the-routes) and the [audit
trail](../../guides/audit-trail/).

## Fallbacks

When no root route matches, Teamster falls back in two steps:

1. **The default route.** A root route marked as the default is used only when no other root
   matched. It never fires alongside a real match.
2. **The global default destination.** If nothing matched and there is no default route, the event
   goes to the global default destination. This also applies when no routes exist at all. The first
   destination you create becomes the global default, and an admin can make another destination the
   default. You choose its template on its row in the Routes panel. Without a template, it sends a
   built-in message.

Teamster delivers an event nowhere only when no destination exists at all.

## Seeing the routes

`/admin/routing` draws the path an event takes. The graph fills the page and reads from left to
right, in these columns:

* The webhooks and Teams V2 endpoints that events arrive at.
* The routes.
* Their child routes, in a column to the right of them.
* The channels and people that the routes deliver to.

Each column except the first is ordered so that as few lines cross as possible. The **Global
default** node and the default route sit at the top of the routes column. Thus the lines of
unmatched events run straight along the top. As a result, the column does not show the order in
which Teamster evaluates routes. Read the priority of a route from its label (for example `· p100`)
or its hover card. The Routes list shows the routes in evaluation order. Channels and people can mix
in the destinations column.

Links with the same parents share one track, as in a metro map. Every line has the colour of the
webhook or Teams V2 endpoint that its alerts come from. A line that carries alerts from several
webhooks runs as several strands side by side. On the **Templates** tab, the colour is the template
instead.

Some lines skip a column, for example when a route delivers past its child routes to a channel. Such
a line runs through that column in a row of its own, so it never crosses the label of a node. Lines
of one node of the same kind share that row until they split at their last column. Teamster shortens
a long label with an ellipsis before the lines of the next column begin. Hover the node for the full
name.

* An icon tells what a node is. A chevron is a webhook, and a double chevron is a Teams V2 endpoint.
  A fork is a route, and an arrow into a bar is a destination. A person is a chat, and `@` is anyone
  named in the message. Missing nodes (red) and teams without the Teams app installed (amber) have
  their own marks.
* A route shows the labels that it selects, or *no selector — matches every alert*. It also shows
  the template that it renders with, with a mark when it is inherited. The Routes list says *matches
  every alert* for an empty selector, and *catches what no other route matches* for a default route
  with one.
* A dashed line between two routes is a child refining its parent. It ends in a bar when the child
  delivers *instead of* its parent. Otherwise, the child delivers *as well as* its parent. A dotted
  line is a Teams V2 endpoint posting straight to its channel, without routing.
* A route pointing at a deleted destination or person shows up as a missing node.
* The **Templates** tab pairs templates with the routes and webhooks that use them. A template
  with nothing beside it is unused. Open it directly with `/admin/routing?tab=templates`.

Lines carry no text. Hover a node or a line for what it is and does: the route's selector, priority,
template and warnings, and a preview of its connections. To redraw the graph around one node, click
the node, or focus it with `Tab` and press `Enter`. The new graph shows only that node, all that
leads to it and all that it leads to. Colours stay those of the whole graph. Click a node in the
part to draw that node's paths. To get the whole graph back, click the background, press `Esc` or
use **Show the whole graph**. That button appears only while a part is drawn. Drag the background to
pan, scroll to zoom, and use **Fit to view** to fit what is drawn. Nodes cannot be moved. The info
button (ⓘ) explains how to read the graph: hover opens it, click pins it, `Esc` closes it.

To find which routes an event takes, paste its `key=value` labels into **Which routes match?**. The
answer names and explains every route that delivers. A route without a selector says that it takes
every alert. The path of each such route stays lit while the rest fades.

The label box and the **Legend** float over the graph. Drag them by their title, fold them, or
hide them and bring them back from the buttons at the top left. The legend starts folded. Your
browser remembers where you left them.

## Related

* How a delivered card is updated and resolved:
  [Alert lifecycle]({{< ref "/docs/concepts/alert-lifecycle" >}}).
* What a template sees: [Template data](../../reference/template-data/).

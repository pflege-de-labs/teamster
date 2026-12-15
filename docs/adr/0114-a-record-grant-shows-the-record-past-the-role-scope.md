# 0114. Show a record past the role's channel scope when a grant names the record

* Status: Accepted
* Date: 2026-12-15

## Context

A `grants` row limits a role to some Teams or channels. Destinations and webhook endpoints outside
that limit are hidden from the role holder: the list leaves them out, and their pages and the API
answer `404`.

[ADR 0075](0075-own-and-share-records-through-generated-policies.md) added grants on single
records. For a principal without a role, such a grant is the scope. For a role holder, the role's
channel scope still applied to every read, so the record grant did nothing.

An Editor limited to the Team "Alerts" was made owner of a destination in another Team. "Shared
with you" listed the destination with a link, and the link answered `404`. The owner was not able to
open, rename or delete what they owned.

## Decision

A grant that names the record itself opens that record to a role holder outside the role's channel
scope, for the actions that the grant holds. The role's actions do not count there. The grant can
name the principal directly, through a group, through a provider group, or through the role. A grant
on the collection does not count.

* With `read`, lists, the record page and the API show the destination or webhook endpoint.
* With `update`, the holder can save the destination without moving it. Moving it to another
  channel still needs the delivery scope.
* With `delete`, the holder can delete the destination. The form and the API check the same rule.
  The record page offers Edit and Delete only when the rule allows them.
* `attach` stays scoped for role holders, as ADR 0075 decided: an Editor routes only into channels
  that the role reaches. The grant opens the record, not the channel.
* A grant on a destination does not open the webhook endpoints into it. Every write to an endpoint
  still needs the delivery scope of its destination.

`recordGranted` in `internal/httpserver/access.go` asks the authorizer to explain its decision and
looks for a generated policy of a grant on this record. A plain `allow` is not enough, because the
role's own policies allow every record. `destinationInScope` and `endpointInScope` take the action
and apply it.

The form `POST /admin/destinations/delete` did not check the scope at all, so a scoped Editor was
able to delete any destination. It now checks the scope like the API.

Alternatives considered:

* **Hide the link.** "Shared with you" leaves the record out. The owner is still not able to
  manage it, and the admin who shared it does not learn why.
* **Let the record grant replace the role scope for `attach` too.** An owner can then route
  alerts into a channel that an admin kept from the role. That is a wider change than the reported
  problem, and it stays with the admin, who can widen the role's grant.

## Consequences

* A scoped Editor or Viewer sees the records shared with them, and acts on them only as far as
  the grant allows.
* Reads outside the scope cost one more policy evaluation per hidden record.
* An owner outside the scope can rename and delete the destination, but not route into it. If that
  is wanted, an admin adds the channel to the role's grant.
* No schema change.

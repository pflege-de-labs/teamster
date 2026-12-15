---
title: Roles and ownership
weight: 3
---

Teamster decides who can do what in two layers. A **role** comes from your identity provider and
covers the whole configuration. The other layer is **permissions on single records**, which owners
hand out. Both are evaluated as [Cedar](https://www.cedarpolicy.com/) policies built into the
binary. To assign roles, share records and manage groups, see [Manage roles and
access](../../guides/roles/).

## Roles

Three roles are built in, each including the one below it:

| Role | May |
| --- | --- |
| `admin` | everything, including whatever later releases add |
| `editor` | read the configuration and change it |
| `viewer` | read it, and link or unlink their own chat |

**Roles map one to one, by name.** A provider role called `editor` is the Teamster role `editor`.
A role called anything else, such as `auditor`, arrives under its own name. It grants nothing
until a policy mentions it, which is why passing every role through is safe.

**A role is decided at sign-in** and travels with the session. A change at the provider applies the
next time that person signs in. Someone whose claim names none of the three gets
`auth.default-role`. If you leave it empty, they sign in with no access.

**The local login is always an admin.** It is the way back in when the identity provider is down
or its claim is wrong.

### Narrowing a role to Teams and channels

An admin can limit where a role can deliver, by granting it specific Teams or channels. A role with
no grant reaches every Team and channel. As soon as one grant names a role, it reaches only what its
grants name. Grants also limit what that role sees: the pickers and lists show only granted Teams
and channels. A record shared with the person is the exception, see
[Sharing adds to roles](#owning-and-sharing-records). Admins are never limited.

## Owning and sharing records

Whoever creates a template, destination, route, webhook endpoint or group **owns** it. The owner,
or anyone holding `share` on it, can give a user, a group, a provider group or a role actions on
that one record:

| Action | Lets them |
| --- | --- |
| `read` | see the record |
| `update` | change it |
| `delete` | delete it |
| `attach` | point routes and webhooks at it, such as routing into a destination or rendering with a template |
| `share` | give others what they hold themselves |
| `own` | everything, including passing ownership on |

Nobody can give more than they hold. Granting or revoking `own` makes you an owner as well.

To give one principal the same actions on several records of a kind at once, use **Access overview**
(`/admin/access`). See [Share several records at
once](../../guides/roles/#share-several-records-at-once). **My access** (`/admin/me`) lists what
others shared with you, and through whom.

Sharing adds to roles. It does not replace them. Editors keep editing everything. Someone with no
role but a shared record lands on **Configuration → Templates** and sees only what was shared. Pages
built from the whole configuration stay closed to them: the routing graph, previews and the export.

A role's Team and channel limit does not hide a record that is shared with the person. A grant on
the record itself opens that one destination or webhook endpoint outside the limit. It can name the
user, a group, a provider group or the role. A grant on the whole collection does not count. The
person gets only the actions that grant holds. The role's own actions do not count there:

* `read` shows the record in the lists, on its page and in the API.
* `update` lets them change a destination, but not move it to another channel. Moving needs the
  role's channel scope.
* `delete` lets them delete a destination. The record page shows **Edit** and **Delete** only
  when they can use them.
* `attach` stays limited by the role's channel scope. They can open the destination, but cannot
  route into it.
* A grant on a destination does not show the webhook endpoints into it. Every write to a webhook
  endpoint stays limited by the role's channel scope.

## Groups

A group collects users, other groups, and the groups your identity provider sends in
`auth.groups-claim`. You grant permissions on a record to a group the same way as to a user, so
access follows membership. Groups nest, but a group can never contain itself.

Groups are local to an installation: a configuration bundle does not carry them.

## Webhook access

Sending to a webhook is a permission of its own. Editors and admins can use both webhooks. Anyone
else needs a webhook level granted to them, their group or their role: none, Alertmanager,
Universal, both, or admin, which also manages everyone's tokens.

A webhook token sends only where its creator can send, checked again on every request. Disabling the
creator or taking their level away revokes their tokens at once. See [Issue webhook
tokens](../../guides/webhook-tokens/).

Naming people in a message is a permission too. Everyone can name themselves. Naming anyone else
takes a grant, which admins hold. A token names people only as far as its own message level and its
creator's permission both allow. See [Let someone message
people](../../guides/roles/#let-someone-message-people).

## Every change is recorded

Teamster writes changes to permissions, group memberships and disabled users to the audit trail. It
records a group membership change in the same transaction: if it cannot write the record, the change
does not happen. See [Audit trail](../../guides/audit-trail/).

---
title: Manage roles and access
weight: 19
---

Give people a role and collect them in groups. Let them use the webhooks, share single records with
them, and limit a role to some Teams and channels.

How roles, owners and Cedar policies fit together is explained in
[Ownership and sharing](../../concepts/ownership/). This page is the tasks.

## Give someone a role

Roles come from your identity provider, one to one by name. Assign a provider role called `admin`,
`editor` or `viewer`, and the user holds that role at their next sign-in.

| Role | May |
| --- | --- |
| `admin` | Everything, including whatever later releases add |
| `editor` | Read the configuration and change it |
| `viewer` | Read it, and link or unlink their own chat |

A user carrying several roles holds all of them. A user carrying none of the three gets
`auth.default-role`, which can be `admin`, `editor`, `viewer` or empty for no access. See [Configure
sign-in](../signing-in/#decide-what-a-user-without-a-role-gets).

A role is decided at sign-in. A change at the provider applies the next time that person signs in.

### Define a role of your own

A role with any other name, for example `auditor`, reaches Teamster under its own name and grants
nothing until a Cedar policy names it. The policies are embedded in the binary, in
[`internal/authz/policies.cedar`](https://github.com/pflege-de-labs/teamster/blob/main/internal/authz/policies.cedar),
so a role of your own means adding a policy for `Role::"auditor"` there and building Teamster.
Adding policies is safe. Removing or renaming `admin`, `editor` or `viewer` breaks the admin UI.

## Check who may do what

* **Access → Access overview** (**/admin/access**) appears in the sidebar for admins and for anyone
  a grant names. A grant can name them directly or through a group, provider group or role. Creating
  a record makes you its owner, which is such a grant. No role but admin can `share`, so an editor
  who owns nothing and holds no grant sees neither the entry nor the page. There they [share several
  records at once](#share-several-records-at-once). **Grants you may change** lists the grants on
  the records they can share. Each record's name links to it.
* Admins also see there who can send to the webhooks and who can message people. They also see all
  grants under **Every grant**, **Who can?** and the **Policies in force**. **Who can?** asks two
  questions, one per tab, and each answer gives its reasons.
  * **Who can …?** takes an action and a resource. The action list offers only actions that fit the
    resource, and `create` is not among them. Optionally narrow it to a user, a group, a provider
    group or a role. The answer lists every signed-in user who is not disabled and can, each with
    the reasons: **direct**, **group X**, **provider group X** or **role X**. The policies that
    decided are collapsed under **Policies**, and a policy's text unfolds under its name. People who
    have not signed in are not listed. Past 5000 users the page says it asked only the first ones.
    The page names an action that does not fit the resource as such. Older links with `subject=`,
    `type=` and `id=` still work.
  * **What may … do?** takes a user, a group, a provider group or a role, or **Someone not listed**.
    It shows every record the principal can act on, with `r w d a s` (or **owner**, as in [the batch
    picker](#share-several-records-at-once)) and the reasons. Then it shows the webhook and message
    levels with their reasons, and what the roles allow on whole collections. A name nothing knows
    answers **Nothing is known by that name.**
* **My access** in the user menu (**/admin/me**) shows anyone their own roles, groups, webhooks and
  **People you may message**. **Shared with you** lists every record shared with them. Each entry
  has a link, the actions, and **Through** whom: themselves, a group, a provider group or a role.
  Below it, one line per role says what that role allows on all records of a kind. The Cedar
  policies behind it are under **Show the policies behind this**.

A refused request is a `403` naming the role and the resource.

## Collect people in groups

Groups at **/admin/groups** collect users, other groups, and the groups your identity provider
names in `auth.groups-claim` (default `groups`). Editors create and change groups, and everyone can
see them. Groups nest, but a group cannot contain itself.

A group's page has three sections: **Members**, **What this group may do** and **Who may manage
this group**. The Cedar id of the group is under **Technical details**.

On a group's page, **Add member** offers a list of users, groups and provider groups, each with a
badge for its kind. Type to search by name, email or id. The list starts with the first 200 users
who signed in. With more users, typing two or more characters searches all of them. A provider group
nobody has signed in with yet is not listed: open **Someone not listed**, pick the kind and enter
its name. The member list shows names, with the id beside them.

Permissions on records and webhook levels can be granted to a group as well as to a user. Teamster
records every membership change in the [audit trail](../audit-trail/) in the same transaction.

**What this group may do** lists the records the group can act on and you can read, with the actions
and the reason. The reason is **direct** when a grant names the group. For inherited access it is
the group the access comes from, such as **group it-admins**. Admins also see the group's webhook
level and message level below the records, with their reasons. **Revoke** appears only on what the
group holds itself, never on what it inherits. To change the inherited access, change the group it
comes from. Where you can share a record, you edit its direct grant in place. **Give this group
access to more records…** opens [the batch picker](#share-several-records-at-once) with the group
already chosen.

```bash
# create a group, then add a provider group to it
curl -u <admin-user>:<admin-password> -X POST http://localhost:8080/api/groups -d '{"name": "payments"}'
curl -u <admin-user>:<admin-password> -X POST http://localhost:8080/api/groups/<group id>/members \
  -d '{"type": "idp_group", "id": "/payments-oncall"}'
```

Member `type` is `user`, `group` or `idp_group`. Groups are not part of a configuration bundle.

## Let someone use the webhooks

Editors and admins can use both webhooks. Anyone else needs a webhook level, set on
**/admin/access** per user, group, provider group or role. Pick the principal from the list. A
principal who has not signed in yet goes under **Someone not listed**:

| Level | API value | Webhooks |
| --- | --- | --- |
| none | `none` | None |
| Alertmanager | `alertmanager` | `/webhook/alertmanager` |
| Universal | `universal` | `/webhook/universal` |
| both | `all` | Both |
| admin | `admin` | Both, and managing everyone's tokens |

```bash
curl -u <admin-user>:<admin-password> -X PUT http://localhost:8080/api/access/webhooks \
  -d '{"principal_type": "group", "principal_id": "<group id>", "level": "alertmanager"}'
```

`principal_type` is `user`, `group`, `idp_group` or `role`. With a level, they can issue their own
tokens. See [Authenticate a webhook sender](../webhook-tokens/). To take the level away, use
**Revoke** on its row or level `none`. Teamster then revokes those tokens at their next use. You
name a `group` by the id on its group page, not its name. Teamster refuses a group that does not
exist, except for `none`, so you can still clear a stale row.

## Let someone message people

A message that names people needs a token that can name them. See [Let a token name
people](../webhook-tokens/#let-a-token-name-people). Everyone signed in can name themselves. Naming
anyone else takes the level **anyone**. Set it on **/admin/access** under **Who may message people**
and pick the user, group, provider group or role from the list. Admins hold it already. Grant it to
the people who send notices to colleagues, such as office admins. The level **anyone, and broadcast
to everyone** adds sending one message to everyone the bot can reach. See [Send a message to
everyone](../broadcasts/).

| Level | API value | They and their tokens may name |
| --- | --- | --- |
| themselves only | `none` | Only themselves |
| anyone | `anyone` | Anyone in the tenant |
| anyone, and broadcast to everyone | `everyone` | Anyone, and [everyone at once](../broadcasts/) |

```bash
curl -u <admin-user>:<admin-password> -X PUT http://localhost:8080/api/access/messages \
  -d '{"principal_type": "idp_group", "principal_id": "<provider group>", "level": "anyone"}'
```

`principal_type` is `user`, `group`, `idp_group` or `role`. `none` takes the level back, as does
**Revoke** on its row. Their **anyone** and **anyone, and broadcast** tokens then name only their
creator from the next request. In Cedar, **anyone** is the action `message` on `People::"*"` and
**anyone, and broadcast to everyone** is `broadcast`. Each includes the levels below it, down to
`messageSelf`, the action everyone holds. See [ADR
0082](https://github.com/pflege-de-labs/teamster/blob/main/docs/adr/0082-naming-people-takes-permission.md)
and [ADR
0083](https://github.com/pflege-de-labs/teamster/blob/main/docs/adr/0083-broadcasts-run-in-the-background.md).

## Share a record

Whoever creates a template, destination, route, webhook endpoint or group owns it. To share one,
open it. Its panel is **Who may manage this template** (or destination, route, webhook, group), and
you give access from **Give someone access**, which starts collapsed:

1. Under **Give to**, choose a user, a group, a provider group or a role from the list. Each has a
   badge for its kind, and typing searches by name, email or id. The same holds for every picker.
   With more than 200 users the list shows the first 200. Typing two or more characters searches all
   users and adds the matches. Admins, editors and anyone a record was shared with can search.
   Teamster does not list someone who has not signed in yet. Open **Someone not listed**, pick the
   kind and enter their subject, provider group or role name instead.
2. Tick what they **May** do, and press **Save**.

A group must exist. Teamster accepts a user or provider group that has not signed in yet. The notice
says the access applies once they, or someone in that provider group, sign in.

| Action | In the form | Lets them |
| --- | --- | --- |
| `read` | read | See the record |
| `update` | change | Change it |
| `delete` | delete | Delete it |
| `attach` | use in routes and webhooks | Point routes and webhooks at it |
| `share` | share | Give others what they hold themselves |
| `own` | own (everything, and pass ownership on) | Everything, including passing ownership on |

Each principal who already holds something has one line, with five positions after the name.
`r w d a s` stands for read, change, delete, use in routes and webhooks, and share. A `-` marks a
position they do not hold. A principal who owns the record shows **owner** instead. The legend under
the panel spells the letters out. **edit** on a line opens its boxes. Change them and press **Save**
to replace what they hold. With no box ticked, Teamster takes it all away. **Revoke** removes the
line.

Nobody can give more than they hold. Someone with no role but a shared record lands on
**Configuration → Templates** and sees only what was shared.

`create` on a whole collection is granted through the API:

```bash
curl -u <admin-user>:<admin-password> -X POST http://localhost:8080/api/sharing \
  -d '{"principal_type": "group", "principal_id": "<group id>",
       "resource_type": "Route", "resource_id": "*", "actions": ["create"]}'
```

`GET /api/sharing?type=Template&id=<id>` lists a record's permissions, and
`DELETE /api/sharing/<id>` revokes one.

## Share several records at once

{{% steps %}}

### Pick a kind of resource

Open **Access overview** (**/admin/access**), choose a **Kind of resource** (Templates,
Destinations, Routes, Webhook endpoints or Groups) and press **Show**. Only records you can `share`
are listed. If there are none, the page says that there is nothing you can share yet.

### Tick the records

Tick them under **Records**. **Who has access** next to a record opens its **Who may manage this …**
panel below the form, where you change or revoke single grants. **Edit** opens the record.

### Choose who and what

Choose the principal under **Give to**, or under **Someone not listed**, tick what they **May** do
and press **Grant on selected**.

{{% /steps %}}

Saving replaces what that principal holds on each ticked record, all or nothing. If you cannot grant
it on one record, Teamster saves nothing and the error names that record as the list shows it. As on
a single record, a group must exist. Teamster accepts a user or provider group that has not signed
in yet, with a notice. `own` is not offered here. Pass ownership on from a single record.

## Disable a user

**/admin/users** (admins) lists everyone who has signed in, with the roles and groups of their last
sign-in. **Disable** ends that user's sessions at once, refuses their next sign-in and stops their
webhook tokens. **Enable** reverses it. Nobody can disable themselves, and the local login cannot be
disabled.

```bash
curl -u <admin-user>:<admin-password> -X POST http://localhost:8080/api/users/disabled \
  -d '{"subject": "<subject>"}'
```

`DELETE` on the same path enables the user again. `GET /api/users?q=<text>` searches the list.

## Limit a role to some Teams and channels

{{% steps %}}

### Open Channel scopes {#open-permissions}

Open **Access → Channel scopes** (**/admin/permissions**) as an admin and pick a role.

### Tick what it may reach

Tick Teams and channels in the tree. Ticking a Team grants all its channels, including ones added
later. Ticking channels individually grants only those.

### Save

Saving replaces what the role had, in one transaction.

{{% /steps %}}

{{< callout type="info" >}}
A role with no grant reaches everything. Narrowing starts with its first grant. Admins are never
limited.
{{< /callout >}}

Grants apply to what a session can **see** as well as where it can deliver. The Team and channel
pickers offer only what is granted. A destination outside the grants is absent from the lists and
the API, unless a grant on that destination names the person. That grant shows the one record and
allows the actions it holds. [Ownership](../../concepts/ownership/) lists them. Teamster refuses
any other write, and a route pointing outside the grants, with `403`.

Scripts use `PUT /api/grants/role`, which replaces a role's grants like the page does:

```bash
curl -u <admin-user>:<admin-password> -X PUT http://localhost:8080/api/grants/role \
  -d '{"role": "editor", "scopes": [{"team_id": "<team id>"},
       {"team_id": "<team id>", "channel_id": "<channel id>"}]}'
```

An empty `channel_id` means the whole Team. `/api/grants` adds and lists single grants.

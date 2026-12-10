# Configuring Keycloak for the admin login

Teamster signs administrators in with an authorization code flow and PKCE, then grants access on
the strength of a claim. This is the identity provider for **people**; the Microsoft Entra
credentials under `graph-*` are a machine credential for posting cards and are unrelated.

## The client

Create a client in the realm that holds your operators:

| Setting | Value |
| --- | --- |
| Client ID | `teamster`, matching `auth.oidc-client-id` |
| Client authentication | **Off** — a public client, so no secret to store |
| Authentication flow | Standard flow only |
| PKCE method | `S256` |
| Valid redirect URI | the exact absolute URL, e.g. `https://teamster.example/admin/auth/callback` |

A public client is the recommended setup. PKCE binds the code exchange to the browser that started
it, so there is no secret in the configuration. A confidential client works too. For it, set
`auth.oidc-client-secret`.

Register the redirect URI exactly. With no client secret it is the only thing binding the flow to
this service, so a wildcard weakens the login. Teamster refuses to start if `auth.oidc-redirect-url`
is not an absolute URL. Without that check, Teamster sends a bare path to Keycloak verbatim and
Keycloak rejects it, far from the configuration that caused the error.

Point `auth.oidc-discovery-url` at the realm's document:

```text
https://<host>/realms/<realm>/.well-known/openid-configuration
```

Older Keycloak deployments serve it under `/auth/realms/<realm>/...`. Teamster fetches the URL you
configure and does not derive it, so either works.

## Where the roles live

Teamster reads roles from a claim. Roles have two shapes, and they live in different places:

| Role kind | Claim path |
| --- | --- |
| Realm role | `realm_access.roles` |
| Client role on the `teamster` client | `resource_access.teamster.roles` |

A **client** role does not appear under `realm_access.roles`. A wrong path is the most common way to
lock everyone out. Teamster fails closed, so the local login is then the only way back in.

Assign the role to the operators who administer the service, and set:

```yaml
auth:
  claim: "realm_access.roles"      # or resource_access.teamster.roles
```

## Roles beyond signing in

Name the roles in Keycloak exactly `admin`, `editor` and `viewer`, and assign them. Create them as
realm roles, or as client roles on the `teamster` client. Those three are the minimum, because
Teamster's shipped policies define them. Teamster reads roles beyond them too, and they reach the
policies by name. If you define `auditor` here, you must write a policy for `Role::"auditor"` in
`internal/authz/policies.cedar`. Until then the role grants nothing.

Teamster reads them by name:

```yaml
auth:
  claim: "realm_access.roles"      # or resource_access.teamster.roles
  default-role: "viewer"           # or leave empty for no access
```

A user who carries several roles holds all of them, and the policies decide. A user who carries none
of the three gets `default-role`. If that is empty, the user signs in with no access and Teamster
tells them to ask an administrator for a role. Use `default-role` when everyone in the realm can
reach the client.

Keycloak's own realm roles (`offline_access`, `default-roles-<realm>`) arrive as roles as well. No
policy mentions them, so they grant nothing, and they do not stand in for a Teamster role when the
default is applied. The header shows only the Teamster role. **User info**, in the menu under the
user's name, lists all of them.

To see groups there too, add a **Group Membership** mapper to the client's dedicated scope, with
token claim name `groups`. Alternatively, set `auth.groups-claim` to the name you chose. Teamster
only shows groups. They decide nothing.

## Where Teamster looks for the claim

In order, first hit wins:

1. the ID token
2. the userinfo endpoint
3. the access token

**No mapper changes are required.** Keycloak's built-in role mappers populate the access token and
leave the ID token without roles. The third step covers this.

### Putting the roles in the ID token instead

To make the roles travel in the ID token, add a dedicated mapper to the client:

1. **Clients → `teamster` → Client scopes → `teamster-dedicated` → Add mapper → By configuration**
2. Choose **User Realm Role**, or **User Client Role** and set *Client ID* to `teamster`
3. Set *Token Claim Name* to `realm_access.roles` or `resource_access.teamster.roles` to match
   `auth.claim`. Keycloak reads `.` as nesting, so this produces the same shape as the built-in
   mappers
4. Enable *Multivalued* and *Add to ID token*

Use a mapper on the client's dedicated scope, not the built-in `roles` client scope. Every client in
the realm shares the built-in scope, so a change there reaches far beyond Teamster.

If you use the shared scope anyway, the path is **Client scopes → `roles` → Mappers → realm roles**
(or *client roles*) → *Add to ID token*.

## Checking what a token actually carries

When Teamster refuses a login, the message names the claim, where Teamster looked, and the values it
found. The mismatch is usually obvious without touching Keycloak. To see a token directly, sign in
to the realm's account console and inspect the token. Alternatively, enable Keycloak's event logging
and read the `CODE_TO_TOKEN` events.

## Finding each user's own Teams chat

With `bot.global-install` on, Teamster binds a signed-in user to their own Teams chat by their
Entra object id instead of a link code ([ADR 0065](adr/0065-your-own-chat-is-found-from-your-sign-in.md)).
It reads the id from the claim named by `auth.object-id-claim` (default `oid`), in the id token,
userinfo or the access token.

When Keycloak federates the login against Entra, it does not pass `oid` on by itself:

1. On the Entra identity provider, add a mapper of type **Attribute Importer** with **Claim** `oid`
   and **User Attribute Name** `entra_oid`. Sync mode `force` keeps it current on every login.
2. On the Teamster client's dedicated scope, add a mapper of type **User Attribute** with **User
   Attribute** `entra_oid` and **Token Claim Name** `oid`. Turn on *Add to ID token*.

Without the mapper, Teamster falls back to `preferred_username` when it equals the user's UPN, then
to `email` when `email_verified` is true. That is enough in most tenants.

## Delegated Teams and channels

`auth-broker-enabled` lets the Destinations picker offer each admin their own Teams and channels
alongside the tenant-wide list. [ADR 0037](adr/0037-delegated-teams-via-keycloak-broker-token.md)
explains why and how. It only applies when Keycloak brokers the admin login against Microsoft Entra
as an upstream identity provider. It needs configuration in three places: the Entra IdP link in
Keycloak, the Entra app registration behind it, and Teamster itself.

Keycloak hands the stored token out through its Identity Brokering API, which comes in two versions,
and a Keycloak server answers exactly one of them. Teamster tries V2 first and falls back to V1
([ADR 0092](adr/0092-identity-brokering-api-v2-with-v1-fallback.md)). Set Keycloak up for the
version it runs: [V2](#identity-brokering-api-v2) from Keycloak 26.6 on, V1 otherwise. V1 is
deprecated in Keycloak. The identity provider link below covers V1. V2 replaces its token
permissions.

Two logins are involved, and each asks for its own scopes:

* **Teamster → Keycloak** requests `auth.oidc-scopes` (default `profile,email,roles`). Leave it as
  it is: Graph scopes mean nothing to Keycloak and do not belong there.
* **Keycloak → Entra** requests the scopes configured on the identity provider link. The Graph
  scopes go here. Entra issues a token for this login, and Keycloak stores that token and later
  hands it to Teamster.

### The Entra identity provider link in Keycloak

**Identity providers → Microsoft** (or your Entra OIDC/SAML link) → the realm's link → **Settings**:

| Setting | Value |
| --- | --- |
| Store Tokens | **On** |
| Stored Tokens Readable | **On** |

Store Tokens makes the upstream Entra token available after the login that produced it finishes.
Stored Tokens Readable lets `GET /broker/{alias}/token` hand it back out. Without it, the endpoint
answers `403`. The alias in that URL is `auth-broker-idp-alias`. It is the link's own alias, shown
in the identity provider list and in its settings URL.

Reading the stored token also needs the `broker` client's `read-token` role on the admin's Keycloak
account. Switching Stored Tokens Readable on grants the role only to users who first sign in through
the link afterwards. For everyone who already exists, assign it by hand (**Users → user → Role
mapping**, filter by client `broker`), or through a group or the realm's default roles. If the
`teamster` client has *Full Scope Allowed* off, add the role to its dedicated scope too. Otherwise
Keycloak leaves it out of the token.

Without the role in the access token, Teamster logs
`broker token request failed: {"errorMessage":"Client [teamster] not authorized to retrieve tokens
from identity provider [microsoft]."}` and the picker shows nothing. [As code](#as-code) sets the
role up with Terraform or Crossplane.

Set the scopes Keycloak requests from Entra in the same link's **Scopes** field. On the Microsoft
provider this is **Default Scopes**. On a generic OpenID Connect provider it is **Advanced →
Scopes**. Separate the scopes with spaces:

```text
openid profile email offline_access https://graph.microsoft.com/Team.ReadBasic.All https://graph.microsoft.com/Channel.ReadBasic.All
```

| Scope | Why |
| --- | --- |
| `openid`, `profile`, `email` | the login itself, as before |
| `offline_access` | an Entra refresh token, so Keycloak can renew the stored token after it expires |
| `https://graph.microsoft.com/Team.ReadBasic.All` | `GET /me/joinedTeams` — the admin's own Teams |
| `https://graph.microsoft.com/Channel.ReadBasic.All` | `GET /teams/{id}/channels` — their channels |

Keycloak sends this list at every login. Each token it stores then carries the Graph scopes, not
only the token from the login where an admin consented by hand. The change applies from the next
login. An admin who is already signed in has a stored token without the scopes and must sign out and
in again.

### Identity Brokering API V2

Keycloak 26.6 added V2 as a preview, and 26.7 supports it. It is off by default. To turn it on,
start Keycloak with:

```text
--features=identity-brokering-api:v2
```

This switches V1 off, because the two versions are one feature.

V2 authorises the client rather than the user, so the `broker` `read-token` role, Stored Tokens
Readable and the mappers granting the role are not needed. Instead:

| Where | Setting | Value |
| --- | --- | --- |
| Identity provider link | Store Tokens | **On**, as for V1 |
| `teamster` client → Settings → Capability config | Client authentication | **On** |
| | Allow retrieve external tokens | **On** |
| | Allowed Identity Providers for External Tokens | the link's alias, e.g. `microsoft` |

A public client cannot call V2. Give Teamster the client's secret as `auth.oidc-client-secret`
(`TEAMSTER_AUTH_OIDC_CLIENT_SECRET`). Without it, Teamster only tries V1.

Without the capability, Teamster logs both answers, e.g.
`identity brokering API v2: broker token request failed: {"error":"invalid_client",
"error_description":"Client not allowed to retrieve token for the provider"}; v1: …`.

As code, the capability is two client attributes, `external.token.enabled` and `external.token.idp`.
Separate several aliases with `##`. With Terraform, on the `keycloak_openid_client` from [As
code](#as-code):

```hcl
resource "keycloak_openid_client" "teamster" {
  # ...
  access_type = "CONFIDENTIAL"

  extra_config = {
    "external.token.enabled" = "true"
    "external.token.idp"     = keycloak_oidc_identity_provider.microsoft.alias
  }
}
```

With Crossplane, on the `Client`:

```yaml
spec:
  forProvider:
    accessType: CONFIDENTIAL
    extraConfig:
      external.token.enabled: "true"
      external.token.idp: microsoft
```

### The Entra app registration

The Entra application backing the Keycloak IdP link needs delegated (not application) permissions:

* `Team.ReadBasic.All`
* `Channel.ReadBasic.All`

Both need admin consent, granted once for the tenant, as for any other delegated Graph permission.
This is a different concern from the application permissions of `graph-*`. Those permissions list
Teams and channels as the app itself (see [Microsoft Graph
permissions](../README.md#microsoft-graph-permissions)). Teamster uses a delegated permission as the
signed-in user and an application permission as the app itself. The two do not have to be the same
Entra app registration, and generally they are not.

### Teamster

```yaml
auth:
  discovery-url: "https://<host>/realms/<realm>/.well-known/openid-configuration"
  broker:
    enabled: true
    idp-alias: "microsoft"                 # the Entra IdP link's own alias
    token-encryption-key: "<32 random bytes, base64>"
```

You configure `token-encryption-key` in Teamster only. Nothing in Keycloak or Entra refers to it.
Teamster keeps each admin's Keycloak token in its own database, in `broker_tokens`, and this key
encrypts it there. Keycloak's copy of the Entra token is Keycloak's own business. Give every replica
the same key. Outside the YAML file it is `TEAMSTER_AUTH_BROKER_TOKEN_ENCRYPTION_KEY`, and in the
Helm chart `credentials.brokerTokenEncryptionKey`.

Generate the key once, e.g. `openssl rand -base64 32`, and keep it as durable as any other secret.
If you lose it, every already-stored broker token becomes permanently unreadable. The delegated
picker then fails closed and falls back to the tenant-wide list. No login or delivery fails.

A local login never sees the "My Teams" toggle. An OIDC login through a realm with no Entra
federation configured at all never sees it either. `auth-broker-enabled` alone does not create a
delegated token where the login never produced one.

### As code

The snippets below set up everything from this section on the Keycloak side:

* the `teamster` client
* the Entra identity provider link, as a generic OpenID Connect provider with Store Tokens, Stored
  Tokens Readable and the Graph scopes
* `broker` `read-token` for everyone who signs in through that link
* the `roles` default scope, which puts `resource_access.broker.roles` into the access token

They use the generic OpenID Connect provider rather than Keycloak's Microsoft provider, which
supports few identity provider mappers. Replace `my-realm`, `teamster.example`, the tenant ID and
the credentials with your own. The alias `microsoft` must match `auth-broker-idp-alias`.

The realm's default roles stay as they are. A hardcoded role mapper on the link grants `read-token`.
With `syncMode` `FORCE` it applies at every login through the link, so users who already exist get
the role at their next login. Stored Tokens Readable alone only reaches users created afterwards.
Users who sign in another way, such as a local Keycloak account, do not get the role. They have no
stored Entra token to read anyway.

The client's default scopes are **authoritative**. Applying them removes every scope that is not in
the list. Copy the client's current scopes in first, or leave that resource out if `roles` is
already one of them.

How the role reaches the token depends on the `teamster` client's *Full Scope Allowed*. With it
off, a scope mapping lets `read-token` through. With it on, every role the user holds reaches the
token, so no mapping is needed. Each tool below has one variant for each setting.

#### Terraform

For the [`keycloak/keycloak`](https://registry.terraform.io/providers/keycloak/keycloak/latest)
provider:

```hcl
data "keycloak_realm" "realm" {
  realm = "my-realm"
}

# Built-in client that owns the read-token role
data "keycloak_openid_client" "broker" {
  realm_id  = data.keycloak_realm.realm.id
  client_id = "broker"
}

data "keycloak_role" "broker_read_token" {
  realm_id  = data.keycloak_realm.realm.id
  client_id = data.keycloak_openid_client.broker.id
  name      = "read-token"
}

locals {
  entra = "https://login.microsoftonline.com/${var.entra_tenant_id}"
}

resource "keycloak_oidc_identity_provider" "microsoft" {
  realm              = data.keycloak_realm.realm.id
  alias              = "microsoft"
  display_name       = "Microsoft"
  authorization_url  = "${local.entra}/oauth2/v2.0/authorize"
  token_url          = "${local.entra}/oauth2/v2.0/token"
  issuer             = "${local.entra}/v2.0"
  jwks_url           = "${local.entra}/discovery/v2.0/keys"
  user_info_url      = "https://graph.microsoft.com/oidc/userinfo"
  validate_signature = true
  client_id          = var.entra_client_id
  client_secret      = var.entra_client_secret
  sync_mode          = "FORCE"

  store_token                   = true # Store Tokens
  add_read_token_role_on_create = true # Stored Tokens Readable

  default_scopes = join(" ", [
    "openid", "profile", "email", "offline_access",
    "https://graph.microsoft.com/Team.ReadBasic.All",
    "https://graph.microsoft.com/Channel.ReadBasic.All",
  ])
}

# Grants read-token at every login through the link, existing users included
resource "keycloak_hardcoded_role_identity_provider_mapper" "broker_read_token" {
  realm                   = data.keycloak_realm.realm.id
  name                    = "broker-read-token"
  identity_provider_alias = keycloak_oidc_identity_provider.microsoft.alias
  role                    = "broker.read-token"

  extra_config = {
    syncMode = "FORCE"
  }
}

resource "keycloak_openid_client_default_scopes" "teamster" {
  realm_id  = data.keycloak_realm.realm.id
  client_id = keycloak_openid_client.teamster.id
  default_scopes = [
    "profile",
    "email",
    "roles",
    "web-origins",
  ]
}
```

With *Full Scope Allowed* off, the client and a scope mapping for `read-token`:

```hcl
resource "keycloak_openid_client" "teamster" {
  realm_id                     = data.keycloak_realm.realm.id
  client_id                    = "teamster"
  name                         = "Teamster"
  access_type                  = "PUBLIC"
  standard_flow_enabled        = true
  direct_access_grants_enabled = false
  pkce_code_challenge_method   = "S256"
  valid_redirect_uris          = ["https://teamster.example/admin/auth/callback"]
  full_scope_allowed           = false
}

resource "keycloak_generic_role_mapper" "teamster_broker_read_token" {
  realm_id  = data.keycloak_realm.realm.id
  client_id = keycloak_openid_client.teamster.id
  role_id   = data.keycloak_role.broker_read_token.id
}
```

With *Full Scope Allowed* on, the client alone:

```hcl
resource "keycloak_openid_client" "teamster" {
  realm_id                     = data.keycloak_realm.realm.id
  client_id                    = "teamster"
  name                         = "Teamster"
  access_type                  = "PUBLIC"
  standard_flow_enabled        = true
  direct_access_grants_enabled = false
  pkce_code_challenge_method   = "S256"
  valid_redirect_uris          = ["https://teamster.example/admin/auth/callback"]
  full_scope_allowed           = true
}
```

#### Crossplane

For
[`provider-keycloak`](https://marketplace.upbound.io/providers/crossplane-contrib/provider-keycloak/v3.1.0)
v3.1.0. It uses the namespaced `*.keycloak.m.crossplane.io` API groups. The built-in `broker` client
and its `read-token` role are observed rather than managed. The provider finds them by realm and
client ID or role name. If either never becomes Ready, set its `crossplane.io/external-name`
annotation to the object's UUID. Replace `<tenant-id>` in the URLs.

```yaml
apiVersion: oidc.keycloak.m.crossplane.io/v1alpha2
kind: IdentityProvider
metadata:
  name: microsoft
  namespace: teamster
spec:
  forProvider:
    realm: my-realm
    alias: microsoft
    displayName: Microsoft
    authorizationUrl: https://login.microsoftonline.com/<tenant-id>/oauth2/v2.0/authorize
    tokenUrl: https://login.microsoftonline.com/<tenant-id>/oauth2/v2.0/token
    issuer: https://login.microsoftonline.com/<tenant-id>/v2.0
    jwksUrl: https://login.microsoftonline.com/<tenant-id>/discovery/v2.0/keys
    userInfoUrl: https://graph.microsoft.com/oidc/userinfo
    validateSignature: true
    clientIdSecretRef:
      name: entra-idp
      key: client-id
    clientSecretSecretRef:
      name: entra-idp
      key: client-secret
    syncMode: FORCE
    storeToken: true                   # Store Tokens
    addReadTokenRoleOnCreate: true     # Stored Tokens Readable
    defaultScopes: "openid profile email offline_access https://graph.microsoft.com/Team.ReadBasic.All https://graph.microsoft.com/Channel.ReadBasic.All"
  providerConfigRef:
    kind: ClusterProviderConfig
    name: default
---
# Hardcoded role mapper: grants read-token at every login through the link
apiVersion: identityprovider.keycloak.m.crossplane.io/v1alpha1
kind: RoleIdentityProviderMapper
metadata:
  name: broker-read-token
  namespace: teamster
spec:
  forProvider:
    realm: my-realm
    name: broker-read-token
    identityProviderAliasRef:
      name: microsoft
    role: broker.read-token
    extraConfig:
      syncMode: FORCE
  providerConfigRef:
    kind: ClusterProviderConfig
    name: default
---
apiVersion: openidclient.keycloak.m.crossplane.io/v1alpha2
kind: Client
metadata:
  name: broker
  namespace: teamster
spec:
  managementPolicies: ["Observe"]
  forProvider:
    realmId: my-realm
    clientId: broker
  providerConfigRef:
    kind: ClusterProviderConfig
    name: default
---
apiVersion: role.keycloak.m.crossplane.io/v1alpha1
kind: Role
metadata:
  name: broker-read-token
  namespace: teamster
spec:
  managementPolicies: ["Observe"]
  forProvider:
    realmId: my-realm
    clientIdRef:
      name: broker
    name: read-token
  providerConfigRef:
    kind: ClusterProviderConfig
    name: default
---
apiVersion: openidclient.keycloak.m.crossplane.io/v1alpha1
kind: ClientDefaultScopes
metadata:
  name: teamster
  namespace: teamster
spec:
  forProvider:
    realmId: my-realm
    clientIdRef:
      name: teamster
    defaultScopes:
      - profile
      - email
      - roles
      - web-origins
  providerConfigRef:
    kind: ClusterProviderConfig
    name: default
```

With *Full Scope Allowed* off, the client and a scope mapping for `read-token`:

```yaml
apiVersion: openidclient.keycloak.m.crossplane.io/v1alpha2
kind: Client
metadata:
  name: teamster
  namespace: teamster
spec:
  forProvider:
    realmId: my-realm
    clientId: teamster
    name: Teamster
    enabled: true
    accessType: PUBLIC
    standardFlowEnabled: true
    directAccessGrantsEnabled: false
    pkceCodeChallengeMethod: S256
    validRedirectUris:
      - https://teamster.example/admin/auth/callback
    fullScopeAllowed: false
  providerConfigRef:
    kind: ClusterProviderConfig
    name: default
---
apiVersion: client.keycloak.m.crossplane.io/v1alpha1
kind: GenericClientRoleMapper
metadata:
  name: teamster-broker-read-token
  namespace: teamster
spec:
  forProvider:
    realmId: my-realm
    clientIdRef:
      name: teamster
    roleIdRef:
      name: broker-read-token
  providerConfigRef:
    kind: ClusterProviderConfig
    name: default
```

With *Full Scope Allowed* on, the client alone:

```yaml
apiVersion: openidclient.keycloak.m.crossplane.io/v1alpha2
kind: Client
metadata:
  name: teamster
  namespace: teamster
spec:
  forProvider:
    realmId: my-realm
    clientId: teamster
    name: Teamster
    enabled: true
    accessType: PUBLIC
    standardFlowEnabled: true
    directAccessGrantsEnabled: false
    pkceCodeChallengeMethod: S256
    validRedirectUris:
      - https://teamster.example/admin/auth/callback
    fullScopeAllowed: true
  providerConfigRef:
    kind: ClusterProviderConfig
    name: default
```

#### Granting read-token through a group

A group can hold `read-token` instead, which makes the users who have it visible under the group's
members. The group's role list is not authoritative (`exhaustive = false`). A hardcoded group mapper
on the link puts everyone who signs in through it into the group, again at every login with
`syncMode` `FORCE`. Use these resources in place of the hardcoded role mapper above, not alongside
it. Everything else stays.

Terraform:

```hcl
resource "keycloak_group" "teamster_broker_token" {
  realm_id = data.keycloak_realm.realm.id
  name     = "teamster-broker-token"
}

resource "keycloak_group_roles" "teamster_broker_token" {
  realm_id   = data.keycloak_realm.realm.id
  group_id   = keycloak_group.teamster_broker_token.id
  role_ids   = [data.keycloak_role.broker_read_token.id]
  exhaustive = false
}

resource "keycloak_hardcoded_group_identity_provider_mapper" "teamster_broker_token" {
  realm                   = data.keycloak_realm.realm.id
  name                    = "teamster-broker-token"
  identity_provider_alias = keycloak_oidc_identity_provider.microsoft.alias
  group                   = keycloak_group.teamster_broker_token.name

  extra_config = {
    syncMode = "FORCE"
  }
}
```

Crossplane:

```yaml
apiVersion: group.keycloak.m.crossplane.io/v1alpha1
kind: Group
metadata:
  name: teamster-broker-token
  namespace: teamster
spec:
  forProvider:
    realmId: my-realm
    name: teamster-broker-token
  providerConfigRef:
    kind: ClusterProviderConfig
    name: default
---
apiVersion: group.keycloak.m.crossplane.io/v1alpha1
kind: Roles
metadata:
  name: teamster-broker-token
  namespace: teamster
spec:
  forProvider:
    realmId: my-realm
    groupIdRef:
      name: teamster-broker-token
    roleIdsRefs:
      - name: broker-read-token
    exhaustive: false
  providerConfigRef:
    kind: ClusterProviderConfig
    name: default
---
apiVersion: identityprovider.keycloak.m.crossplane.io/v1alpha1
kind: GroupIdentityProviderMapper
metadata:
  name: teamster-broker-token
  namespace: teamster
spec:
  forProvider:
    realm: my-realm
    name: teamster-broker-token
    identityProviderAliasRef:
      name: microsoft
    group: teamster-broker-token
    extraConfig:
      syncMode: FORCE
  providerConfigRef:
    kind: ClusterProviderConfig
    name: default
```

To give the token to only some Entra users, leave out the mapper and fill the group with an explicit
member list: `keycloak_group_memberships` or `Memberships`. Both are authoritative and keyed by
username.

After any of these apply, each admin signs out of Teamster and back in. Teamster stored a Keycloak
token in `broker_tokens`, and Keycloak issued it without the role. To check, open **Clients →
teamster → Client scopes → Evaluate**, pick a user and look at the generated access token. It
carries `"resource_access": {"broker": {"roles": ["read-token"]}}`.

## Signing out

`POST /admin/logout` ends the Teamster session and clears the cookie. It does not call Keycloak's
`end_session_endpoint`, so the Keycloak session survives and signing back in will not prompt for a
password. Ending the Keycloak session too needs a `post_logout_redirect_uri` registered on the
client, which Teamster does not yet do.

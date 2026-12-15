# 0115. Return to the requested page after sign-in

* Status: Accepted
* Date: 2026-12-15

## Context

A signed-out visitor who opens a page of the admin UI is sent to `/admin/login`. Teamster dropped
the requested URL there. After sign-in it redirected to `/admin`, which sends people on to their
landing page, mostly `/admin/routing`. A link shared in a chat therefore never arrived where it
pointed ([#373](https://github.com/pflege-de-labs/teamster/issues/373)).

The provider returns to one fixed `redirect_uri`, `/admin/auth/callback`. That URI has to match a
URI registered for the client, and the token exchange sends it again.

## Decision

We will keep the requested page in a short-lived cookie, `teamster_return`.

* `requireSession` sets it when it turns away a page load, a `GET` whose `Sec-Fetch-Dest` is
  `document` or missing. An icon fetched without a session does not overwrite it. The cookie holds
  the path and query of the request. It is `HttpOnly`, `SameSite=Lax`, on `/admin`, and lasts ten
  minutes, as long as a login flow lives.
* After a successful sign-in, through the provider or the local login, Teamster clears the cookie
  and redirects to the page.
* Teamster accepts only a path on this server: it starts with one `/`, and it holds no backslash
  and no control character. Anything else lands on `/admin`.

The return from the provider is a top-level navigation, so the `SameSite=Lax` cookie arrives with
it.

Alternatives considered:

* **The page as `redirect_uri`.** Then every page receives the authorization code, which ends up in
  browser history, logs and `Referer` headers. The client also needs a wildcard redirect URI at the
  provider. That widens what the client can be abused for.
* **A `return_to` column on `login_flows`, filled from a `next` parameter.** This binds the target
  to the `state`. It needs a migration and a field on the login page and its form, and the
  local login still needs its own way to carry it.

## Consequences

* Shared links work after sign-in, with both ways of signing in.
* Two tabs that both hit the login page share one cookie. The later request wins.
* No schema change, and nothing changes at the provider.

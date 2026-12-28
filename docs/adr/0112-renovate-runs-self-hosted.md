# 0112. Renovate runs self-hosted and regenerates committed output

* Status: Superseded by [0116](0116-renovate-stays-on-the-hosted-app.md)
* Date: 2026-12-04

## Context

[ADR 0089](0089-renovate-runs-as-the-hosted-app.md) moved Renovate to the hosted app. The hosted
app cannot run `postUpgradeTasks`, and three dependencies write output that is committed: templ
(`*_templ.go`), the Tailwind CLI (`web/styles.css`) and the sqlc CLI (`internal/store/sqlitedb`).
A bump of any of them fails CI's generated-output check until someone runs `make generate` on the
branch, so those bumps got their own pull requests that waited for a person, and still went red
every time.

A self-hosted Renovate is available for the pflege-de-labs organisation.

## Decision

We will run Renovate for teamster from the self-hosted instance, and uninstall the hosted app from
this repository so updates are not proposed twice.

A bump of templ, Tailwind or sqlc runs `make generate` on its branch as a `postUpgradeTasks` step,
once per branch. templ rejoins the `go dependencies` group, and Tailwind and sqlc minor and patch
bumps merge themselves, because CI's generated-output check now proves them like any other update.

Regenerating from a workflow on `renovate/**` pushes lost: it needs a GitHub App token to push a
commit that starts CI, `gitIgnoredAuthors` to keep Renovate rebasing the branch, and gives code
from the bumped dependency a write token.

## Consequences

* The self-hosted global configuration allows the command with
  `allowedCommands: ["^make generate$"]`, and its image provides `make`, `curl` and Go — or
  installs Go with `binarySource: "install"`. `make tools` downloads the Tailwind and sqlc
  binaries from GitHub releases, so the runner needs network access to them.
* `go generate` runs code from the bumped dependency inside the Renovate runner. That is the same
  code CI runs, but the runner holds Renovate's token.
* A templ release that breaks generation holds back the whole Go group until it is fixed or
  excluded.
* Run logs live with the self-hosted instance, not in the Mend developer portal.

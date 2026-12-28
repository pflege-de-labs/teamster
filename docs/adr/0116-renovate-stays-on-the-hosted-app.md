# 0116. Renovate stays on the hosted app

* Status: Accepted
* Date: 2026-12-28

## Context

[ADR 0112](0112-renovate-runs-self-hosted.md) moved Renovate to a self-hosted instance, so that a
bump of templ, Tailwind or sqlc could run `make generate` on its branch. That move did not happen.
The pflege-de-labs organisation uses the Renovate app that Mend hosts, and the self-hosted instance
covers only the pflege-de organisation.

The hosted app refuses the command, because only a server setting can allow it. The sqlc 1.32.0
bump (#384) therefore failed CI until someone regenerated the code by hand. A templ bump would
also hold back every other Go update, because it is in the same group.

## Decision

We will keep Renovate on the hosted app and remove the `postUpgradeTasks` rule. A bump of templ,
Tailwind or sqlc gets its own pull request, never merges itself, and carries a note to run
`make generate` on the branch.

Two alternatives lost:

* **Extend the self-hosted instance to teamster.** Its list of allowed commands applies to every
  repository it manages. Each of them could then run its own `make generate` next to the shared
  registry credentials.
* **Regenerate from a workflow.** The reasons in ADR 0112 still apply: it needs a token that can
  push, and it gives that token to code from the bumped dependency.

## Consequences

* Someone runs `make generate` for each of these bumps. CI's generated-output check fails until
  then, so stale output cannot merge.
* Renovate stops rebasing a branch after someone else commits to it. If `main` moves before the
  merge, a person updates the branch.
* A templ bump no longer holds back the other Go updates.

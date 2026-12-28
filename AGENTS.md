# Application

Teamster is a Go webhook bridge that routes alerts to Microsoft Teams.

## Key functionality

* Receives webhooks from Prometheus Alertmanager or a generic universal format via
  POST /webhook/alertmanager and POST /webhook/universal
* Routes alerts using label selectors (highest priority match wins, with a default fallback)
* Posts to Microsoft Teams by sending Adaptive Cards through the Microsoft Graph API to configured
  Team channels
* Tracks active alerts in SQLite to update or resolve existing cards when alert state changes
* Admin UI at /admin for managing:
  * Templates (Adaptive Card JSON with Go templating)
  * Destinations (Team/Channel IDs)
  * Routes (label selector → destination + template mappings)

## Definition of done

A change is done when all of these hold:

* `make coverage` passes — total statement coverage is at least 75%
* `make test-js` passes
* `make lint` is clean (`golangci-lint`, `gofmt`, `goimports`)
* [Architecture documentation](docs/architecture.md) reflects the change
* An [ADR](docs/adr/) exists for every architectural decision the change makes
* `README.md` and the user-facing documentation match the behaviour that shipped
* A user-visible change has a pull request against `pages` that updates the
  [user documentation site](#user-documentation) in English and German — written with the
  `docs-writer` and `docs-translator` agents — and is linked from the change's pull request
* A user-visible change has an entry under `Unreleased` in [CHANGELOG.md](CHANGELOG.md), and a
  chart change one in [charts/teamster/CHANGELOG.md](charts/teamster/CHANGELOG.md)
* A schema change leaves the *previous* release able to run against the new schema

## Schema changes

Migrations live in `internal/store/migrations/<dialect>/`, are numbered sequentially and are
applied by goose. `teamster migrate up|down|status` runs them by hand; opening the store runs them
too unless `database.migrate` says otherwise.

The rule above is the one that is easy to break. Migrations run before the new pods do, so the
release that meets the new schema first is the *old* one. Within a release that means additive
changes only — a new table, a new column that is nullable or has a default, a new index. Renaming,
dropping or narrowing anything is a two-release job: the release that stops using it, then the
release that removes it.

A new migration is a new file: `NNNN-name.sql` with `-- +goose Up` and `-- +goose Down` sections.
The goose CLI is deliberately not a tool dependency — it pulls a driver for every database goose
supports, which `go mod download` would then fetch on every image build, and the only thing it
would do for us is create a two-line file.

An accepted migration is never edited. It has already run somewhere.

## Development workflow

* Install the git hooks once per clone with `make hooks`. They format Go with the settings from
  `.golangci.yml`, lint Markdown, and reject a commit message that is not a Conventional Commit.
* Commits follow [Conventional Commits](https://www.conventionalcommits.org): `feat:`, `fix:`,
  `docs:`, `refactor:`, `test:`, `chore:`, `build:`, `ci:`. Breaking changes carry a `!` before
  the colon or a `BREAKING CHANGE:` footer.
* Features are developed in branches. Never commit to `main` directly.
* Check a feature branch out with `git worktree`, rather than switching the branch of an existing
  clone:

  ```bash
  git worktree add ../teamster-<topic> -b <branch> origin/main
  cp config.yaml ../teamster-<topic>/          # local sessions only, when it exists
  git worktree remove ../teamster-<topic>      # once the branch is merged
  ```

  Switching in place pulls the ground out from under whatever is using that working tree — a
  running server, a live-reload watcher, an open editor. Gitignored files stay behind in the clone
  that created them, so a fresh worktree has no `config.yaml` and no database.

  Copying `config.yaml` across from the main clone is what makes the worktree runnable without
  rebuilding a configuration by hand. It only applies to a local session: the file holds real
  credentials, it is never present in a web or cloud session, and nothing there should try to
  reconstruct one. Without it, copy `config.example.yaml` or point `--config` at an existing file
  before running the server.
* Branches are merged into `main` via pull request; the PR checklist mirrors the definition of
  done above.
* Dependency updates arrive as Renovate pull requests. Minor and patch Go bumps and action
  updates merge themselves once branch protection is satisfied; majors, base images and the Go
  toolchain are reviewed by hand. A templ, Tailwind or sqlc bump needs `make generate` on its
  branch, because the hosted Renovate cannot run it
  ([ADR 0116](docs/adr/0116-renovate-stays-on-the-hosted-app.md)).
* Workflow actions are pinned to a commit sha and container bases to a digest, with the readable
  version in a trailing comment. Never reintroduce a floating tag; Renovate does the updating.
* Releases are cut from `main` by tagging `vX.Y.Z`, which triggers the release workflow: it
  re-runs lint and tests on the tagged commit, rebuilds the image and binaries, attaches SBOMs
  and signs everything with cosign. Before tagging, move the changelog's `Unreleased` entries
  under a heading for the new version and set `version` in
  `plugins/teamster/.claude-plugin/plugin.json` to it. For a new minor, also move the `pages-vX.Y`
  entry of `baseBranchPatterns` in `renovate.json`; chart releases (`teamster-X.Y.Z`) do the
  same in the chart changelog.
* Before tagging a release, check that every `Unreleased` changelog entry is covered by a merged
  docs pull request on `pages`. The documentation of a minor is frozen from `pages` when the
  release creates its branch, so a missing page is missing from that version.
* Once the image and binaries are published, the release workflow creates `pages-vX.Y` from
  `pages` and deploys it, which makes it the latest version on the site. It does nothing when the
  branch exists, and skips a tag older than the newest minor, so a patch to an old release
  cannot freeze the docs of `main` under its version.

## Go conventions

* `github.com/alecthomas/kong` handles the CLI and configuration. Config file loading uses the
  matching `github.com/alecthomas/*` implementation — `kong.ConfigFlag` for the config file flag
  and `kong.Configuration` with `kong-yaml`. Never hand-roll argument scanning or YAML loading.
* Config file locations follow the XDG Base Directory Specification, see
  `internal/config.SearchPaths`. YAML keys must match kong's hyphenated flag names.
* Flag defaults and help text live in struct tags, not in Go code.
* Every operation is a kong command in `internal/cli` with a
  `Run(ctx context.Context, cfg *config.Config) error` method, dispatched by `kong.Context.Run`.
  Commands take a context and must return promptly once it is cancelled.
* Code is `gofmt` and `goimports` clean; `golangci-lint run` reports no issues.
* SQL lives in `internal/store/queries/<dialect>/`, and the Go that runs it is generated by sqlc
  into `internal/store/sqlitedb`. Edit the `.sql`, never the generated Go, and run `make generate`.
  A stale regeneration compiles and runs the old statement, so CI regenerates and diffs.
* The admin UI is server-rendered from templ components in `internal/httpserver/views`. Edit the
  `.templ` sources, never the generated `*_templ.go`, and run `make generate` — the generated Go
  and the Tailwind stylesheet are committed so that building needs no generators.
* State-changing form endpoints go through `formPost`, which rejects a request that cannot prove
  its origin. Basic auth credentials travel with a cross-site post.
* Tests are table-driven and call `t.Parallel()`. Tests that need `t.Setenv` cannot be parallel —
  keep those cases in their own test function.
* Pure logic in the browser scripts — layout, graph walks, parsing — is tested with Node's built-in
  `node:test` under `internal/httpserver/webtest/`, never inside `web/`, which is served as is.
  `make test-js` runs it; there is no `package.json` and nothing to install
  ([ADR 0098](docs/adr/0098-test-browser-script-logic-with-node-test.md)).
* No package-level mutable state. Dependencies are injected through constructors, as in
  `httpserver.NewServer(cfg, store, graphClient)`.

## User documentation

The user documentation site, `https://pflege-de-labs.github.io/teamster/`, is built with Hugo from
its own branches ([ADR 0080](docs/adr/0080-publish-user-docs-as-a-versioned-site.md)): `pages`
documents unreleased `main`, and `pages-vX.Y` documents each minor release. They carry their own
AGENTS.md.

A user-visible change on `main` needs a pull request against `pages` as well:

```bash
git worktree add ../teamster-pages-<topic> -b docs/<topic> origin/pages
```

The site is English and German, and every page exists in both: `name.md` and `name.de.md`. Write
the English pages with the `docs-writer` agent, then have `docs-translator` bring the German pages
in line, in the same pull request. Both are defined in `.claude/agents/` on `pages`. A session
started in that worktree has them; from a session on `main`, spawn a general-purpose agent with the
file as its instructions. The German pages use the admin UI's labels from
`internal/i18n/locales/de.json`, so a change to those labels changes the German pages too. The
agents read the code of the change, so open the docs pull request once the code is settled, and
link the two pull requests both ways. A fix that also applies to the current release is
cherry-picked onto its `pages-vX.Y`.

## Planned work

Upcoming features and their intended order live in [docs/roadmap.md](docs/roadmap.md). A feature is
designed before it is implemented: a design note in its pull request, an ADR when it changes how
components are structured, and one feature per pull request. The roadmap holds only work that is
not implemented: when a milestone lands, remove it from the roadmap, record it in the changelog
and document it in the README. Update the roadmap when the plan changes.

## Architecture decisions

Recorded as ADRs in [docs/adr/](docs/adr/), numbered `NNNN-title.md` and copied from
[0000-template.md](docs/adr/0000-template.md). An accepted ADR is never rewritten — supersede it
with a new one and update the old status line.

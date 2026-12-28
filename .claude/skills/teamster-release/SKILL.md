---
name: teamster-release
description: Use when cutting a Teamster release, bumping the Helm chart or its appVersion, moving the CHANGELOG Unreleased section under a version, or tagging vX.Y.Z.
---

# Teamster release

A release is one pull request that changes only version metadata, then a tag on its merge commit.
It ends with a published image and Helm chart. The deployment to the clusters is not part of it:
that happens in `pflege-de/cc-gitops`.
The service (tag `vX.Y.Z`) and the chart (tag `teamster-C.D.E`) have separate version numbers.
Example: #351 released 0.22.0 together with chart 0.21.0.

## Pick the versions

| Change since the last `v*` tag | Service | Chart |
| --- | --- | --- |
| New features (`feat`), new settings or credentials, before 1.0.0 | minor: 0.22.0 → 0.23.0 | minor: 0.21.0 → 0.22.0 |
| Only fixes, deps or docs | patch: 0.21.0 → 0.21.1 | patch: 0.20.0 → 0.20.1 |
| Breaking (marked **Breaking** in CHANGELOG) | minor before 1.0.0 | minor |

The highest row that applies wins. Use the release day as the date.

Look up the current values:

```bash
git tag --sort=-creatordate | head -5
grep -nE '^(version|appVersion)' charts/teamster/Chart.yaml
git log --oneline "$(git describe --tags --abbrev=0 --match 'v*')"..origin/main
```

## The release pull request

Create a worktree from `origin/main`, with a branch `docs/release-X.Y.Z`. Change these files
and nothing else:

1. `CHANGELOG.md`
   - Add `## [X.Y.Z] — YYYY-MM-DD` directly below `## [Unreleased]`. The entries that are there
     move under the new heading. Compare them with the commits since the last tag. If a change
     that users notice (a feature, a fix, a security update, a new setting) has no entry, add one.
     Dependency updates without an effect on users need no entry.
   - Change the link list at the end of the file. The newest version is at the top of that list:
     `[Unreleased]: …/compare/vX.Y.Z...HEAD` and the new line
     `[X.Y.Z]: …/compare/v<previous>...vX.Y.Z`.
2. `charts/teamster/CHANGELOG.md`
   - Add `## [C.D.E] — YYYY-MM-DD` below `## [Unreleased]`, with one paragraph that starts
     `App version X.Y.Z:`. List the main features, and every new key in the credentials secret or in
     the chart values. End it with "See the [service changelog](../../CHANGELOG.md)."
   - Change the link list as in step 1, but with `teamster-C.D.E` tags.
3. `charts/teamster/Chart.yaml`: `version: C.D.E` and `appVersion: "X.Y.Z"`.
4. `plugins/teamster/.claude-plugin/plugin.json`: `"version": "X.Y.Z"`.
5. `renovate.json`, only for a new minor: set the `pages-vX.Y` entry in `baseBranchPatterns` to the
   new minor. Renovate updates only the newest docs branch, and a test compares it with the
   changelog.

If the release adds a `TEAMSTER_*` credential, add it to the key list in the comment above
`credentials:` in `charts/teamster/values.yaml`.

Run `helm lint charts/teamster`. Commit with the subject `docs: release X.Y.Z and chart C.D.E`
through `agent-commit`, and open the pull request with `agent-gh pr create`. The body has
"## What changed" (the version moves and the main entries with their PR numbers) and "## Why".

## After the merge

1. The user tags the merge commit. The tag is signed and comes from the user's own account, so
   the agent does not create it:

   ```bash
   git fetch origin && git tag -s vX.Y.Z -m "vX.Y.Z" <merge-commit> && git push origin vX.Y.Z
   ```

2. The tag starts `release.yml`. The release guard refuses a tag that is not on `main`. The
   workflow then runs the checks and the tests again, and publishes the signed image
   `ghcr.io/pflege-de-labs/teamster:X.Y.Z`, the binaries, the SecObserve scan and the docs branch.
3. The push to `main` that changed `Chart.yaml` starts `release_helm_chart.yml`. That workflow
   publishes `ghcr.io/pflege-de-labs/charts/teamster:C.D.E` and creates the tag `teamster-C.D.E`.
   Nobody tags the chart by hand.
4. Check that both workflows passed and that the image `X.Y.Z` exists. The chart's default image
   tag is `appVersion`, so the chart is only usable with that image. The release ends here.

## Common mistakes

| Mistake | Result |
| --- | --- |
| Feature work or a fix in the release pull request | The release contains unreviewed code. Open a separate PR for it first. |
| The agent creates the `v*` tag | The tag is not signed by the user. Ask the user to tag. |
| Chart `version` is not raised | `release_helm_chart.yml` publishes nothing. |
| Only `appVersion` is changed, or the plugin version is not changed | The chart or the plugin points at the old service version. |
| A new credential is missing from the chart's credentials comment | Whoever deploys the chart does not know about the key. |

# 18. `generate-log` reads `HEAD` by default; `--all` is opt-in

- **Status:** Accepted
- **Date:** 2026-12-24

## Context

`generate-log` always ran `git log --all`, which walks every ref: local and remote-tracking branches, tags, `refs/stash`, and `refs/notes/*`. Abandoned and unmerged work counted as history, a rebased or cherry-picked commit counted once per copy, and stashes and notes counted as commits. Results also depended on which refs a clone had.

Issue #149 measured this on a clone of this repository: 10 of 166 commits in the log weren't on `origin/main`. Leaving them out changed `revisions` for `cli/root.go` from 24 to 20, and coupling between `authors_test.go` and `simple_test.go` from 92% to 100%.

Options considered:

- **Read `HEAD` by default, with an opt-in `--all`.**
- **Keep `--all` as the default and add a flag to limit the refs.** Rejected: existing numbers stay the same, but the default stays misleading.
- **Keep `--all` and only document it.** Rejected: users would have to filter the log themselves.

## Decision

`generate-log` reads the commits reachable from `HEAD`, as `rework` already does. `--all` includes every branch and tag. Stashes, notes and other refs, such as the `refs/pull/*` of a mirror clone, are never included, because they aren't project history: `--all` passes `--branches --tags --remotes HEAD` to git instead of git's own `--all`.

This ships in a major version. [ADR 0013](0013-semver-and-changelog.md) requires one only for breaking changes to flags or output columns, but changing the default shifts results for every existing user. [ADR 0017](0017-mailmap-always-applied.md) rejected a default change in a minor release for that reason.

## Consequences

- Clones at the same commit read the same history, whatever other refs they have.
- Results depend on what is checked out. Running on a feature branch analyzes that branch.
- A repository with no commits is now an error, because `HEAD` doesn't resolve, with or without `--all`.
- No flag reproduces the old log exactly when a repository has stashes, notes or other refs.

## Sources

- Issue #149
- [git log: `--branches`, `--tags`, `--remotes` and `--all`](https://git-scm.com/docs/git-log)

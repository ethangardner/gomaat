# AGENTS.md

Guidance for agents working in this repository.

## What this is

gomaat is a Go port of [code-maat](https://github.com/adamtornhill/code-maat) — it mines `git log` output to surface design insights (temporal coupling, churn, authorship, fragmentation, communication patterns, etc.), inspired by *Your Code as a Crime Scene* and *Software Design X-Rays*.

## Commands

```bash
make build         # compile to ./bin/gomaat
make check         # fmt + vet + lint + test (mirrors CI)
make test          # go test -cover ./...
make test-verbose  # go test -v -cover ./...
make bench         # go test -run '^$' -bench . -benchmem ./...
make fmt           # gofmt all packages
make vet           # go vet ./...
make lint          # golangci-lint run
make dup           # jscpd duplicate-code report (needs Node.js; config in .jscpd.json)
make mutate        # gremlins mutation tests (options via GREMLINS_FLAGS, e.g. --dry-run)
make tidy          # go mod tidy && go mod verify
make watchtest     # rerun tests on file change (requires entr)
```

Run a single test:
```bash
go test ./internal/analysis/ -run TestCoupling -v
```

CI (`.github/workflows/verify.yml`) runs `go vet`, `gofmt -l .` (must be empty), a `go mod tidy` drift check plus `go mod verify`, and `golangci-lint run` on Linux, then `go test -race -coverprofile=coverage.out ./...` on Linux, macOS and Windows, followed on Linux by `go tool cover -func=coverage.out` to report per-function coverage. Coverage is visibility only — there's no enforced minimum threshold yet. `govulncheck.yml` runs `govulncheck` on PRs, pushes to main, and weekly; `smoke-test.yml` runs every analysis (`.github/smoke-test/run.sh`, fixtures alongside it) with a build of the PR's base branch and of the PR against the base's history and posts the diff as a PR comment and job summary (unsorted, so a change in row order shows up too) — add new subcommands to `run.sh`. `release-check.yml` runs `goreleaser check` and a snapshot build on PRs touching Go code or the release config, and checks that the binary reports the stamped version and that a plain `go build` reports the module version instead of `dev`. `fuzz.yml` runs the `internal/parser` and `internal/gitdiff` fuzz targets for 30s on PRs touching them and 10m weekly; a failing input is uploaded as an artifact — commit it under the package's `testdata/fuzz/` as a regression test. `bench.yml` runs every benchmark six times, alternating the PR's base and head, on PRs touching Go code and puts a `benchstat` comparison in the job summary; it only fails if a benchmark fails on head, never on a perf delta. `duplication.yml` runs `make dup` (jscpd, pinned in the `Makefile`) on PRs and pushes touching Go code and lists every clone in the job summary; like coverage it's visibility only, with no threshold. Dependabot (`.github/dependabot.yml`) bumps the SHA-pinned actions and Go modules weekly. Run `golangci-lint run` locally before finishing if it's available — there's no repo-specific golangci config, so default rules apply. Tests must pass on Windows too, so build paths with `filepath` and don't assume `/` separators or LF line endings from the OS.

## Changelog

`CHANGELOG.md` follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/). Add an entry under `[Unreleased]` in the same PR as any user-facing change — a new/changed/removed CLI flag, subcommand, or output column, or a user-visible bug fix. Label each breaking change **Breaking**, say what to change in the release's "Upgrading from" section, and ship it only in a major release ([ADR 0019](docs/adr/0019-breaking-changes-without-deprecation-window.md)). Skip it for internal-only refactors unless they change the public Go API (e.g. `internal/analysis` function signatures). On tagging a release, `[Unreleased]` is renamed to the version and date. CI (`changelog.yml`) fails a PR that changes non-test Go source under `cli/`, `cmd/` or `internal/` without touching `CHANGELOG.md`; add the `skip-changelog` label for internal-only changes.

## Architecture

### Pipeline

Every analysis subcommand follows the same pipeline, orchestrated by `runAnalysis` in `cli/root.go`:

```
log file --[parser.ParseFile]--> []model.Commit
        --[grouper.Apply]-->      (optional, if -g given: remap Entity -> group name, drop unmatched)
        --[teammapper.Apply]-->   (optional, if -p given: remap Author -> team, drop unmapped)
        --[analysis.XXX]-->       typed result (e.g. []XXXResult)
        --[analysis.FormatXXX]--> [][]string  (header row + data rows)
        --[output.Write/WriteJSON]--> CSV or JSON (per --format/-f) to stdout or file
```

- `internal/parser`: parses the custom log format produced by `generate-log`
  (`--rev--date--author` header lines followed by `numstat` lines: `added\tdeleted\tpath`).
  `--no-renames` is baked in deliberately — renames are tracked as delete+add to avoid inflating coupling between old/new paths.
- `internal/model`: shared `Commit` struct and `Options` (all CLI flags that affect analysis, e.g. `MinRevs`, `MinCoupling`, `MaxChangesetSize`, `AgeTimeNow`, `VerboseResults`).
- `internal/grouper`: maps file paths to architectural group names via prefix or `^`-prefixed regex rules; commits matching no group are dropped.
- `internal/teammapper`: maps author names to team names via CSV; commits for unmapped authors are dropped.
- `internal/gitdiff`: streams `git log -p -U0` output (header format `gitdiff.Format`) into per-commit, per-file hunks with the text of every added/deleted line, for analyses that need to know *which* lines changed rather than how many.
- `internal/loadfile`: `Parse[T]` opens a file, hands it to a parser, and closes it; every file loader (`parser`, `grouper`, `teammapper`, `--ignore-revs-file`) goes through it so open/close errors read the same.
- `internal/output`: thin CSV/JSON writer shared by every subcommand; first row of `[][]string` is the header (also used as JSON object keys; JSON values are numbers unless the column is in `textColumns` in `json.go`, so add a new text column there), `-r/--rows` caps data rows. `--format/-f` selects `csv` (default) or `json`; `cloc` supports it too via the same `writeRows` dispatch in `cli/root.go`, but `generate-log` rejects anything but `csv` since it streams raw git-log text, not tabular rows. `generate-log --outfile` writes through `ReplaceFile`, which fills a temporary file in the same directory and renames it over the target only on success (or copies it, if the target is a mount point); `WriteFile`/`WriteJSONFile` truncate the target in place.

### Analysis functions

Every analysis lives in `internal/analysis/` and is split into a compute step and a format step:

```go
func XXX(commits []model.Commit, opts model.Options) T    // compute typed results
func FormatXXX(results T, opts model.Options) [][]string  // render to CSV rows
```

`T` is usually `[]XXXResult`, a slice of a small per-row struct (e.g. `CouplingResult`), but can be a single struct (`Summary` -> `SummaryResult`) or `[]model.Commit` (`Identity`). The first row returned by `FormatXXX` is always the CSV header. Keeping the typed result separate from formatting lets tests assert on the data directly and lets other analyses reuse the computed results.

`runAnalysis`, `simpleCmd`, and `newCouplingCmd` in `cli/root.go` are generic over `T`: they call `XXX` to get the typed result, then `FormatXXX` to get CSV rows. New analyses should follow this pattern and be registered in `cli/root.go`'s `init()`:
- Most subcommands need no extra flags — register with `simpleCmd(use, short, analysis.Fn, analysis.FormatFn)`.
- Coupling-style subcommands (those that skip commits over `--max-changeset-size`) use `newCouplingCmd`. Register any other threshold the analysis reads in its `addFlags` callback, as `coupling` does; don't register one it ignores.
- `age`, `communication` (`--unique-pairs`), `knowledge-loss` (`--former-authors`, loaded via `teammapper.LoadAuthorsFile`), `orphans` (`--min-lines`, `cli/orphans.go`) and `generate-log`/`cloc` are registered individually because they need bespoke flags.
- `whoknows` is registered individually too (`cli/whoknows.go`): it takes a path argument and `--after`, and filters commits to that path and window before ranking authors.
- `rework` is registered individually too, and bypasses `runAnalysis`: it needs line-level diffs, so it streams `git log -p -U0` from the repo (`--path`) through `internal/gitdiff.Parse` into `analysis.Rework`, which takes an `iter.Seq2[gitdiff.Commit, error]` instead of `[]model.Commit`.

### CLI structure (`cli/` package)

- `root.go`: cobra root command, persistent flags (`--log/-l`, `--outfile/-o`, `--rows/-r`, `--group/-g`, `--team-map-file/-p`, `--format/-f`), subcommand registration, and `rejectLogOnlyFlags`, which `cloc`, `generate-log` and `rework` use to reject `--log`, `--group` and `--team-map-file`.
- `generate_log.go`: runs the canonical `git log --numstat --date=short --pretty=format:'--%H--%ad--%aN' --no-renames --no-merges --full-history [...]` and streams it through `--exclude` glob filtering. `--no-merges` is baked in deliberately too — it keeps a combined merge diff from being double-counted against the commits it merges. It reads `HEAD` by default; `--all` adds every branch and tag (ADR 0018).
- `cloc.go`: wraps `gocloc` over `git ls-files` output (so it respects gitignore), with the same `--exclude` filtering logic as `generate-log`.
- `git.go`: `streamGit` runs a git subcommand and hands its stdout to a consumer as it's produced; `generate-log` and `rework` both use it. `dateRangeArgs` turns their `--after`/`--before` values into git flags.
- `exclude.go`: the `--exclude` helpers that `cloc`, `generate-log` and `rework` share. `buildPathspecArgs` builds the trailing `-- <pathspec>...` arguments from includes and directory excludes; `pathMatchesAnyExclude` filters the paths git returns.
- `rework.go`: the `rework` subcommand (see above).

`generate-log --exclude`, `cloc --exclude` and `rework --exclude` all share `matchesExcludePattern` (`cli/exclude.go`): patterns ending in `/` match path prefixes, everything else is matched as a glob against both the full path and the basename.

## Development

When doing development, you must always do simplification passes and use modern Go idioms. Strive to be DRY, always write tests with code changes, and use generics instead of multiple formatters for different types.
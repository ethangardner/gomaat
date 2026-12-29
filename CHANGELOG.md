# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).
This project follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html) from `v1.0.0` onward. The pre-1.0 `v0.1.0-alphaN` tags predate that guarantee and could include breaking changes to flags or output columns without a major-version bump.

**Convention:** entries land under `[Unreleased]` in the same PR as the change they describe — new/changed/removed CLI flags, subcommands, or output columns, and user-visible bug fixes. Internal-only refactors are omitted unless they change the public Go API. When a release is tagged, `[Unreleased]` is renamed to the version and date, and a new empty `[Unreleased]` section is added above it.

## [Unreleased]

## [v2.0.0] - 2026-12-28

### Upgrading from v1

- Install from the new module path: `go install github.com/ethangardner/gomaat/v2/cmd/gomaat@latest`.
- Generate your logs again, with the branch you want to analyze checked out or with `--all`. Don't compare v2 results with v1 results: the commits read, `age`, and `cloc` counts have all changed.
- Write `--after` and `--before` as `YYYY-MM-DD`. `--before` no longer includes the day itself.
- Remove flags and arguments that used to be ignored: `--rows` on `generate-log`; `--log`, `--group`, and `--team-map-file` on `generate-log` and `cloc`; the coupling thresholds on `soc`; and any argument to a command that takes none. Quote `--exclude` globs so the shell doesn't expand them into arguments.
- Run `cloc` from the repository root, or point `--path` at it, to count the whole repository.
- If you exclude files inside a nested repository that isn't a submodule, exclude its whole directory with a trailing slash (`cloc --exclude libs/sub/`). Globs no longer reach the files inside it, and `cloc` doesn't warn you.
- Expect an error where v1 exited 0 with nothing to report: `cloc` when `--exclude` globs leave no files, and `generate-log` in a repository with no commits.
- Update scripts that read `cloc` columns by name, or that expect strings in JSON output.
- In a `-g` file, put narrow rules before broad ones, such as `src/api => API` before `src/ => All`.

### Changed

- **Breaking:** the Go module path is now `github.com/ethangardner/gomaat/v2`. If you install with `go install`, switch to `go install github.com/ethangardner/gomaat/v2/cmd/gomaat@latest`; the old path stays on v1.2.0. Release binaries aren't affected. ([#165](https://github.com/ethangardner/gomaat/issues/165))
- **Breaking:** `generate-log` reads only the commits reachable from `HEAD` instead of every ref, so results from every log-based analysis may change. Before, unmerged branches, rebased or cherry-picked copies, stashes, and git notes all counted as history, and two clones at the same commit could give different numbers. Check out the branch you want to analyze, or pass `--all` to include other branches and tags. In a repository with no commits, `generate-log` now fails instead of writing an empty log. ([#149](https://github.com/ethangardner/gomaat/issues/149))
- **Breaking:** `soc` no longer accepts `--min-revs`, `--min-shared-revs`, `--min-coupling`, or `--max-coupling`. It never used them, so removing them from a script doesn't change its output. `--max-changeset-size` still works.
- **Breaking:** commands that take no arguments exit with an error when given one, instead of ignoring it. This catches `gomaat revisions -l logfile.log src/api/`, which analyzed the whole log, and an unquoted `--exclude *.pb.go` that the shell expanded to several files. `whoknows` and `rework` still take arguments.
- **Breaking:** `cloc` and `generate-log` exit with an error when `--log`, `--group`, or `--team-map-file` is set, as `rework` already did, instead of ignoring it.
- **Breaking:** `cloc` exits with an error when glob `--exclude` patterns leave no files to count, as it already did for directory patterns, instead of printing a zero total. The message now mentions `--exclude`. ([#162](https://github.com/ethangardner/gomaat/issues/162))
- **Breaking:** `cloc` columns are lowercase like those of every other command: `language,files,blank,comment,code`, and `entity,language,blank,comment,code` with `--by-file`. `File` is now `entity`, so per-file counts join to other results without renaming. These are also the JSON keys.
- **Breaking:** `--format json` writes numeric columns as JSON numbers (`"n-revs": 10`) instead of strings (`"n-revs": "10"`). Names, dates, and commit hashes are still strings. CSV output is unchanged.
- **Breaking:** `generate-log` exits with an error when `--rows` is set, instead of ignoring it.
- **Breaking:** `cloc` totals can be higher, because gocloc 0.7.1 recognizes more languages (Dockerfile, Dune, GDScript, GDShader, Hurl, PDDL, and Templ) and no longer stops counting a file at a line longer than 1 MiB. ([#145](https://github.com/ethangardner/gomaat/pull/145))
- **Breaking:** `generate-log` exits with an error when `--after` or `--before` isn't a valid `YYYY-MM-DD` date. Before, a typo such as `2023-13-45` gave a wrong or empty log and exited 0. Other formats git accepts, such as `2.weeks`, are now rejected too.
- **Breaking:** `generate-log` and `rework` select the same commits for `--after` and `--before` at any time of day and in any time zone. Before, git filled in the current local time, so results near either date changed with the hour. Both dates now mean midnight UTC: `--after` includes its own day and `--before` doesn't, so consecutive periods that share a date don't overlap.
- **Breaking:** `cloc --path <dir>` counts only the tracked files under that directory. Before, it counted the whole repository, so running `cloc` from a subdirectory did too. File names and `--exclude` patterns are still relative to the repository root.
- **Breaking:** `cloc` counts only tracked files inside an initialized submodule, as it does everywhere else. Before, it also counted untracked and ignored files there, and skipped tracked files with `.git` in their path, such as `.github/` workflows and `.gitlab-ci.yml`.
- **Breaking:** `cloc --exclude` patterns no longer reach files inside a nested repository that has no `.gitmodules` entry, and `cloc` prints no warning. Exclude its whole directory with a trailing slash (`libs/sub/`) instead. A glob that matches the directory itself (`'*.js'` for `three.js`, or `'libs/*'`) now drops everything in it.
- **Breaking:** a plain path in a `-g` grouping spec matches with a trailing slash. Before, `src/api/ => API` became the pattern `^src/api//` and silently matched no files, so the group was missing from every result. A plain path naming a single file (`src/main.go => Entry`) now matches that file too, instead of only paths beneath it. The first matching rule wins, so a broad rule that used to be ignored, such as `src/ => All`, now takes files from narrower rules listed after it.
- **Breaking:** `age` counts whole months elapsed, matching code-maat, instead of calendar-month boundaries crossed. Before, a file changed on January 31 already had age 1 on February 1. Ages can be one month lower than in earlier versions, which may also change the row order and which rows `-r` keeps.
- **Breaking:** `age` ignores changes on or after `--age-time-now`, matching code-maat. Before, a file changed on both sides of that date got age 0 instead of its age at that date, and a file changed only on or after it was listed with age 0; such files are now left out. Without the flag, changes dated today or tomorrow count, since a teammate's time zone can be a day ahead of yours, but later ones are ignored.

### Added

- `--unique-pairs` flag on `communication` to list each pair of authors once instead of once per direction, so `-r 10` returns 10 different pairs. The default output is unchanged. ([#127](https://github.com/ethangardner/gomaat/issues/127))
- `--all` flag on `generate-log` to include commits from every branch and tag. Stashes, git notes, and other refs, such as pull requests in a mirror clone, are left out even with the flag. ([#149](https://github.com/ethangardner/gomaat/issues/149))

### Security

- Build with Go 1.27.5, which fixes excessive memory use in `encoding/json` ([GO-2026-7038](https://pkg.go.dev/vuln/GO-2026-7038)), reachable through `--format json`. Building from source now requires Go 1.27.5 or later.

### Fixed

- `generate-log --exclude` with a directory (`vendor/`) no longer leaves out commits to files you're keeping. Before, git skipped a merged branch whose changes had been undone or were already on the other side of the merge, which made counts too low, with no warning.
- `generate-log` includes the files of a repository's first commit when git's `log.showRoot` setting is off. Before, it left them out.
- `-o /dev/stdout`, with stdout redirected to a file, keeps what other commands write to that file. `/dev/stderr` and `/dev/fd/N` work the same way.
- `cloc` with a glob `--exclude` (`'*.pb.go'`) no longer drops a file you're keeping when an excluded file has the same contents, which made the counts too low. Inside an initialized submodule, directory patterns had the same problem. ([#162](https://github.com/ethangardner/gomaat/issues/162))
- On Windows, `cloc --by-file` prints file names with forward slashes (`gen/types.pb.go`, not `gen\types.pb.go`), so they match the names in log-based output, and `cloc --exclude` globs containing `/` (`gen/*.go`) work.
- On Windows, `*` in a `generate-log --exclude` or `rework --exclude` glob no longer matches across directories, so `gen/*.go` leaves `gen/sub/a.go` in, as on other systems.
- On Windows, `--exclude` patterns written with backslashes work in `cloc`, `generate-log` and `rework`, including directories (`vendor\`). Before, only `cloc` globs such as `gen\*.go` matched, and other backslash patterns excluded nothing, with no warning.
- Analyses and `cloc` exit with an error when closing the `--outfile` file fails. Before, they printed a message but exited 0, so a script could go on to use an incomplete file.
- `gomaat --version` reports the module version for binaries built with `go install`. Before, only release binaries had a version and every other build reported `dev`. Builds from a git clone now report a version based on the current commit.
- `generate-log --outfile` keeps the existing log when `git log` fails, for example because of a wrong `--path`. Before, it emptied the file first, so later analyses ran on an empty log. The new log is written to a temporary file in the same directory and then renamed, so that directory must be writable. A single file mounted into a container can't be renamed over, so the finished log is copied into it.
- `coupling --help` describes `--min-revs` as the minimum average revisions of the two files in a pair, which is how the threshold is applied. Before, it said the minimum applied to each entity.

## [v1.2.0] - 2026-10-11

### Changed

- gomaat is licensed under the GNU General Public License v3.0 or later (`GPL-3.0-or-later`).

### Added

- `orphans` subcommand: files touched by exactly one commit in the log that added at least `--min-lines` lines (default `200`), as `entity, added-lines, date, author`, largest first. It's a heuristic based only on revision count and size, not proof of dead code: stable, vendored, or generated files match too. ([#66](https://github.com/ethangardner/gomaat/issues/66))
- `whoknows <path>` subcommand: authors ranked by lines added to a file, directory, or `-g` group on or after `--after` (default: 12 months ago), as `author, added, ownership`. Unlike `main-dev`, contributions before the cutoff are dropped, so a large early author who has moved on doesn't outrank current maintainers. ([#57](https://github.com/ethangardner/gomaat/issues/57))

## [v1.1.0] - 2026-09-29

### Added

- `--exclude-author` flag on `generate-log` to drop commits by author name (repeatable; `*` is the only wildcard, so `dependabot[bot]` matches literally), for filtering out bot accounts (dependabot, renovate, CI accounts). ([#44](https://github.com/ethangardner/gomaat/issues/44))
- `--ignore-revs-file` flag on `generate-log` to drop commits listed in a file, using the same format as `git blame --ignore-revs-file` (full hashes, `#` comments; an abbreviated hash is an error) — useful for excluding a single mass-reformat commit from churn/coupling numbers. ([#44](https://github.com/ethangardner/gomaat/issues/44))
- `rework` subcommand: per file, the share of added lines removed or substantially rewritten within `--rework-window` (default `14d`) of landing, as `entity, added-lines, reworked-lines, rework-ratio`. Moved lines and small edits (≥60% token-similar) are not counted as rework. Merge commits count as landing their branch's lines at the merge time. Unlike other analyses it reads the repository directly (`--path`, `--after`, `--before`, `--exclude`, positional pathspecs) instead of a `--log` file. See the README for the exact definition, known limitations, and measured runtime. ([#65](https://github.com/ethangardner/gomaat/issues/65))
- `bus-factor` subcommand: per entity, the fewest authors who together own more than 50% of its lines added, as `entity, bus-factor, top-owners, ownership`, sorted riskiest (`1`) first. ([#58](https://github.com/ethangardner/gomaat/issues/58))
- `knowledge-loss` subcommand: per entity, the share of lines added by authors listed in a `--former-authors` file (one name per line, optional `author` header, same conventions as the team-map CSV), as `entity, former-added, total-added, knowledge-loss`. Names are matched exactly, so add a `.mailmap` to the repo, which `generate-log` already applies, to collapse aliases first. ([#58](https://github.com/ethangardner/gomaat/issues/58))

### Changed

- `communication` breaks ties between pairs of equal strength by `author` then `peer` ascending, like every other analysis's name tie-break. Before, `author` sorted descending, so with `-r` the cutoff kept the reverse-alphabetical end of a tie.
- `generate-log`'s rev field now uses the full commit hash (`%H`) instead of the abbreviated `%h`, so `--ignore-revs-file` can match unambiguously. `Rev` is an opaque string everywhere it's consumed, so this only changes the value in output, not its meaning. Scripts that join `generate-log` or `identity` output against short hashes (e.g. from `git log --oneline`) need to switch to full hashes (`git log --format=%H`) or truncate the rev. ([#44](https://github.com/ethangardner/gomaat/issues/44))

### Fixed

- Input files that start with a UTF-8 byte order mark (as Excel's "CSV UTF-8" export writes) load correctly. Before, the mark stuck to the first value: the first `--former-authors` name never matched, so `knowledge-loss` under-reported, and a team map without a header row dropped the first author's commits from every `-p` analysis.
- Non-ASCII file names (e.g. `é.md`) appear as-is in every analysis instead of git's octal-escaped, quoted form (`"\303\251.md"`), and `--exclude` globs now match them. `cloc` no longer skips such files with an `lstat` error.
- `generate-log` and `rework` read the whole repository when git config sets `diff.relative`. Before, run with `--path` pointing at a subdirectory, they silently dropped every file outside it and stripped the directory from the remaining paths.
- `generate-log` and `rework` read the whole repository when `--path` points at a subdirectory and `--exclude` names a directory. Before, any directory exclude (even one matching nothing) silently limited the output to `--path`'s subdirectory, and the pattern was matched relative to that subdirectory instead of the repository root.
- `rework` no longer fails with `unexpected line in hunk` when git config sets `diff.interHunkContext`, which made git merge nearby hunks and add context lines between them.
- `coupling`, `entity-effort`, `communication` and `cloc` list rows that tie on their sort keys in a stable order (by name) instead of a random one. Before, the same command on the same log could order tied rows differently on each run, and with `-r` return a different set of rows when ties fell at the cutoff.
- The log parser trims stray carriage returns from the end of a commit header, so a log converted to CRLF line endings more than once no longer leaves a `\r` on the author name.
- Errors are printed once instead of twice. Cobra already reports the error with an `Error:` prefix above the usage text, and `Execute` was printing it a second time after the usage.

### Documentation

- The README's install commands download from the pinned `releases/download/v1.1.0/` URL instead of `releases/latest/download/`. The archive filename includes the version, so a `latest` link broke as soon as a newer release shipped.

## [v1.0.0] - 2026-09-05

### Changed

- Updated to Go 1.27.1. ([#38](https://github.com/ethangardner/gomaat/pull/38))

### Documentation

- Documented a recipe for tracking metrics (e.g. `statistics`, `summary`) over time by generating one log per period with `generate-log --after/--before` and combining the results. ([#37](https://github.com/ethangardner/gomaat/pull/37))

## [v0.1.0-alpha.7] - 2026-08-30

### Added

- `--version` flag reporting the built binary version. ([#13](https://github.com/ethangardner/gomaat/pull/13))
- `statistics` subcommand: descriptive statistics (count/min/q1/median/q3/max/mean/stddev) for core metrics such as files/lines per commit and revisions/authors/sum-of-coupling per entity. ([#15](https://github.com/ethangardner/gomaat/pull/15))
- `--format`/`-f json` output option, alongside the existing CSV output. ([#33](https://github.com/ethangardner/gomaat/pull/33))
- `--before` flag on `generate-log` to bound history by date. ([#29](https://github.com/ethangardner/gomaat/pull/29))

### Fixed

- `WriteJSON` now returns an error on a header/row width mismatch instead of silently producing malformed output. ([#35](https://github.com/ethangardner/gomaat/pull/35))

### Documentation

- Documented the `statistics` command and `--version` flag in the README. ([#36](https://github.com/ethangardner/gomaat/pull/36))

## [v0.1.0-alpha.6] - 2026-08-01

### Changed

- Improved `--exclude` filtering performance on large repositories. ([#12](https://github.com/ethangardner/gomaat/pull/12))

## [v0.1.0-alpha.5] - 2026-07-31

### Changed

- Internal readability refactor and Go-proverbs cleanup; no user-facing behavior change. ([#9](https://github.com/ethangardner/gomaat/pull/9), [#10](https://github.com/ethangardner/gomaat/pull/10), [#11](https://github.com/ethangardner/gomaat/pull/11))

## [v0.1.0-alpha.4] - 2026-06-29

### Changed

- Split each analysis into a compute step (`XXX`) and a format step (`FormatXXX`), separating typed results from CSV rendering. This is an internal Go API change for anyone importing `internal/analysis` directly; CLI behavior is unaffected. ([#1](https://github.com/ethangardner/gomaat/pull/1))
- Deduplicated shared logic across analysis and CLI code; no user-facing behavior change. ([#3](https://github.com/ethangardner/gomaat/pull/3), [#4](https://github.com/ethangardner/gomaat/pull/4), [#6](https://github.com/ethangardner/gomaat/pull/6), [#7](https://github.com/ethangardner/gomaat/pull/7), [#8](https://github.com/ethangardner/gomaat/pull/8))
- Added a CI workflow that dogfoods gomaat by running it against this repo's own history. ([#2](https://github.com/ethangardner/gomaat/pull/2))

## [v0.1.0-alpha.3] - 2026-06-11

### Fixed

- Made `cloc`-reported paths relative and had `cloc` locate the repository root correctly. ([43809c6](https://github.com/ethangardner/gomaat/commit/43809c65a44fd84892e12df5790a48be96a3c758), [6603d5e](https://github.com/ethangardner/gomaat/commit/6603d5ea54b4ccc4338deb32f3e50a8b2117f0be))
- Fixed log handling and error handling on Windows. ([4c04570](https://github.com/ethangardner/gomaat/commit/4c04570b98f146c71af25839faa5412429e57207))

## [v0.1.0-alpha.2] - 2026-05-13

### Added

- `cloc` subcommand, limited to git-tracked files. ([2555db7](https://github.com/ethangardner/gomaat/commit/2555db7a60030455eda69e1a29c7037377494754), [c4e2bb5](https://github.com/ethangardner/gomaat/commit/c4e2bb5eba5a0874fddf08a9f485c2a5dba31fac))

### Changed

- Standardized table formatting and adopted a global flag pattern shared across subcommands. ([b2b267c](https://github.com/ethangardner/gomaat/commit/b2b267c564425bb84e43b1374e975de0ebc33108), [0849c6e](https://github.com/ethangardner/gomaat/commit/0849c6e4edc2183e20c2fa36d56b8b3fa0385fb8))

## [v0.1.0-alpha] - 2026-05-11

### Added

- Initial Go port of [code-maat](https://github.com/adamtornhill/code-maat): `authors`, `revisions`, `summary`, `identity`, `abs-churn`, `author-churn`, `entity-churn`, `entity-ownership`, `main-dev`, `refactoring-main-dev`, `entity-effort`, `main-dev-by-revs`, `fragmentation`, `communication`, `age`, `coupling`, `soc`, and `generate-log`.
- `--exclude` glob filtering for `generate-log`.
- CI: linting and a goreleaser-based release workflow.

[Unreleased]: https://github.com/ethangardner/gomaat/compare/v2.0.0...HEAD
[v2.0.0]: https://github.com/ethangardner/gomaat/compare/v1.2.0...v2.0.0
[v1.2.0]: https://github.com/ethangardner/gomaat/compare/v1.1.0...v1.2.0
[v1.1.0]: https://github.com/ethangardner/gomaat/compare/v1.0.0...v1.1.0
[v1.0.0]: https://github.com/ethangardner/gomaat/compare/v0.1.0-alpha.7...v1.0.0
[v0.1.0-alpha.7]: https://github.com/ethangardner/gomaat/compare/v0.1.0-alpha.6...v0.1.0-alpha.7
[v0.1.0-alpha.6]: https://github.com/ethangardner/gomaat/compare/v0.1.0-alpha.5...v0.1.0-alpha.6
[v0.1.0-alpha.5]: https://github.com/ethangardner/gomaat/compare/v0.1.0-alpha.4...v0.1.0-alpha.5
[v0.1.0-alpha.4]: https://github.com/ethangardner/gomaat/compare/v0.1.0-alpha.3...v0.1.0-alpha.4
[v0.1.0-alpha.3]: https://github.com/ethangardner/gomaat/compare/v0.1.0-alpha.2...v0.1.0-alpha.3
[v0.1.0-alpha.2]: https://github.com/ethangardner/gomaat/compare/v0.1.0-alpha...v0.1.0-alpha.2
[v0.1.0-alpha]: https://github.com/ethangardner/gomaat/releases/tag/v0.1.0-alpha

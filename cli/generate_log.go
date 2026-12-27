package cli

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ethangardner/gomaat/v2/internal/loadfile"
	"github.com/ethangardner/gomaat/v2/internal/output"
	"github.com/ethangardner/gomaat/v2/internal/parser"
	"github.com/spf13/cobra"
)

func newGenerateLogCmd() *cobra.Command {
	var after string
	var before string
	var path string
	var excludes []string
	var excludeAuthors []string
	var ignoreRevsFile string
	var allRefs bool

	cmd := &cobra.Command{
		Use:   "generate-log",
		Short: "Generate a formatted log file from a git repository",
		Long: `Runs the git log command with the predefined options to generate a formatted log file.

Only commits reachable from HEAD are included, so check out the branch you want
to analyze. Pass --all to include every branch and tag.

--after includes its own day and --before doesn't, so back-to-back ranges that
share a date never count a commit twice. Days start at midnight UTC.

Examples:
  gomaat generate-log -o logfile.log
  gomaat generate-log --all -o logfile.log
  gomaat generate-log --after 2023-01-01 -o logfile.log
  gomaat generate-log --after 2023-01-01 --before 2024-01-01 -o logfile.log
  gomaat generate-log --path /path/to/repo --after 2022-06-01 -o logfile.log
  gomaat generate-log --exclude vendor/ --exclude '*.pb.go' -o logfile.log
  gomaat generate-log --exclude-author "dependabot[bot]" --exclude-author "renovate*" -o logfile.log
  gomaat generate-log --ignore-revs-file .git-blame-ignore-revs -o logfile.log`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateOutputFormat(); err != nil {
				return err
			}
			if outputFormat == "json" {
				return fmt.Errorf("--format (-f): generate-log writes raw git log text, not tabular data, so JSON output is not supported")
			}
			if err := rejectLogOnlyFlags(cmd.Name()); err != nil {
				return err
			}

			dateArgs, err := dateRangeArgs(after, before)
			if err != nil {
				return err
			}

			var ignoreRevs map[string]struct{}
			if ignoreRevsFile != "" {
				ignoreRevs, err = loadIgnoreRevs(ignoreRevsFile)
				if err != nil {
					return err
				}
			}

			filters := logFilters{
				Excludes:       excludes,
				ExcludeAuthors: excludeAuthors,
				IgnoreRevs:     ignoreRevs,
				AllRefs:        allRefs,
			}
			writeLog := func(dst io.Writer) error {
				return runGitLog(path, dateArgs, filters, dst)
			}
			if outFile == "" {
				return writeLog(os.Stdout)
			}
			if err := output.ReplaceFile(outFile, writeLog); err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "Log written to %s\n", outFile)
			return nil
		},
	}

	cmd.Flags().StringVar(&after, "after", "", "only include commits on or after this date (YYYY-MM-DD, UTC)")
	cmd.Flags().StringVar(&before, "before", "", "only include commits before this date, not including the day itself (YYYY-MM-DD, UTC)")
	cmd.Flags().StringVar(&path, "path", ".", "path to the git repository")
	cmd.Flags().StringArrayVar(&excludes, "exclude", nil, "exclude paths matching this pattern (repeatable, supports globs)")
	cmd.Flags().StringArrayVar(&excludeAuthors, "exclude-author", nil, "exclude commits by this author name (repeatable, case-sensitive; * is the only wildcard, so [bot] matches literally)")
	cmd.Flags().StringVar(&ignoreRevsFile, "ignore-revs-file", "", "drop commits listed in this file (one full SHA per line, '#' comments; same format as git blame --ignore-revs-file)")
	cmd.Flags().BoolVar(&allRefs, "all", false, "include commits from every branch and tag, not just those reachable from HEAD (stashes and notes are never included)")

	return cmd
}

// logFilters bundles the git-log filtering knobs runGitLog accepts beyond a
// plain path/date range. AllRefs reads every branch and tag instead of only
// HEAD's history.
type logFilters struct {
	Excludes       []string
	ExcludeAuthors []string
	IgnoreRevs     map[string]struct{}
	AllRefs        bool
}

// runGitLog runs git log against path, limited by dateArgs (see
// dateRangeArgs), and streams output to dst.
func runGitLog(path string, dateArgs []string, filters logFilters, dst io.Writer) error {
	gitArgs := []string{
		"log", "--numstat",
		"--date=short",
		// %aN (not %an) resolves the repo's .mailmap, so identities are
		// always collapsed when one exists; --use-mailmap would be a no-op.
		"--pretty=format:--%H--%ad--%aN",
		"--no-renames",
		"--no-merges",
	}
	// Without --all, git log reads HEAD. Naming HEAD explicitly would fail as
	// ambiguous in a repo that has a file called HEAD.
	if filters.AllRefs {
		// Git stores stashes and notes as commits under refs/. --exclude only
		// applies to an --all that comes after it.
		gitArgs = append(gitArgs, "--exclude=refs/stash", "--exclude=refs/notes/*", "--all")
	}
	gitArgs = append(gitArgs, dateArgs...)
	gitArgs = append(gitArgs, buildPathspecArgs(nil, filters.Excludes)...)

	return streamGit(path, gitArgs, func(stdout io.Reader) error {
		if len(filters.Excludes) > 0 || len(filters.ExcludeAuthors) > 0 || len(filters.IgnoreRevs) > 0 {
			return filterLog(stdout, dst, filters.Excludes, filters.ExcludeAuthors, filters.IgnoreRevs)
		}
		_, err := io.Copy(dst, stdout)
		return err
	})
}

// dateRangeArgs turns optional --after/--before values into git log flags
// covering midnight UTC on after up to, but not including, midnight UTC on
// before. It errors if either isn't a YYYY-MM-DD date.
//
// The limits are Unix timestamps because git fills in the current time of day
// for a bare date, and silently swaps in the current year for a date it can't
// represent, such as one before 1970.
func dateRangeArgs(after, before string) ([]string, error) {
	var args []string
	for _, limit := range []struct {
		name, value, gitFlag string
		offset               int64
	}{
		{"--after", after, "--max-age", 0},
		// --min-age keeps commits made exactly at the limit.
		{"--before", before, "--min-age", -1},
	} {
		if limit.value == "" {
			continue
		}
		t, err := parseDateFlag(limit.name, limit.value, time.Time{})
		if err != nil {
			return nil, err
		}
		// git misreads a negative age.
		args = append(args, fmt.Sprintf("%s=%d", limit.gitFlag, max(0, t.Unix()+limit.offset)))
	}
	return args, nil
}

// loadIgnoreRevs reads the commit hashes listed in the file at path. See
// readIgnoreRevs for the format.
func loadIgnoreRevs(path string) (map[string]struct{}, error) {
	return loadfile.Parse(path, "ignore-revs", readIgnoreRevs)
}

// readIgnoreRevs parses the format git blame --ignore-revs-file uses (git's
// fsck.skipList format): '#' starts a comment anywhere on a line, surrounding
// whitespace and blank lines are ignored, and what's left must be a full
// SHA-1 or SHA-256 hash. Hashes are lowercased to match generate-log's %H.
//
// It errors on anything else, as git does, instead of keeping an entry that
// can never match: an abbreviated hash would otherwise silently filter
// nothing.
func readIgnoreRevs(r io.Reader) (map[string]struct{}, error) {
	revs := map[string]struct{}{}
	scanner := bufio.NewScanner(r)
	for n := 1; scanner.Scan(); n++ {
		line, _, _ := strings.Cut(scanner.Text(), "#")
		rev := strings.ToLower(strings.TrimSpace(line))
		if rev == "" {
			continue
		}
		if !isFullHash(rev) {
			return nil, fmt.Errorf("ignore-revs file line %d: %q is not a full commit hash (40 or 64 hex characters, as in .git-blame-ignore-revs)", n, rev)
		}
		revs[rev] = struct{}{}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("reading ignore-revs file: %w", err)
	}
	return revs, nil
}

// isFullHash reports whether s is a full lowercase SHA-1 or SHA-256 hex hash.
func isFullHash(s string) bool {
	return (len(s) == 40 || len(s) == 64) && strings.Trim(s, "0123456789abcdef") == ""
}

// buildPathspecArgs builds the trailing "-- <pathspec>..." git arguments:
// includes limit the command to those paths, and directory excludes (those
// ending in "/", or "\" on Windows) become literal exclude pathspecs, with
// forward slashes like the paths git stores. Glob excludes are left to
// matchesExcludePattern, since git's glob semantics differ from ours. With
// excludes but no includes, the whole repo stands in so git has something to
// subtract from. Returns nil when there's nothing to restrict.
//
// Git reads pathspecs relative to the directory it runs in (-C <--path>), but
// for the log commands --path names the repository, and exclude patterns match
// paths from its root, so the default include and the excludes are anchored
// with :(top). Plain "." would silently narrow the output to --path's
// subdirectory, which only cloc wants. Includes keep git's meaning.
func buildPathspecArgs(includes, excludes []string) []string {
	var dirExcludes []string
	for _, pattern := range excludes {
		pattern = filepath.ToSlash(pattern)
		if strings.HasSuffix(pattern, "/") {
			dirExcludes = append(dirExcludes, ":(top,exclude,literal)"+pattern)
		}
	}
	if len(includes) == 0 && len(dirExcludes) == 0 {
		return nil
	}
	if len(includes) == 0 {
		includes = []string{":(top)"}
	}
	return slices.Concat([]string{"--"}, includes, dirExcludes)
}

// filterLog streams src to dst, dropping whole commits whose author matches
// excludeAuthors or whose rev appears in ignoreRevs, and dropping numstat
// lines under a kept commit that match excludes. Author and rev only appear
// on a commit's header line ("--<rev>--<date>--<author>"), so keep/drop is
// decided there (with the analyses' own parser.ParseHeader, so both read the
// same values) and applied to every following line until the next header —
// only one commit's worth of state is held at a time, never the whole log.
func filterLog(src io.Reader, dst io.Writer, excludes, excludeAuthors []string, ignoreRevs map[string]struct{}) error {
	reader := bufio.NewReader(src)
	keepCurrent := true
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := string(bytes.TrimRight(line, "\r\n"))
			if rev, _, author, ok := parser.ParseHeader(trimmed); ok {
				_, ignored := ignoreRevs[rev]
				keepCurrent = !ignored && !authorExcluded(author, excludeAuthors)
			}
			if keepCurrent && !numstatLineMatchesExclude(trimmed, excludes) {
				if _, writeErr := dst.Write(line); writeErr != nil {
					return writeErr
				}
			}
		}

		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func authorExcluded(author string, patterns []string) bool {
	for _, pattern := range patterns {
		if matchesAuthorPattern(author, pattern) {
			return true
		}
	}
	return false
}

// matchesAuthorPattern reports whether author matches pattern. Only '*' is
// treated as a wildcard (unlike path.Match's '?' and '[...]' character
// classes) because author display names commonly contain literal square
// brackets (e.g. GitHub's "dependabot[bot]"), which path.Match would
// otherwise try to interpret as a character class and fail to match.
func matchesAuthorPattern(author, pattern string) bool {
	if !strings.Contains(pattern, "*") {
		return author == pattern
	}
	segments := strings.Split(pattern, "*")
	if !strings.HasPrefix(author, segments[0]) {
		return false
	}
	author = author[len(segments[0]):]
	for _, seg := range segments[1 : len(segments)-1] {
		idx := strings.Index(author, seg)
		if idx < 0 {
			return false
		}
		author = author[idx+len(seg):]
	}
	return strings.HasSuffix(author, segments[len(segments)-1])
}

func numstatLineMatchesExclude(line string, excludes []string) bool {
	// numstat lines: "<added>\t<deleted>\t<path>"
	parts := strings.SplitN(line, "\t", 3)
	return len(parts) == 3 && pathMatchesAnyExclude(parts[2], excludes)
}

// matchesExcludePattern reports whether name, a slash-separated path from the
// repository root, matches an --exclude pattern: a prefix if the pattern ends
// in "/", otherwise a glob tried against the whole name and its last element.
// It uses path rather than filepath because on Windows filepath.Match doesn't
// treat "/" as a separator, so "gen/*.go" would also match "gen/sub/a.go".
// On Windows a backslash in pattern counts as "/", so it can't escape a glob
// character there. A malformed glob matches nothing.
func matchesExcludePattern(name, pattern string) bool {
	pattern = filepath.ToSlash(pattern)
	if strings.HasSuffix(pattern, "/") {
		return strings.HasPrefix(name, pattern)
	}
	if matched, _ := path.Match(pattern, name); matched {
		return true
	}
	matched, _ := path.Match(pattern, path.Base(name))
	return matched
}

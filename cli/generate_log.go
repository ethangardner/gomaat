package cli

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"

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
			if maxRows != 0 {
				return fmt.Errorf("--rows is not supported by %s, which writes a whole log", cmd.Name())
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
	cmd.Flags().BoolVar(&allRefs, "all", false, "include commits from every branch and tag, not just those reachable from HEAD (stashes, notes and other refs are never included)")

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
		// Given pathspecs, which directory excludes add, git otherwise skips
		// merged branches that left the remaining files unchanged.
		"--full-history",
	}
	// Without AllRefs, git log reads HEAD. Git's own --all would also read
	// stashes, notes and any other ref, such as a mirror clone's pull requests.
	if filters.AllRefs {
		// HEAD adds a detached checkout that no branch reaches.
		gitArgs = append(gitArgs, "--branches", "--tags", "--remotes", "HEAD")
	}
	gitArgs = append(gitArgs, dateArgs...)
	pathspecArgs := buildPathspecArgs(nil, filters.Excludes)
	if pathspecArgs == nil {
		// Without a separator, HEAD is ambiguous if a file has that name.
		pathspecArgs = []string{"--"}
	}
	gitArgs = append(gitArgs, pathspecArgs...)

	return streamGit(path, gitArgs, func(stdout io.Reader) error {
		if len(filters.Excludes) > 0 || len(filters.ExcludeAuthors) > 0 || len(filters.IgnoreRevs) > 0 {
			return filterLog(stdout, dst, filters.Excludes, filters.ExcludeAuthors, filters.IgnoreRevs)
		}
		_, err := io.Copy(dst, stdout)
		return err
	})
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

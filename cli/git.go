package cli

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// gitConfigOverrides pins git config settings that would otherwise let a
// user's config change the text gomaat parses. They're passed as -c options
// rather than command-line flags because every git version accepts -c and
// ignores keys it doesn't know, while flags like --no-relative need a recent
// git.
//
// diff.relative=false: with diff.relative set, git limits diff output to the
// working directory (--path) and strips its prefix from paths, silently
// dropping the rest of the repository.
//
// core.quotePath=false: by default git writes non-ASCII paths octal-escaped
// in quotes ("\303\251.md"). Paths containing a tab, newline, quote or
// backslash are still quoted, which gitdiff unquotes but the numstat parser
// doesn't.
//
// log.showRoot=true: with it off, git lists the first commit without the files
// it added.
var gitConfigOverrides = []string{
	"-c", "diff.relative=false",
	"-c", "core.quotePath=false",
	"-c", "log.showRoot=true",
}

// streamGit runs `git [config overrides] [-C dir] args...` and hands its
// stdout to consume as it is produced, so large outputs (e.g. full patch
// history) are never buffered whole. Errors name the git subcommand
// (args[0]). If consume fails, the git process is reaped and consume's error
// is returned; if git itself fails, the error carries its stderr and the full
// command line.
func streamGit(dir string, args []string, consume func(io.Reader) error) error {
	if len(args) == 0 {
		return errors.New("streamGit: no git arguments provided")
	}
	sub := args[0]
	if dir != "" {
		args = append([]string{"-C", dir}, args...)
	}
	args = slices.Concat(gitConfigOverrides, args)

	var stderr strings.Builder
	cmd := exec.Command("git", args...)
	cmd.Stderr = &stderr

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("creating git stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting git %s: %w", sub, err)
	}

	if err := consume(stdout); err != nil {
		_ = stdout.Close()
		_ = cmd.Wait()
		return fmt.Errorf("processing git %s output: %w", sub, err)
	}

	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("git %s failed: %w\n%s\nCommand: git %s", sub, err, strings.TrimSpace(stderr.String()), strings.Join(args, " "))
	}
	return nil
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

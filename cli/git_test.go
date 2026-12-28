package cli

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// gitRun runs git in dir with extra environment variables and returns its
// stdout, failing the test on error.
func gitRun(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.Output()
	if err != nil {
		var stderr []byte
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			stderr = exitErr.Stderr
		}
		t.Fatalf("git %v: %v\n%s", args, err, stderr)
	}
	return string(out)
}

// realTempDir returns t.TempDir() with symlinks and Windows short (8.3) names
// like RUNNER~1 expanded, so it compares equal to paths git reports (macOS's
// /var is a symlink to /private/var; Windows runners' temp dir uses a short
// name).
func realTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// initGitRepo creates an empty repo on branch main with a test identity.
func initGitRepo(t *testing.T, dir string) {
	t.Helper()
	gitRun(t, dir, nil, "init", "-b", "main")
	gitRun(t, dir, nil, "config", "user.email", "test@example.com")
	gitRun(t, dir, nil, "config", "user.name", "Test")
}

// writeRepoFile writes content to name (relative to dir), creating parent
// directories as needed.
func writeRepoFile(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

// commitAll stages everything and commits it. A non-empty date pins both the
// author and committer dates.
func commitAll(t *testing.T, dir, msg, date string) {
	t.Helper()
	var env []string
	if date != "" {
		env = []string{"GIT_AUTHOR_DATE=" + date, "GIT_COMMITTER_DATE=" + date}
	}
	gitRun(t, dir, nil, "add", "-A")
	gitRun(t, dir, env, "commit", "-m", msg)
}

func TestStreamGitEmptyArgs(t *testing.T) {
	err := streamGit("", nil, func(io.Reader) error { return nil })
	assertErrContains(t, err, "no git arguments provided")
}

func TestStreamGitPassesStdout(t *testing.T) {
	var got string
	err := streamGit("", []string{"--version"}, func(r io.Reader) error {
		b, err := io.ReadAll(r)
		got = string(b)
		return err
	})
	if err != nil {
		t.Fatalf("streamGit: %v", err)
	}
	if !strings.HasPrefix(got, "git version") {
		t.Errorf("got %q, want git version output", got)
	}
}

func TestStreamGitCommandFailure(t *testing.T) {
	dir := t.TempDir() // not a repo
	err := streamGit(dir, []string{"log"}, func(r io.Reader) error {
		_, err := io.Copy(io.Discard, r)
		return err
	})
	if err == nil {
		t.Fatal("expected error outside a git repo, got nil")
	}
	for _, want := range []string{"git log failed", "not a git repository", "Command: git " + strings.Join(gitConfigOverrides, " ") + " -C " + dir + " log"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
}

func TestStreamGitConsumerError(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	for i := range 50 {
		writeRepoFile(t, dir, "f.txt", strings.Repeat("line\n", i+1))
		commitAll(t, dir, "c", "")
	}

	boom := errors.New("boom")
	err := streamGit(dir, []string{"log", "-p"}, func(io.Reader) error { return boom })
	if !errors.Is(err, boom) || !strings.Contains(err.Error(), "processing git log output") {
		t.Errorf("got %v, want %v", err, boom)
	}
}

// The window covers midnight UTC on --after up to, but not including, midnight
// UTC on --before, whatever the local time zone. git's own --before includes
// the boundary second and swaps in the current year for a date before 1970, so
// both need a case.
func TestDateFilters(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	for _, c := range []struct{ file, date string }{
		{"a.go", "2022-01-01T23:59:59Z"},
		{"b.go", "2022-01-02T00:00:00Z"},
		{"c.go", "2022-01-02T23:59:59Z"},
		{"d.go", "2022-01-03T00:00:00Z"},
	} {
		writeRepoFile(t, dir, c.file, "content\n")
		commitAll(t, dir, "add "+c.file, c.date)
	}

	tests := []struct {
		name  string
		flags map[string]string
		want  []string
	}{
		{"after includes its own day", map[string]string{"after": "2022-01-02"}, []string{"b.go", "c.go", "d.go"}},
		{"before excludes its own day", map[string]string{"before": "2022-01-03"}, []string{"a.go", "b.go", "c.go"}},
		{"adjacent windows don't overlap", map[string]string{"after": "2022-01-02", "before": "2022-01-03"}, []string{"b.go", "c.go"}},
		{"after a pre-1970 date", map[string]string{"after": "1900-01-01"}, []string{"a.go", "b.go", "c.go", "d.go"}},
		{"before a pre-1970 date", map[string]string{"before": "1900-01-01"}, nil},
	}
	commands := []struct {
		name  string
		files func(t *testing.T, dir string, flags map[string]string) []string
	}{
		{"generate-log", generateLogFiles},
		{"rework", reworkFiles},
	}
	// TZ sets git's zone, but Go can't parse these POSIX strings, and reads TZ
	// only once, so time.Local has to be set separately.
	for _, zone := range []struct {
		tz    string
		local *time.Location
	}{
		{"EST5", time.FixedZone("EST", -5*60*60)},
		{"JST-9", time.FixedZone("JST", 9*60*60)},
	} {
		for _, c := range commands {
			for _, tt := range tests {
				t.Run(zone.tz+"/"+c.name+"/"+tt.name, func(t *testing.T) {
					t.Setenv("TZ", zone.tz)
					origLocal := time.Local
					t.Cleanup(func() { time.Local = origLocal })
					time.Local = zone.local
					if got := c.files(t, dir, tt.flags); !slices.Equal(got, tt.want) {
						t.Errorf("files = %v, want %v", got, tt.want)
					}
				})
			}
		}
	}
}

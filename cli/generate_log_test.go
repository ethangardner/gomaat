package cli

import (
	"bytes"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/ethangardner/gomaat/v2/internal/parser"
	"github.com/ethangardner/gomaat/v2/internal/testhelpers"
)

// On Windows "\" in an --exclude pattern is a path separator. Elsewhere it's a
// glob escape and a legal file name character, so it must be left alone.
const backslashSeparates = runtime.GOOS == "windows"

func TestMatchesExcludePattern(t *testing.T) {
	tests := []struct {
		path    string
		pattern string
		want    bool
	}{
		{"vendor/github.com/foo/bar.go", "vendor/", true},
		{"vendor/foo.go", "vendor/", true},
		{"src/vendor/foo.go", "vendor/", false},
		{"src/api/types.pb.go", "*.pb.go", true},
		{"src/api/types.go", "*.pb.go", false},
		{"src/generated/types.pb.go", "src/generated/*.pb.go", true},
		{"src/other/types.pb.go", "src/generated/*.pb.go", false},
		// "*" must stop at "/" on Windows too, where the OS separator differs.
		{"src/generated/deep/types.pb.go", "src/generated/*.pb.go", false},
		{"go.sum", "go.sum", true},
		{"go.mod", "go.sum", false},
		{"vendor/foo.go", `vendor\`, backslashSeparates},
		{"src/generated/types.pb.go", `src\generated\*.pb.go`, backslashSeparates},
		{"src/generated/deep/types.pb.go", `src\generated\*.pb.go`, false},
		{"src/*.go", `src/\*.go`, !backslashSeparates},
	}

	for _, tt := range tests {
		got := matchesExcludePattern(tt.path, tt.pattern)
		if got != tt.want {
			t.Errorf("matchesExcludePattern(%q, %q) = %v, want %v", tt.path, tt.pattern, got, tt.want)
		}
	}
}

func TestBuildPathspecArgs(t *testing.T) {
	var backslashDirArgs []string
	if backslashSeparates {
		backslashDirArgs = []string{"--", ":(top)", ":(top,exclude,literal)src/gen/"}
	}

	tests := []struct {
		name     string
		includes []string
		excludes []string
		want     []string
	}{
		{"nil excludes", nil, nil, nil},
		{"empty excludes", nil, []string{}, nil},
		{"only glob patterns", nil, []string{"*.pb.go"}, nil},
		{"single dir pattern", nil, []string{"vendor/"}, []string{"--", ":(top)", ":(top,exclude,literal)vendor/"}},
		{
			"multiple dir patterns",
			nil,
			[]string{"vendor/", "data/"},
			[]string{"--", ":(top)", ":(top,exclude,literal)vendor/", ":(top,exclude,literal)data/"},
		},
		{
			"mixed dir and glob patterns",
			nil,
			[]string{"vendor/", "*.pb.go"},
			[]string{"--", ":(top)", ":(top,exclude,literal)vendor/"},
		},
		{"backslash dir pattern", nil, []string{`src\gen\`}, backslashDirArgs},
		{"includes only", []string{"src/a.go"}, nil, []string{"--", "src/a.go"}},
		{"includes with only glob excludes", []string{"src/"}, []string{"*.pb.go"}, []string{"--", "src/"}},
		{
			"includes replace the default :(top) when excluding",
			[]string{"src/", "cmd/"},
			[]string{"src/gen/"},
			[]string{"--", "src/", "cmd/", ":(top,exclude,literal)src/gen/"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildPathspecArgs(tt.includes, tt.excludes)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("buildPathspecArgs(%v, %v) = %v, want %v", tt.includes, tt.excludes, got, tt.want)
			}
		})
	}
}

func TestRunGitLogExcludesDirectory(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	writeRepoFile(t, dir, "data/big.csv", "a,b,c\n")
	writeRepoFile(t, dir, "src_main.go", "package main\n")
	commitAll(t, dir, "initial", "")

	var out bytes.Buffer
	if err := runGitLog(dir, nil, logFilters{Excludes: []string{"data/"}}, &out); err != nil {
		t.Fatalf("runGitLog: %v", err)
	}

	result := out.String()
	if !strings.Contains(result, "src_main.go") {
		t.Errorf("expected src_main.go in output, got:\n%s", result)
	}
	if strings.Contains(result, "data/") || strings.Contains(result, "big.csv") {
		t.Errorf("expected data/ to be excluded from output, got:\n%s", result)
	}
}

func TestRunGitLogExcludesMergeCommits(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)

	writeRepoFile(t, dir, "main.go", "package main\n")
	commitAll(t, dir, "initial", "")

	gitRun(t, dir, nil, "checkout", "-b", "feature")
	writeRepoFile(t, dir, "feature.go", "package main\n")
	commitAll(t, dir, "add feature", "")

	gitRun(t, dir, nil, "checkout", "main")
	writeRepoFile(t, dir, "other.go", "package main\n")
	commitAll(t, dir, "add other", "")

	gitRun(t, dir, nil, "merge", "feature", "--no-ff", "-m", "merge feature")

	mergeHeader := "--" + strings.TrimSpace(gitRun(t, dir, nil, "rev-parse", "HEAD")) + "--"

	var out bytes.Buffer
	if err := runGitLog(dir, nil, logFilters{}, &out); err != nil {
		t.Fatalf("runGitLog: %v", err)
	}

	result := out.String()
	if strings.Contains(result, mergeHeader) {
		t.Errorf("expected merge commit %q to be excluded, got:\n%s", mergeHeader, result)
	}
	for _, want := range []string{"main.go", "feature.go", "other.go"} {
		if !strings.Contains(result, want) {
			t.Errorf("expected %q from a regular commit in output, got:\n%s", want, result)
		}
	}
}

// generateLogFiles runs generate-log against the repo at dir with extra flags
// and returns the sorted path of every file change in the log it wrote.
func generateLogFiles(t *testing.T, dir string, flags map[string]string) []string {
	t.Helper()
	resetFlags(t)
	outFile = filepath.Join(t.TempDir(), "out.log")
	all := map[string]string{"path": dir}
	maps.Copy(all, flags)
	if err := runCmd(t, newGenerateLogCmd(), all); err != nil {
		t.Fatalf("generate-log: %v", err)
	}

	commits, err := parser.ParseFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, c := range commits {
		files = append(files, c.Entity)
	}
	slices.Sort(files)
	return files
}

// Each ref in refs is the only one that reaches its commit, so --all has to
// cover branches, tags and remote-tracking branches separately. The stash holds
// both a staged change and an untracked file because git records them as
// separate commits.
func TestGenerateLogRefSelection(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	commitFiles(t, dir, "main.go")

	refs := map[string]string{
		"branch.go": "refs/heads/other",
		"remote.go": "refs/remotes/origin/x",
		"tag.go":    "refs/tags/v1",
	}
	for file, ref := range refs {
		gitRun(t, dir, nil, "checkout", "--detach", "main")
		commitFiles(t, dir, file)
		gitRun(t, dir, nil, "update-ref", ref, "HEAD")
	}
	gitRun(t, dir, nil, "checkout", "main")

	gitRun(t, dir, nil, "notes", "add", "-m", "note")
	gitRun(t, dir, nil, "notes", "--ref=ci/build", "add", "-m", "nested note")

	writeRepoFile(t, dir, "main.go", "staged change\n")
	gitRun(t, dir, nil, "add", "main.go")
	writeRepoFile(t, dir, "untracked.go", "content\n")
	gitRun(t, dir, nil, "stash", "-u")

	tests := []struct {
		name  string
		flags map[string]string
		want  []string
	}{
		{"default reads HEAD", nil, []string{"main.go"}},
		{"--all adds other branches and tags", map[string]string{"all": "true"}, []string{"branch.go", "main.go", "remote.go", "tag.go"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := generateLogFiles(t, dir, tt.flags)
			if !slices.Equal(got, tt.want) {
				t.Errorf("files in log = %v, want %v", got, tt.want)
			}
		})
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

// A bad date has to fail before --outfile is created, so a typo doesn't empty
// an existing log.
func TestGenerateLogRejectsBadDates(t *testing.T) {
	for _, flag := range []string{"after", "before"} {
		for _, value := range []string{"notadate", "2023-13-45", "2023-02-30"} {
			t.Run(flag+"="+value, func(t *testing.T) {
				resetFlags(t)
				outFile = testhelpers.WriteTempFile(t, "existing.log", "keep me")

				err := runCmd(t, newGenerateLogCmd(), map[string]string{"path": t.TempDir(), flag: value})
				assertErrContains(t, err, "--"+flag+": expected YYYY-MM-DD")
				if got := readOutputFile(t, outFile); got != "keep me" {
					t.Errorf("existing output file changed to %q", got)
				}
			})
		}
	}
}

func TestFilterExcludes(t *testing.T) {
	input := strings.Join([]string{
		"--abc123--2024-01-15--Alice",
		"5\t3\tsrc/foo.go",
		"2\t1\tvendor/github.com/lib/lib.go",
		"1\t0\tsrc/types.pb.go",
		"",
		"--def456--2024-02-01--Bob",
		"3\t2\tsrc/bar.go",
		"4\t0\tsrc/api/gen.pb.go",
		"",
	}, "\n")

	var out bytes.Buffer
	if err := filterLog(strings.NewReader(input), &out, []string{"vendor/", "*.pb.go"}, nil, nil); err != nil {
		t.Fatalf("filterLog: %v", err)
	}
	result := out.String()

	kept := []string{"src/foo.go", "src/bar.go", "--abc123", "--def456"}
	for _, s := range kept {
		if !strings.Contains(result, s) {
			t.Errorf("expected %q to be kept in output, but it was removed:\n%s", s, result)
		}
	}

	removed := []string{"vendor/github.com/lib/lib.go", "src/types.pb.go", "src/api/gen.pb.go"}
	for _, s := range removed {
		if strings.Contains(result, s) {
			t.Errorf("expected %q to be excluded from output, but it was kept:\n%s", s, result)
		}
	}
}

func TestFilterExcludesNoPatterns(t *testing.T) {
	input := "5\t3\tvendor/foo.go\n"
	var out bytes.Buffer
	if err := filterLog(strings.NewReader(input), &out, nil, nil, nil); err != nil {
		t.Fatalf("filterLog: %v", err)
	}
	if out.String() != input {
		t.Errorf("filterLog with no patterns should return input unchanged")
	}
}

func TestNumstatLineMatchesExclude(t *testing.T) {
	tests := []struct {
		line     string
		excludes []string
		want     bool
	}{
		{"5\t3\tvendor/foo.go", []string{"vendor/"}, true},
		{"5\t3\tsrc/foo.go", []string{"vendor/"}, false},
		// commit header lines are never excluded
		{"--abc--2024-01-01--Alice", []string{"vendor/"}, false},
		// blank lines are never excluded
		{"", []string{"vendor/"}, false},
	}

	for _, tt := range tests {
		got := numstatLineMatchesExclude(tt.line, tt.excludes)
		if got != tt.want {
			t.Errorf("numstatLineMatchesExclude(%q, %v) = %v, want %v", tt.line, tt.excludes, got, tt.want)
		}
	}
}

func TestFilterExcludesStreamPreservesLineEndings(t *testing.T) {
	for name, eol := range map[string]string{"LF": "\n", "CRLF": "\r\n"} {
		t.Run(name, func(t *testing.T) {
			input := "1\t0\tvendor/foo.go" + eol + "2\t0\tsrc/keep.go" + eol

			var out bytes.Buffer
			if err := filterLog(strings.NewReader(input), &out, []string{"vendor/"}, nil, nil); err != nil {
				t.Fatalf("filterLog: %v", err)
			}

			if want := "2\t0\tsrc/keep.go" + eol; out.String() != want {
				t.Fatalf("got %q, want %q", out.String(), want)
			}
		})
	}
}

func TestFilterExcludesStreamWriterError(t *testing.T) {
	err := filterLog(strings.NewReader("1\t0\tsrc/keep.go\n"), errWriter{}, nil, nil, nil)
	if err == nil {
		t.Fatal("expected writer error, got nil")
	}
}

type errWriter struct{}

func (errWriter) Write(_ []byte) (int, error) {
	return 0, io.ErrClosedPipe
}

func TestFilterExcludesStreamReaderError(t *testing.T) {
	err := filterLog(errReader{}, &bytes.Buffer{}, nil, nil, nil)
	if err == nil {
		t.Fatal("expected reader error, got nil")
	}
}

type errReader struct{}

func (errReader) Read(_ []byte) (int, error) {
	return 0, io.ErrUnexpectedEOF
}

func TestFilterLogExcludesAuthor(t *testing.T) {
	input := strings.Join([]string{
		"--aaa111--2024-01-15--Alice",
		"5\t3\tsrc/foo.go",
		"",
		"--bbb222--2024-02-01--dependabot[bot]",
		"3\t2\tgo.mod",
		"",
		"--ccc333--2024-03-01--renovate-bot",
		"1\t1\tgo.sum",
		"",
	}, "\n")

	var out bytes.Buffer
	if err := filterLog(strings.NewReader(input), &out, nil, []string{"dependabot[bot]", "renovate*"}, nil); err != nil {
		t.Fatalf("filterLog: %v", err)
	}
	result := out.String()

	if !strings.Contains(result, "Alice") || !strings.Contains(result, "src/foo.go") {
		t.Errorf("expected Alice's commit to be kept, got:\n%s", result)
	}
	for _, s := range []string{"dependabot", "go.mod", "renovate-bot", "go.sum"} {
		if strings.Contains(result, s) {
			t.Errorf("expected %q to be excluded from output, but it was kept:\n%s", s, result)
		}
	}
}

func TestFilterLogIgnoresRevs(t *testing.T) {
	input := strings.Join([]string{
		"--aaa111--2024-01-15--Alice",
		"5\t3\tsrc/foo.go",
		"",
		"--bbb222--2024-02-01--Bob",
		"3\t2\tsrc/bar.go",
		"",
	}, "\n")

	var out bytes.Buffer
	if err := filterLog(strings.NewReader(input), &out, nil, nil, map[string]struct{}{"bbb222": {}}); err != nil {
		t.Fatalf("filterLog: %v", err)
	}
	result := out.String()

	if !strings.Contains(result, "src/foo.go") {
		t.Errorf("expected src/foo.go (kept commit) in output, got:\n%s", result)
	}
	if strings.Contains(result, "src/bar.go") || strings.Contains(result, "Bob") {
		t.Errorf("expected the ignored-rev commit to be excluded, got:\n%s", result)
	}
}

func TestFilterLogCombinesAllFilters(t *testing.T) {
	input := strings.Join([]string{
		"--aaa111--2024-01-15--Alice",
		"5\t3\tsrc/foo.go",
		"2\t1\tvendor/lib.go",
		"",
		"--bbb222--2024-02-01--dependabot[bot]",
		"3\t2\tgo.mod",
		"",
		"--ccc333--2024-03-01--Bob",
		"1\t1\tsrc/bar.go",
		"",
	}, "\n")

	var out bytes.Buffer
	err := filterLog(strings.NewReader(input), &out,
		[]string{"vendor/"},
		[]string{"dependabot*"},
		map[string]struct{}{"ccc333": {}},
	)
	if err != nil {
		t.Fatalf("filterLog: %v", err)
	}
	result := out.String()

	if !strings.Contains(result, "src/foo.go") {
		t.Errorf("expected src/foo.go to be kept, got:\n%s", result)
	}
	for _, s := range []string{"vendor/lib.go", "dependabot", "go.mod", "Bob", "src/bar.go"} {
		if strings.Contains(result, s) {
			t.Errorf("expected %q to be excluded from output, but it was kept:\n%s", s, result)
		}
	}
}

func TestMatchesAuthorPattern(t *testing.T) {
	tests := []struct {
		author  string
		pattern string
		want    bool
	}{
		{"dependabot[bot]", "dependabot[bot]", true},
		{"renovate-bot", "renovate*", true},
		{"Alice", "renovate*", false},
		{"alice", "Alice", false}, // case-sensitive
		{"abc", "a*b*c", true},
		{"a-b-c", "a*b*c", true},
		{"a-c", "a*b*c", false},
		{"ab", "a*b*b", false}, // one "b" can't match both segments
	}

	for _, tt := range tests {
		got := matchesAuthorPattern(tt.author, tt.pattern)
		if got != tt.want {
			t.Errorf("matchesAuthorPattern(%q, %q) = %v, want %v", tt.author, tt.pattern, got, tt.want)
		}
	}
}

func TestLoadIgnoreRevs(t *testing.T) {
	sha1 := strings.Repeat("a", 40)
	path := filepath.Join(t.TempDir(), "ignore-revs")
	if err := os.WriteFile(path, []byte("# a comment\n"+sha1+"\n"), 0644); err != nil {
		t.Fatal(err)
	}

	revs, err := loadIgnoreRevs(path)
	if err != nil {
		t.Fatalf("loadIgnoreRevs: %v", err)
	}
	if want := map[string]struct{}{sha1: {}}; !reflect.DeepEqual(revs, want) {
		t.Errorf("loadIgnoreRevs() = %v, want %v", revs, want)
	}
}

// readIgnoreRevs follows git's fsck.skipList format, which
// git blame --ignore-revs-file uses: '#' starts a comment anywhere on a line,
// surrounding whitespace and blank lines are ignored, and anything left must
// be a full SHA-1 or SHA-256 hash.
func TestReadIgnoreRevs(t *testing.T) {
	sha1 := strings.Repeat("a", 40)
	sha256 := strings.Repeat("b", 64)

	tests := []struct {
		name    string
		input   string
		want    map[string]struct{}
		wantErr string
	}{
		{"full hashes", sha1 + "\n" + sha256 + "\n", map[string]struct{}{sha1: {}, sha256: {}}, ""},
		{"comments and blank lines", "# header\n\n  \n" + sha1 + "\n", map[string]struct{}{sha1: {}}, ""},
		{"trailing comment", sha1 + " # reformat\n", map[string]struct{}{sha1: {}}, ""},
		{"surrounding whitespace", "\t" + sha1 + "  \r\n", map[string]struct{}{sha1: {}}, ""},
		{"uppercase is lowered to match git log", strings.ToUpper(sha1) + "\n", map[string]struct{}{sha1: {}}, ""},
		{"abbreviated hash", sha1 + "\na4e4bab\n", nil, `line 2: "a4e4bab" is not a full commit hash`},
		{"not hex", strings.Repeat("g", 40) + "\n", nil, "line 1: "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := readIgnoreRevs(strings.NewReader(tt.input))
			if tt.wantErr != "" {
				assertErrContains(t, err, tt.wantErr)
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestReadIgnoreRevsReadError(t *testing.T) {
	_, err := readIgnoreRevs(iotest.ErrReader(errors.New("boom")))
	assertErrContains(t, err, "reading ignore-revs file")
}

func TestLoadIgnoreRevsMissingFile(t *testing.T) {
	_, err := loadIgnoreRevs(filepath.Join(t.TempDir(), "does-not-exist"))
	if err == nil {
		t.Fatal("expected error for missing ignore-revs file, got nil")
	}
}

// %aN resolves .mailmap on its own, so no flag is needed to collapse identities.
func TestRunGitLogAppliesMailmap(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)

	writeRepoFile(t, dir, ".mailmap", "Real Name <real@example.com> Test <test@example.com>\n")
	commitAll(t, dir, "add mailmap", "")
	commitFiles(t, dir, "main.go")

	var out bytes.Buffer
	if err := runGitLog(dir, nil, logFilters{}, &out); err != nil {
		t.Fatalf("runGitLog: %v", err)
	}

	if !strings.Contains(out.String(), "Real Name") {
		t.Errorf("expected mailmap-resolved author 'Real Name' in output, got:\n%s", out.String())
	}
	if strings.Contains(out.String(), "--Test\n") {
		t.Errorf("expected raw author 'Test' to be resolved away, got:\n%s", out.String())
	}
}

// diff.relative would limit the log to --path's subdirectory and strip its
// prefix from paths; --path names the repository, so the whole repo is wanted.
func TestRunGitLogIgnoresUserDiffRelativeConfig(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	gitRun(t, dir, nil, "config", "diff.relative", "true")
	writeRepoFile(t, dir, "top.go", "package main\n")
	writeRepoFile(t, dir, filepath.Join("sub", "a.go"), "package sub\n")
	commitAll(t, dir, "add", "")

	var out bytes.Buffer
	if err := runGitLog(filepath.Join(dir, "sub"), nil, logFilters{}, &out); err != nil {
		t.Fatalf("runGitLog: %v", err)
	}

	for _, want := range []string{"\ttop.go\n", "\tsub/a.go\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("expected %q in output, got:\n%s", want, out.String())
		}
	}
}

// By default git writes non-ASCII paths octal-escaped in quotes
// ("\303\251.md"), which every analysis would report verbatim and which
// --exclude globs can't match.
func TestRunGitLogWritesNonASCIIPathsUnquoted(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	writeRepoFile(t, dir, "é.md", "x\n")
	writeRepoFile(t, dir, "main.go", "package main\n")
	commitAll(t, dir, "add", "")

	var out bytes.Buffer
	if err := runGitLog(dir, nil, logFilters{}, &out); err != nil {
		t.Fatalf("runGitLog: %v", err)
	}
	if !strings.Contains(out.String(), "\té.md\n") {
		t.Errorf("expected unquoted é.md in output, got:\n%s", out.String())
	}

	out.Reset()
	if err := runGitLog(dir, nil, logFilters{Excludes: []string{"*.md"}}, &out); err != nil {
		t.Fatalf("runGitLog: %v", err)
	}
	if strings.Contains(out.String(), ".md") {
		t.Errorf("expected --exclude '*.md' to drop é.md, got:\n%s", out.String())
	}
}

// Git reads pathspecs relative to -C <--path>, but --path names the whole
// repository and --exclude patterns match paths from its root, so a directory
// exclude must neither narrow the log to --path's subdirectory nor be read
// relative to it.
func TestRunGitLogExcludeFromSubdirectoryPath(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	writeRepoFile(t, dir, "top.go", "package main\n")
	writeRepoFile(t, dir, filepath.Join("sub", "a.go"), "package sub\n")
	writeRepoFile(t, dir, filepath.Join("vendor", "v.go"), "package vendor\n")
	commitAll(t, dir, "add", "")

	var out bytes.Buffer
	filters := logFilters{Excludes: []string{"vendor/"}}
	if err := runGitLog(filepath.Join(dir, "sub"), nil, filters, &out); err != nil {
		t.Fatalf("runGitLog: %v", err)
	}

	for _, want := range []string{"\ttop.go\n", "\tsub/a.go\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("expected %q in output, got:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "vendor/v.go") {
		t.Errorf("expected vendor/v.go to be excluded, got:\n%s", out.String())
	}
}

func TestGenerateLogAppliesCommitFilters(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	for _, author := range []string{"Alice", "Bob"} {
		gitRun(t, dir, nil, "config", "user.name", author)
		commitFiles(t, dir, author+".go")
	}
	bobsRev := gitRun(t, dir, nil, "rev-parse", "HEAD")

	tests := []struct {
		name, flag, value string
		want              []string
	}{
		{"unmatched author keeps every commit", "exclude-author", "nobody-matches-this", []string{"Alice.go", "Bob.go"}},
		{"excluded author", "exclude-author", "Bob", []string{"Alice.go"}},
		{"ignored rev", "ignore-revs-file", testhelpers.WriteTempFile(t, "ignore-revs", bobsRev), []string{"Alice.go"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := generateLogFiles(t, dir, map[string]string{tt.flag: tt.value})
			if !slices.Equal(got, tt.want) {
				t.Errorf("files in log = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGenerateLogRunEIgnoreRevsFileError(t *testing.T) {
	resetFlags(t)
	dir := t.TempDir()
	initGitRepo(t, dir)
	commitFiles(t, dir, "keep.go")

	flags := map[string]string{"path": dir, "ignore-revs-file": filepath.Join(dir, "does-not-exist")}
	err := runCmd(t, newGenerateLogCmd(), flags)
	assertErrContains(t, err, "ignore-revs file")
}

func TestGenerateLogRejectsNonCSVFormat(t *testing.T) {
	for _, format := range []string{"json", "yaml"} {
		resetFlags(t)
		outputFormat = format

		cmd := newGenerateLogCmd()
		err := cmd.RunE(cmd, nil)
		assertErrContains(t, err, "--format")
	}
}

func initGenLogRepo(t *testing.T, dir string) {
	t.Helper()
	initGitRepo(t, dir)
	commitFiles(t, dir, "main.go")
}

func TestGenerateLogRunEWritesToFile(t *testing.T) {
	resetFlags(t)
	dir := t.TempDir()
	initGenLogRepo(t, dir)
	outFile = filepath.Join(t.TempDir(), "out.log")

	if err := runCmd(t, newGenerateLogCmd(), map[string]string{"path": dir}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(readOutputFile(t, outFile), "main.go") {
		t.Errorf("expected main.go in output file")
	}
}

func TestGenerateLogRunEPropagatesRunGitLogError(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, dir string)
	}{
		{"not a git repo", func(*testing.T, string) {}},
		{"repo with no commits", initGitRepo},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resetFlags(t)
			dir := t.TempDir()
			tt.setup(t, dir)
			outFile = testhelpers.WriteTempFile(t, "out.log", "previous log")

			err := runCmd(t, newGenerateLogCmd(), map[string]string{"path": dir})
			assertErrContains(t, err, "git log failed")
			if got := readOutputFile(t, outFile); got != "previous log" {
				t.Errorf("output file = %q, want the previous log kept", got)
			}
		})
	}
}

func TestRunGitLogStartFailsWithoutGitBinary(t *testing.T) {
	t.Setenv("PATH", "")

	err := runGitLog(".", nil, logFilters{}, io.Discard)
	assertErrContains(t, err, "starting git log")
}

func TestRunGitLogWriteError(t *testing.T) {
	dir := t.TempDir()
	initGenLogRepo(t, dir)

	err := runGitLog(dir, nil, logFilters{}, errWriter{})
	assertErrContains(t, err, "processing git log output")
}

func TestGenerateLogRunEBadOutputPath(t *testing.T) {
	resetFlags(t)
	dir := t.TempDir()
	initGenLogRepo(t, dir)
	outFile = filepath.Join(t.TempDir(), "does-not-exist", "out.log")

	err := runCmd(t, newGenerateLogCmd(), map[string]string{"path": dir})
	assertErrContains(t, err, "creating output file")
}

package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hhatto/gocloc"

	"github.com/ethangardner/gomaat/v2/internal/testhelpers"
)

type fileSpec struct {
	path, lang             string
	code, comments, blanks int32
}

func buildResult(specs ...fileSpec) *gocloc.Result {
	langs := map[string]*gocloc.Language{}
	files := map[string]*gocloc.ClocFile{}
	total := &gocloc.Language{Name: "TOTAL"}
	for _, s := range specs {
		if langs[s.lang] == nil {
			langs[s.lang] = &gocloc.Language{Name: s.lang}
		}
		l := langs[s.lang]
		l.Files = append(l.Files, s.path)
		l.Code += s.code
		l.Comments += s.comments
		l.Blanks += s.blanks
		files[s.path] = &gocloc.ClocFile{Name: s.path, Lang: s.lang, Code: s.code, Comments: s.comments, Blanks: s.blanks}
		total.Code += s.code
		total.Comments += s.comments
		total.Blanks += s.blanks
		total.Total++
	}
	return &gocloc.Result{Total: total, Languages: langs, Files: files}
}

func checkHeader(t *testing.T, row, want []string) {
	t.Helper()
	if len(row) != len(want) {
		t.Fatalf("header length: got %d, want %d", len(row), len(want))
	}
	for i, col := range want {
		if row[i] != col {
			t.Errorf("header[%d]: got %q, want %q", i, row[i], col)
		}
	}
}

func runClocAnalysis(t *testing.T, dir string) *gocloc.Result {
	t.Helper()
	result, err := newClocProcessor().Analyze([]string{dir})
	if err != nil {
		t.Fatalf("gocloc Analyze: %v", err)
	}
	return result
}

func TestPathMatchesAnyExclude(t *testing.T) {
	tests := []struct {
		path     string
		excludes []string
		want     bool
	}{
		{"vendor/foo.go", []string{"vendor/"}, true},
		{"src/foo.go", []string{"vendor/"}, false},
		{"src/foo.pb.go", []string{"*.pb.go"}, true},
		{"src/foo.go", []string{"*.pb.go"}, false},
		{"src/foo.go", []string{}, false},
		{"vendor/foo.go", []string{"*.pb.go", "vendor/"}, true},
		{"src/foo.pb.go", []string{"*.pb.go", "vendor/"}, true},
		{"src/foo.go", []string{"*.pb.go", "vendor/"}, false},
	}

	for _, tt := range tests {
		got := pathMatchesAnyExclude(tt.path, tt.excludes)
		if got != tt.want {
			t.Errorf("pathMatchesAnyExclude(%q, %v) = %v, want %v", tt.path, tt.excludes, got, tt.want)
		}
	}
}

func TestClocLanguageRowsHeader(t *testing.T) {
	result := buildResult(fileSpec{"main.go", "Go", 10, 0, 0})

	rows := clocLanguageRows(result)

	checkHeader(t, rows[0], []string{"Language", "Files", "Blank", "Comment", "Code"})
}

func TestClocLanguageRowsSortedByCode(t *testing.T) {
	result := buildResult(
		fileSpec{"a.yaml", "YAML", 10, 0, 0},
		fileSpec{"a.go", "Go", 100, 0, 0},
		fileSpec{"b.go", "Go", 100, 0, 0},
		fileSpec{"a.json", "JSON", 50, 0, 0},
	)

	rows := clocLanguageRows(result)

	// rows[0] is header; last row is TOTAL
	dataRows := rows[1 : len(rows)-1]
	if dataRows[0][0] != "Go" {
		t.Errorf("first language: got %q, want Go (highest code)", dataRows[0][0])
	}
	if dataRows[1][0] != "JSON" {
		t.Errorf("second language: got %q, want JSON", dataRows[1][0])
	}
	if dataRows[2][0] != "YAML" {
		t.Errorf("third language: got %q, want YAML (lowest code)", dataRows[2][0])
	}
}

func TestClocLanguageRowsTiebreakerByName(t *testing.T) {
	// Every language ties on code, and gocloc's Languages is a map with random
	// iteration order, so only a name tie-breaker gives stable output.
	result := buildResult(
		fileSpec{"a.yaml", "YAML", 10, 0, 0},
		fileSpec{"a.go", "Go", 10, 0, 0},
		fileSpec{"a.md", "Markdown", 10, 0, 0},
		fileSpec{"a.json", "JSON", 10, 0, 0},
	)
	want := []string{"Go", "JSON", "Markdown", "YAML"}

	testhelpers.AssertStableOrder(t, "by language name", want,
		func() [][]string {
			rows := clocLanguageRows(result)
			return rows[1 : len(rows)-1] // drop the header and TOTAL rows
		},
		func(r []string) string { return r[0] })
}

func TestClocLanguageRowsSkipsEmptyLanguages(t *testing.T) {
	result := buildResult(fileSpec{"main.go", "Go", 50, 0, 0})
	result.Languages["YAML"] = &gocloc.Language{Name: "YAML"} // no files

	rows := clocLanguageRows(result)

	// header + Go + TOTAL = 3 rows; YAML should be skipped
	if len(rows) != 3 {
		t.Errorf("expected 3 rows (header, Go, TOTAL), got %d", len(rows))
	}
}

func TestClocLanguageRowsTotalRow(t *testing.T) {
	result := buildResult(
		fileSpec{"a.go", "Go", 40, 4, 3},
		fileSpec{"b.go", "Go", 40, 4, 3},
	)

	rows := clocLanguageRows(result)
	total := rows[len(rows)-1]

	if total[0] != "TOTAL" {
		t.Errorf("last row label: got %q, want TOTAL", total[0])
	}
	if total[1] != "2" {
		t.Errorf("TOTAL files: got %q, want 2", total[1])
	}
	if total[4] != "80" {
		t.Errorf("TOTAL code: got %q, want 80", total[4])
	}
}

func TestClocFileRowsHeader(t *testing.T) {
	result := buildResult(fileSpec{"main.go", "Go", 10, 0, 0})

	rows := clocFileRows(result)

	checkHeader(t, rows[0], []string{"File", "Language", "Blank", "Comment", "Code"})
}

func TestClocFileRowsSortedByName(t *testing.T) {
	result := buildResult(
		fileSpec{"src/z.go", "Go", 10, 0, 0},
		fileSpec{"src/a.go", "Go", 20, 0, 0},
		fileSpec{"src/m.go", "Go", 15, 0, 0},
	)

	rows := clocFileRows(result)

	if rows[1][0] != "src/a.go" {
		t.Errorf("row 1 file: got %q, want src/a.go", rows[1][0])
	}
	if rows[2][0] != "src/m.go" {
		t.Errorf("row 2 file: got %q, want src/m.go", rows[2][0])
	}
	if rows[3][0] != "src/z.go" {
		t.Errorf("row 3 file: got %q, want src/z.go", rows[3][0])
	}
}

func TestClocFileRowsColumns(t *testing.T) {
	result := buildResult(fileSpec{"foo.go", "Go", 42, 7, 3})

	rows := clocFileRows(result)

	if len(rows) != 2 {
		t.Fatalf("expected 2 rows (header + 1 file), got %d", len(rows))
	}
	checkHeader(t, rows[1], []string{"foo.go", "Go", "3", "7", "42"})
}

func commitFiles(t *testing.T, dir string, files ...string) {
	t.Helper()
	for _, f := range files {
		writeRepoFile(t, dir, f, "package main\n")
	}
	commitAll(t, dir, "initial", "")
}

// addSubmodule commits files to a new repo at path (relative to dir) and
// registers it as an initialized submodule of the repo in dir. Git uses a repo
// that's already in place instead of cloning the URL, so nothing is fetched.
func addSubmodule(t *testing.T, dir, path string, files ...string) {
	t.Helper()
	sub := filepath.Join(dir, filepath.FromSlash(path))
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	initGitRepo(t, sub)
	commitFiles(t, sub, files...)
	gitRun(t, dir, nil, "submodule", "add", "https://example.com/sub.git", path)
	commitAll(t, dir, "add submodule", "")
}

// By default git ls-files quotes non-ASCII paths ("\303\251.md"), which
// isn't a file on disk, so cloc skipped it.
func TestGitTrackedFilesReturnsNonASCIIPaths(t *testing.T) {
	dir := realTempDir(t)
	initGitRepo(t, dir)
	writeRepoFile(t, dir, "é.go", "package main\n")
	gitRun(t, dir, nil, "add", "é.go")

	files, _, err := gitTrackedFiles(dir, nil)
	if err != nil {
		t.Fatalf("gitTrackedFiles: %v", err)
	}
	if want := []string{filepath.Join(dir, "é.go")}; !slices.Equal(files, want) {
		t.Errorf("got %q, want %q", files, want)
	}
}

func TestGitTrackedFilesOnlyReturnsTrackedFiles(t *testing.T) {
	dir := realTempDir(t)
	initGitRepo(t, dir)

	tracked := filepath.Join(dir, "main.go")
	untracked := filepath.Join(dir, "scratch.go")
	for _, f := range []string{tracked, untracked} {
		if err := os.WriteFile(f, []byte("package main\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, dir, nil, "add", "main.go")

	files, root, err := gitTrackedFiles(dir, nil)
	if err != nil {
		t.Fatalf("gitTrackedFiles: %v", err)
	}

	if root != dir {
		t.Errorf("root: got %q, want %q", root, dir)
	}
	if len(files) != 1 || files[0] != tracked {
		t.Errorf("got %v, want [%s]", files, tracked)
	}
}

func TestGitTrackedFilesExcludesDir(t *testing.T) {
	dir := realTempDir(t)
	initGitRepo(t, dir)

	vendorDir := filepath.Join(dir, "vendor")
	if err := os.MkdirAll(vendorDir, 0755); err != nil {
		t.Fatal(err)
	}

	vendored := filepath.Join(vendorDir, "foo.go")
	kept := filepath.Join(dir, "main.go")
	for _, f := range []string{vendored, kept} {
		if err := os.WriteFile(f, []byte("package main\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, dir, nil, "add", "vendor/foo.go", "main.go")

	files, _, err := gitTrackedFiles(dir, []string{"vendor/"})
	if err != nil {
		t.Fatalf("gitTrackedFiles: %v", err)
	}

	for _, f := range files {
		if f == vendored {
			t.Errorf("expected %q to be excluded, but it was returned: %v", vendored, files)
		}
	}
	if len(files) != 1 || files[0] != kept {
		t.Errorf("got %v, want [%s]", files, kept)
	}
}

// Excludes and --path have to reach the files inside a submodule, which git
// lists as a single entry unless it's asked to expand it.
func TestGitTrackedFilesExpandsSubmodules(t *testing.T) {
	dir := realTempDir(t)
	initGitRepo(t, dir)
	commitFiles(t, dir, "main.go")
	addSubmodule(t, dir, "libs/sub", "a.go", "gen/types.go", "types.pb.go")
	addSubmodule(t, filepath.Join(dir, "libs", "sub"), "nested", "gen/n.go", "n.go")
	commitAll(t, dir, "update submodule", "")
	writeRepoFile(t, dir, "libs/sub/untracked.go", "package main\n")

	tests := []struct {
		name, path string
		excludes   []string
		want       []string
	}{
		{"no excludes", ".", nil, []string{
			".gitmodules", "libs/sub/.gitmodules", "libs/sub/a.go", "libs/sub/gen/types.go",
			"libs/sub/nested/gen/n.go", "libs/sub/nested/n.go", "libs/sub/types.pb.go", "main.go",
		}},
		{"globs", ".", []string{"*.pb.go", ".gitmodules"}, []string{
			"libs/sub/a.go", "libs/sub/gen/types.go", "libs/sub/nested/gen/n.go", "libs/sub/nested/n.go", "main.go",
		}},
		{"directory in submodule", ".", []string{"libs/sub/gen/"}, []string{
			".gitmodules", "libs/sub/.gitmodules", "libs/sub/a.go",
			"libs/sub/nested/gen/n.go", "libs/sub/nested/n.go", "libs/sub/types.pb.go", "main.go",
		}},
		{"directory in nested submodule", "libs", []string{"libs/sub/nested/gen/"}, []string{
			"libs/sub/.gitmodules", "libs/sub/a.go", "libs/sub/gen/types.go", "libs/sub/nested/n.go", "libs/sub/types.pb.go",
		}},
		{"whole submodule", ".", []string{"libs/sub/"}, []string{".gitmodules", "main.go"}},
		{"path inside submodule", "libs/sub/gen", nil, []string{"gen/types.go"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files, root, err := gitTrackedFiles(filepath.Join(dir, tt.path), tt.excludes)
			if err != nil {
				t.Fatalf("gitTrackedFiles: %v", err)
			}
			var got []string
			for _, f := range files {
				rel, err := filepath.Rel(root, f)
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, filepath.ToSlash(rel))
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// git lists a submodule it can't expand as one entry without a trailing slash,
// which "libs/sub/" doesn't match as a prefix, so only the pathspec given to git
// excludes it.
func TestGitTrackedFilesExcludesUnexpandedSubmodule(t *testing.T) {
	dir := realTempDir(t)
	initGitRepo(t, dir)
	writeRepoFile(t, dir, "main.go", "package main\n")
	gitRun(t, dir, nil, "add", "main.go")
	// 160000 is the mode git gives submodules; the commit needn't exist.
	gitRun(t, dir, nil, "update-index", "--add", "--cacheinfo", "160000,"+strings.Repeat("1", 40)+",libs/sub")

	files, _, err := gitTrackedFiles(dir, []string{"libs/sub/"})
	if err != nil {
		t.Fatalf("gitTrackedFiles: %v", err)
	}
	if want := []string{filepath.Join(dir, "main.go")}; !slices.Equal(files, want) {
		t.Errorf("got %q, want %q", files, want)
	}
}

// Only files under the requested directory count, but the root and exclude
// patterns stay relative to the repository, so names match the other commands.
func TestGitTrackedFilesFromSubdirectory(t *testing.T) {
	dir := realTempDir(t)
	initGitRepo(t, dir)
	commitFiles(t, dir, "root.go", "pkg/main.go", "pkg/gen/types.go", "pkg2/sibling.go")

	files, root, err := gitTrackedFiles(filepath.Join(dir, "pkg"), []string{"pkg/gen/"})
	if err != nil {
		t.Fatalf("gitTrackedFiles: %v", err)
	}

	if root != dir {
		t.Errorf("root: got %q, want %q", root, dir)
	}
	if want := []string{filepath.Join(dir, "pkg", "main.go")}; !slices.Equal(files, want) {
		t.Errorf("got %q, want %q", files, want)
	}
}

func TestGitTrackedFilesErrorsOnNonRepo(t *testing.T) {
	dir := t.TempDir()
	_, _, err := gitTrackedFiles(dir, nil)
	assertErrContains(t, err, "git rev-parse --show-toplevel failed")
}

func TestClocIntegration(t *testing.T) {
	dir := t.TempDir()

	goFile := "package main\n\n// Doc comment\nfunc main() {\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(goFile), 0644); err != nil {
		t.Fatal(err)
	}

	result := runClocAnalysis(t, dir)
	rows := clocLanguageRows(result)

	if len(rows) < 3 {
		t.Fatalf("expected at least header + Go + TOTAL, got %d rows", len(rows))
	}
	if rows[0][0] != "Language" {
		t.Errorf("missing header row, got %v", rows[0])
	}

	goIdx := -1
	for i, row := range rows {
		if row[0] == "Go" {
			goIdx = i
			break
		}
	}
	if goIdx == -1 {
		t.Fatal("Go language not found in output")
	}

	files, _ := strconv.Atoi(rows[goIdx][1])
	code, _ := strconv.Atoi(rows[goIdx][4])
	if files != 1 {
		t.Errorf("Go files: got %d, want 1", files)
	}
	if code < 1 {
		t.Errorf("Go code lines: got %d, want > 0", code)
	}
}

func TestClocJSONFormat(t *testing.T) {
	resetFlags(t)
	dir := t.TempDir()
	initGitRepo(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, nil, "add", "main.go")
	outputFormat = "json"
	outFile = filepath.Join(t.TempDir(), "out.json")

	if err := runCmd(t, newClocCmd(), map[string]string{"path": dir}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(readJSONRecords(t, outFile)) == 0 {
		t.Error("expected at least one JSON record, got none")
	}
}

func TestClocRunENoTrackedFiles(t *testing.T) {
	tests := []struct {
		name    string
		tracked []string
		flags   map[string]string
		suffix  string
	}{
		{"empty repo", nil, map[string]string{}, ""},
		{"all excluded by glob", []string{"gen/x.go"}, map[string]string{"exclude": "*.go"}, " after applying --exclude"},
		{"all excluded by directory", []string{"gen/x.go"}, map[string]string{"exclude": "gen/"}, " after applying --exclude"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resetFlags(t)
			outFile = filepath.Join(t.TempDir(), "out.csv")
			dir := t.TempDir()
			initGitRepo(t, dir)
			if len(tt.tracked) > 0 {
				commitFiles(t, dir, tt.tracked...)
			}

			tt.flags["path"] = dir
			err := runCmd(t, newClocCmd(), tt.flags)
			want := "no git-tracked files found in " + dir + tt.suffix
			if err == nil || err.Error() != want {
				t.Errorf("got error %v, want %q", err, want)
			}
		})
	}
}

// goSource returns Go source with exactly the given number of blank, comment
// and code lines.
func goSource(blanks, comments, code int) string {
	return strings.Repeat("\n", blanks) + strings.Repeat("// c\n", comments) + strings.Repeat("var _ int\n", code)
}

func TestClocRunERows(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	// Each file's counts use a different decimal digit, so a wrong total shows
	// which file was wrongly counted or dropped. The contents have to differ
	// anyway: gocloc counts identical files once.
	writeRepoFile(t, dir, "main.go", goSource(1, 2, 3))
	writeRepoFile(t, dir, "gen/types.pb.go", goSource(10, 20, 30))
	writeRepoFile(t, dir, "vendor/lib.go", goSource(100, 200, 300))
	writeRepoFile(t, dir, "config.yaml", "a: 1\n")
	commitAll(t, dir, "initial", "")

	const (
		languageHeader = "Language,Files,Blank,Comment,Code\n"
		withoutGen     = languageHeader + "Go,2,101,202,303\nYAML,1,0,0,1\nTOTAL,3,101,202,304\n"
	)
	genDir := filepath.Join(dir, "gen")

	tests := []struct {
		name  string
		flags map[string]string
		want  string
	}{
		{"glob exclude", map[string]string{"path": dir, "exclude": "*.pb.go"}, withoutGen},
		{"path glob exclude", map[string]string{"path": dir, "exclude": "gen/*.go"}, withoutGen},
		{
			"every file of a language excluded",
			map[string]string{"path": dir, "exclude": "*.go"},
			languageHeader + "YAML,1,0,0,1\nTOTAL,1,0,0,1\n",
		},
		{
			"directory exclude",
			map[string]string{"path": dir, "exclude": "vendor/"},
			languageHeader + "Go,2,11,22,33\nYAML,1,0,0,1\nTOTAL,3,11,22,34\n",
		},
		{
			"subdirectory",
			map[string]string{"path": genDir},
			languageHeader + "Go,1,10,20,30\nTOTAL,1,10,20,30\n",
		},
		{
			"subdirectory by file",
			map[string]string{"path": genDir, "by-file": "true"},
			"File,Language,Blank,Comment,Code\ngen/types.pb.go,Go,10,20,30\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resetFlags(t)
			outFile = filepath.Join(t.TempDir(), "out.csv")

			if err := runCmd(t, newClocCmd(), tt.flags); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := readOutputFile(t, outFile); got != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

// gocloc counts identical files once, keeping the first, so an excluded file
// that reaches it can hide an identical file that should be counted.
func TestClocCountsFileIdenticalToExcludedOne(t *testing.T) {
	files := []string{"a_gen/x.pb.go", "z.go"}
	tests := []struct{ name, submodule, exclude, kept string }{
		{"glob", "", "*.pb.go", "z.go"},
		{"directory", "", "a_gen/", "z.go"},
		{"glob in submodule", "sub", "*.pb.go", "sub/z.go"},
		{"directory in submodule", "sub", "sub/a_gen/", "sub/z.go"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			initGitRepo(t, dir)
			if tt.submodule == "" {
				commitFiles(t, dir, files...)
			} else {
				addSubmodule(t, dir, tt.submodule, files...)
			}
			resetFlags(t)
			outFile = filepath.Join(t.TempDir(), "out.csv")

			flags := map[string]string{"path": dir, "exclude": tt.exclude, "by-file": "true"}
			if err := runCmd(t, newClocCmd(), flags); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			want := "File,Language,Blank,Comment,Code\n" + tt.kept + ",Go,0,0,1\n"
			if got := readOutputFile(t, outFile); got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

// A pattern written relative to --path excludes nothing and prints no warning,
// so the help has to say where patterns start.
func TestClocExcludeHelpNamesRepoRoot(t *testing.T) {
	const want = "relative to the repository root"
	if usage := newClocCmd().Flags().Lookup("exclude").Usage; !strings.Contains(usage, want) {
		t.Errorf("--exclude help: got %q, want it to contain %q", usage, want)
	}
}

func TestClocRunENonRepo(t *testing.T) {
	resetFlags(t)
	dir := t.TempDir()

	err := runCmd(t, newClocCmd(), map[string]string{"path": dir})
	assertErrContains(t, err, "git rev-parse --show-toplevel failed")
}

func TestRelativizeResultFallsBackOnRelError(t *testing.T) {
	// filepath.Rel returns an error when one path is absolute and the other
	// isn't; relativizeResult must fall back to the original path rather
	// than propagate the error.
	result := &gocloc.Result{
		Files: map[string]*gocloc.ClocFile{
			"relative/path.go": {Name: "relative/path.go"},
		},
	}
	relativizeResult(result, "/abs/root")

	f, ok := result.Files["relative/path.go"]
	if !ok {
		t.Fatalf("expected original path preserved as key, got: %v", result.Files)
	}
	if f.Name != "relative/path.go" {
		t.Errorf("expected Name to fall back to original path, got %q", f.Name)
	}
}

func TestClocBadFormat(t *testing.T) {
	resetFlags(t)
	outputFormat = "yaml"

	cmd := newClocCmd()
	assertErrContains(t, cmd.RunE(cmd, nil), "--format")
}

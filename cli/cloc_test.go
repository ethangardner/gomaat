package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hhatto/gocloc"

	"github.com/ethangardner/gomaat/internal/testhelpers"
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

func TestApplyClocExcludesNoOp(t *testing.T) {
	result := buildResult(fileSpec{"src/main.go", "Go", 50, 5, 3})

	applyClocExcludes(result, nil)

	if len(result.Files) != 1 {
		t.Errorf("expected 1 file, got %d", len(result.Files))
	}
	if result.Total.Code != 50 {
		t.Errorf("expected total code 50, got %d", result.Total.Code)
	}
}

func TestApplyClocExcludesRemovesFile(t *testing.T) {
	result := buildResult(
		fileSpec{"src/main.go", "Go", 60, 6, 4},
		fileSpec{"vendor/lib.go", "Go", 40, 4, 4},
	)

	applyClocExcludes(result, []string{"vendor/"})

	if _, ok := result.Files["vendor/lib.go"]; ok {
		t.Error("vendor/lib.go should have been removed from Files")
	}
	if _, ok := result.Files["src/main.go"]; !ok {
		t.Error("src/main.go should still be in Files")
	}

	lang := result.Languages["Go"]
	if lang.Code != 60 {
		t.Errorf("language Code: got %d, want 60", lang.Code)
	}
	if lang.Comments != 6 {
		t.Errorf("language Comments: got %d, want 6", lang.Comments)
	}
	if lang.Blanks != 4 {
		t.Errorf("language Blanks: got %d, want 4", lang.Blanks)
	}
	if len(lang.Files) != 1 || lang.Files[0] != "src/main.go" {
		t.Errorf("language Files: got %v, want [src/main.go]", lang.Files)
	}

	if result.Total.Code != 60 {
		t.Errorf("total Code: got %d, want 60", result.Total.Code)
	}
	if result.Total.Total != 1 {
		t.Errorf("total file count: got %d, want 1", result.Total.Total)
	}
}

func TestApplyClocExcludesAllFilesOfLanguage(t *testing.T) {
	result := buildResult(
		fileSpec{"vendor/a.go", "Go", 50, 3, 4},
		fileSpec{"vendor/b.go", "Go", 30, 1, 2},
		fileSpec{"config.yaml", "YAML", 30, 0, 2},
	)

	applyClocExcludes(result, []string{"vendor/"})

	goLang := result.Languages["Go"]
	if len(goLang.Files) != 0 {
		t.Errorf("Go files should be empty after excluding vendor/, got %v", goLang.Files)
	}
	if goLang.Code != 0 {
		t.Errorf("Go Code should be 0, got %d", goLang.Code)
	}

	if result.Total.Code != 30 {
		t.Errorf("total Code: got %d, want 30", result.Total.Code)
	}
	if result.Total.Total != 1 {
		t.Errorf("total file count: got %d, want 1", result.Total.Total)
	}
}

func TestApplyClocExcludesGlob(t *testing.T) {
	result := buildResult(
		fileSpec{"src/types.pb.go", "Go", 40, 0, 0},
		fileSpec{"src/main.go", "Go", 30, 0, 0},
	)

	applyClocExcludes(result, []string{"*.pb.go"})

	if _, ok := result.Files["src/types.pb.go"]; ok {
		t.Error("src/types.pb.go should have been excluded by *.pb.go")
	}
	if result.Languages["Go"].Code != 30 {
		t.Errorf("language Code: got %d, want 30", result.Languages["Go"].Code)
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

func TestGitTrackedFilesExcludesDirViaPathspec(t *testing.T) {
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
			t.Errorf("expected %q to be excluded by git pathspec, but it was returned: %v", vendored, files)
		}
	}
	if len(files) != 1 || files[0] != kept {
		t.Errorf("got %v, want [%s]", files, kept)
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

func TestClocIntegrationExclude(t *testing.T) {
	dir := t.TempDir()

	files := map[string]string{
		"main.go":     "package main\n\nfunc main() {}\n",
		"types.pb.go": "package main\n\ntype Foo struct{}\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	result := runClocAnalysis(t, dir)
	relativizeResult(result, dir)
	applyClocExcludes(result, []string{"*.pb.go"})

	if _, ok := result.Files["types.pb.go"]; ok {
		t.Error("types.pb.go should have been excluded")
	}
	if _, ok := result.Files["main.go"]; !ok {
		t.Error("main.go should still be present")
	}
	if result.Total.Total != 1 {
		t.Errorf("total file count: got %d, want 1", result.Total.Total)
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
	resetFlags(t)
	dir := t.TempDir()
	initGitRepo(t, dir)

	err := runCmd(t, newClocCmd(), map[string]string{"path": dir})
	assertErrContains(t, err, "no git-tracked files found")
}

func TestClocRunEByFile(t *testing.T) {
	resetFlags(t)
	dir := t.TempDir()
	initGitRepo(t, dir)
	commitFiles(t, dir, "main.go")
	outFile = filepath.Join(t.TempDir(), "out.csv")

	if err := runCmd(t, newClocCmd(), map[string]string{"path": dir, "by-file": "true"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(readOutputFile(t, outFile), "main.go") {
		t.Errorf("expected main.go in by-file output")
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
	// which file was wrongly counted or dropped.
	writeRepoFile(t, dir, "main.go", goSource(1, 2, 3))
	writeRepoFile(t, dir, "gen/types.pb.go", goSource(10, 20, 30))
	writeRepoFile(t, dir, "vendor/lib.go", goSource(100, 200, 300))
	commitAll(t, dir, "initial", "")

	const (
		languageHeader = "Language,Files,Blank,Comment,Code\n"
		withoutGen     = languageHeader + "Go,2,101,202,303\nTOTAL,2,101,202,303\n"
	)
	genDir := filepath.Join(dir, "gen")

	tests := []struct {
		name  string
		flags map[string]string
		want  string
	}{
		{"glob exclude", map[string]string{"path": dir, "exclude": "*.pb.go"}, withoutGen},
		// Globs match native paths, so the pattern needs the OS separator.
		{"path glob exclude", map[string]string{"path": dir, "exclude": filepath.Join("gen", "*.go")}, withoutGen},
		{
			"directory exclude",
			map[string]string{"path": dir, "exclude": "vendor/"},
			languageHeader + "Go,2,11,22,33\nTOTAL,2,11,22,33\n",
		},
		{
			"subdirectory",
			map[string]string{"path": genDir},
			languageHeader + "Go,1,10,20,30\nTOTAL,1,10,20,30\n",
		},
		{
			"subdirectory by file",
			map[string]string{"path": genDir, "by-file": "true"},
			"File,Language,Blank,Comment,Code\n" + filepath.Join("gen", "types.pb.go") + ",Go,10,20,30\n",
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

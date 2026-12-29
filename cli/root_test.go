package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/ethangardner/gomaat/v2/internal/analysis"
	"github.com/ethangardner/gomaat/v2/internal/model"
	"github.com/ethangardner/gomaat/v2/internal/testhelpers"
)

// resetFlags snapshots the package-level persistent flag vars and restores
// them after the test, since runAnalysis reads these globals directly and
// they would otherwise leak between test cases.
func resetFlags(t *testing.T) {
	t.Helper()
	origLog, origOut, origRows, origGroup, origTeam, origFormat := logFile, outFile, maxRows, groupFile, teamMapFile, outputFormat
	t.Cleanup(func() {
		logFile, outFile, maxRows, groupFile, teamMapFile, outputFormat = origLog, origOut, origRows, origGroup, origTeam, origFormat
	})
}

// validLogFixture returns the path to a minimal, valid log file in the
// format documented in internal/parser/git.go.
func validLogFixture(t *testing.T) string {
	t.Helper()
	return testhelpers.WriteTempFile(t, "valid.log", "--abc123--2024-01-01--Jane Doe\n1\t2\tfoo.go\n\n")
}

func readOutputFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading output file: %v", err)
	}
	return string(data)
}

// findCmd returns the subcommand registered on rootCmd under name.
func findCmd(t *testing.T, name string) *cobra.Command {
	t.Helper()
	cmd, _, err := rootCmd.Find([]string{name})
	if err != nil {
		t.Fatalf("finding %s command: %v", name, err)
	}
	return cmd
}

// runCmd sets each of flags on cmd, then runs it with args. Flags are set in
// map order, so none may depend on another having been set first. They go back
// to their defaults after the test, since rootCmd's subcommands are shared.
func runCmd(t *testing.T, cmd *cobra.Command, flags map[string]string, args ...string) error {
	t.Helper()
	for name, value := range flags {
		if err := cmd.Flags().Set(name, value); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			flag := cmd.Flags().Lookup(name)
			_ = flag.Value.Set(flag.DefValue)
		})
	}
	return cmd.RunE(cmd, args)
}

// assertErrContains fails t unless err is non-nil and its message contains
// want.
func assertErrContains(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("expected error containing %q, got %v", want, err)
	}
}

// readJSONRecords decodes the JSON output file at path into one map per data
// row, keyed by the header row's column names.
func readJSONRecords(t *testing.T, path string) []map[string]any {
	t.Helper()
	var records []map[string]any
	if err := json.Unmarshal([]byte(readOutputFile(t, path)), &records); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	return records
}

// runOnFixture is runOnLog against validLogFixture.
func runOnFixture(t *testing.T, cmd *cobra.Command, flags map[string]string, args ...string) (string, error) {
	t.Helper()
	return runOnLog(t, cmd, validLogFixture(t), flags, args...)
}

// runOnLog runs cmd with flags and args against the log file at logPath and
// returns what it wrote to --outfile. Global flags are reset first.
func runOnLog(t *testing.T, cmd *cobra.Command, logPath string, flags map[string]string, args ...string) (string, error) {
	t.Helper()
	resetFlags(t)
	logFile = logPath
	outFile = filepath.Join(t.TempDir(), "out")
	if err := runCmd(t, cmd, flags, args...); err != nil {
		return "", err
	}
	return readOutputFile(t, outFile), nil
}

func TestRunAnalysisMissingLogFlag(t *testing.T) {
	resetFlags(t)
	logFile = ""

	err := runAnalysis(analysis.Authors, analysis.FormatAuthors, model.Options{})
	assertErrContains(t, err, "--log")
}

func TestRunAnalysisLogFileNotFound(t *testing.T) {
	resetFlags(t)
	logFile = filepath.Join(t.TempDir(), "does-not-exist.log")

	err := runAnalysis(analysis.Authors, analysis.FormatAuthors, model.Options{})
	if err == nil {
		t.Fatal("expected error for missing log file, got nil")
	}
}

func TestRunAnalysisBadGroupFile(t *testing.T) {
	resetFlags(t)
	logFile = validLogFixture(t)
	groupFile = testhelpers.WriteTempFile(t, "bad-group.txt", "^[invalid => Bad")

	err := runAnalysis(analysis.Authors, analysis.FormatAuthors, model.Options{})
	if err == nil {
		t.Fatal("expected error for invalid --group regex, got nil")
	}
}

func TestRunAnalysisBadTeamMapFile(t *testing.T) {
	resetFlags(t)
	logFile = validLogFixture(t)
	teamMapFile = filepath.Join(t.TempDir(), "does-not-exist.csv")

	err := runAnalysis(analysis.Authors, analysis.FormatAuthors, model.Options{})
	if err == nil {
		t.Fatal("expected error for missing --team-map-file, got nil")
	}
}

func TestRunAnalysisBadFormat(t *testing.T) {
	resetFlags(t)
	logFile = validLogFixture(t)
	outputFormat = "yaml"

	err := runAnalysis(analysis.Authors, analysis.FormatAuthors, model.Options{})
	assertErrContains(t, err, "--format")
}

func TestRunAnalysisJSONFormat(t *testing.T) {
	resetFlags(t)
	logFile = validLogFixture(t)
	outputFormat = "json"
	outFile = filepath.Join(t.TempDir(), "out.json")

	if err := runAnalysis(analysis.Authors, analysis.FormatAuthors, model.Options{}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(readJSONRecords(t, outFile)) == 0 {
		t.Error("expected at least one JSON record, got none")
	}
}

func TestRunAnalysisValidGroupFile(t *testing.T) {
	resetFlags(t)
	logFile = validLogFixture(t)
	groupFile = testhelpers.WriteTempFile(t, "groups.txt", `^foo\.go$ => FooGroup`+"\n")
	outFile = filepath.Join(t.TempDir(), "out.csv")

	if err := runAnalysis(analysis.Authors, analysis.FormatAuthors, model.Options{}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(readOutputFile(t, outFile), "FooGroup") {
		t.Errorf("expected entity remapped to FooGroup")
	}
}

func TestRunAnalysisValidTeamMapFile(t *testing.T) {
	resetFlags(t)
	logFile = validLogFixture(t)
	teamMapFile = testhelpers.WriteTempFile(t, "teams.csv", "Jane Doe,TeamA\n")
	outFile = filepath.Join(t.TempDir(), "out.csv")

	if err := runAnalysis(analysis.AuthorChurn, analysis.FormatAuthorChurn, model.Options{}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(readOutputFile(t, outFile), "TeamA") {
		t.Errorf("expected author remapped to TeamA")
	}
}

func TestRunAnalysisWritesToStdout(t *testing.T) {
	resetFlags(t)
	logFile = validLogFixture(t)

	origStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	t.Cleanup(func() { os.Stdout = origStdout })

	runErr := runAnalysis(analysis.Authors, analysis.FormatAuthors, model.Options{})
	_ = w.Close()
	os.Stdout = origStdout

	if runErr != nil {
		t.Fatalf("unexpected error: %v", runErr)
	}
	var buf strings.Builder
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "foo.go") {
		t.Errorf("expected foo.go on stdout, got: %q", buf.String())
	}
}

func TestSimpleCmdRunE(t *testing.T) {
	resetFlags(t)
	logFile = validLogFixture(t)
	outFile = filepath.Join(t.TempDir(), "out.csv")

	cmd, _, err := rootCmd.Find([]string{"authors"})
	if err != nil {
		t.Fatalf("finding authors command: %v", err)
	}
	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(readOutputFile(t, outFile), "foo.go") {
		t.Errorf("expected foo.go in output")
	}
}

func TestCouplingCmdsRunE(t *testing.T) {
	tests := []struct {
		name         string
		cmd          string
		flags        map[string]string
		wantEntities bool
	}{
		{"coupling", "coupling", map[string]string{"min-revs": "1", "min-shared-revs": "1", "min-coupling": "0"}, true},
		{"coupling drops pairs over max-coupling", "coupling", map[string]string{"min-revs": "1", "min-shared-revs": "1", "min-coupling": "0", "max-coupling": "50"}, false},
		{"soc", "soc", nil, true},
		{"soc drops commits over max-changeset-size", "soc", map[string]string{"max-changeset-size": "1"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resetFlags(t)
			logFile = testhelpers.WriteTempFile(t, "coupling.log", strings.Join([]string{
				"--abc123--2024-01-01--Jane Doe",
				"1\t0\tfoo.go",
				"1\t0\tbar.go",
				"",
			}, "\n"))
			outFile = filepath.Join(t.TempDir(), "out.csv")

			if err := runCmd(t, findCmd(t, tt.cmd), tt.flags); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			data := readOutputFile(t, outFile)
			for _, entity := range []string{"foo.go", "bar.go"} {
				if got := strings.Contains(data, entity); got != tt.wantEntities {
					t.Errorf("output contains %s = %v, want %v: %q", entity, got, tt.wantEntities, data)
				}
			}
		})
	}
}

// a.go and b.go always change together, in 5 commits; c.go and d.go do too, in
// 4. e.go changes in 20 commits, 5 of them with f.go. Each threshold therefore
// drops a different pair.
func TestCouplingThresholds(t *testing.T) {
	var log strings.Builder
	for _, group := range []struct {
		files   []string
		commits int
	}{
		{[]string{"a.go", "b.go"}, 5},
		{[]string{"c.go", "d.go"}, 4},
		{[]string{"e.go", "f.go"}, 5},
		{[]string{"e.go"}, 15},
	} {
		for i := range group.commits {
			fmt.Fprintf(&log, "--%s%d--2024-01-01--Jane Doe\n", strings.Join(group.files, ""), i)
			for _, file := range group.files {
				fmt.Fprintf(&log, "1\t0\t%s\n", file)
			}
		}
	}
	logPath := testhelpers.WriteTempFile(t, "coupling.log", log.String())

	const ab, cd, ef = "a.go,b.go,100,5\n", "c.go,d.go,100,4\n", "e.go,f.go,40,13\n"
	tests := []struct {
		name  string
		flags map[string]string
		want  string
	}{
		{"defaults", nil, ab + ef},
		{"higher min-revs", map[string]string{"min-revs": "6"}, ef},
		{"lower min-revs and min-shared-revs", map[string]string{"min-revs": "4", "min-shared-revs": "4"}, ab + cd + ef},
		{"higher min-shared-revs", map[string]string{"min-shared-revs": "6"}, ""},
		{"higher min-coupling", map[string]string{"min-coupling": "41"}, ab},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := runOnLog(t, findCmd(t, "coupling"), logPath, tt.flags)
			if err != nil {
				t.Fatal(err)
			}
			if want := "entity,coupled,degree,average-revs\n" + tt.want; got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

func TestCouplingDefaultThresholds(t *testing.T) {
	for flag, want := range map[string]string{
		"min-revs": "5", "min-shared-revs": "5", "min-coupling": "30", "max-coupling": "100", "max-changeset-size": "30",
	} {
		if got := findCmd(t, "coupling").Flags().Lookup(flag).DefValue; got != want {
			t.Errorf("--%s default = %s, want %s", flag, got, want)
		}
	}
}

// Every log-based command has to run, so a new one with a text column that
// WriteJSON doesn't know about fails here. The log has no numeric names, so a
// string that parses as a number is a number written as text.
func TestJSONValueTypes(t *testing.T) {
	logPath := testhelpers.WriteTempFile(t, "json.log",
		"--revA--2024-01-01--Jane Doe\n300\t1\tfoo.go\n1\t1\tbar.go\n\n--revB--2024-01-02--John Roe\n1\t1\tbar.go\n")
	flags := map[string]map[string]string{
		"coupling":       {"min-revs": "1", "min-shared-revs": "1", "min-coupling": "0", "verbose-results": "true"},
		"knowledge-loss": {"former-authors": testhelpers.WriteTempFile(t, "former.txt", "Jane Doe\n")},
		"whoknows":       {"after": "2023-01-01"},
	}
	args := map[string][]string{"whoknows": {"foo.go"}}
	notLogBased := []string{"cloc", "generate-log", "rework", "help", "completion"}
	for _, cmd := range rootCmd.Commands() {
		if slices.Contains(notLogBased, cmd.Name()) {
			continue
		}
		t.Run(cmd.Name(), func(t *testing.T) {
			resetFlags(t)
			outputFormat, logFile = "json", logPath
			outFile = filepath.Join(t.TempDir(), "out.json")
			if err := runCmd(t, cmd, flags[cmd.Name()], args[cmd.Name()]...); err != nil {
				t.Fatal(err)
			}
			assertJSONValueTypes(t, readJSONRecords(t, outFile))
		})
	}
}

// assertJSONValueTypes fails if records is empty or holds a number as text.
func assertJSONValueTypes(t *testing.T, records []map[string]any) {
	t.Helper()
	if len(records) == 0 {
		t.Error("expected at least one JSON record, got none")
	}
	for _, record := range records {
		for column, value := range record {
			text, ok := value.(string)
			if !ok {
				continue
			}
			if _, err := strconv.ParseFloat(text, 64); err == nil {
				t.Errorf("%s = %q, want a JSON number", column, text)
			}
		}
	}
}

// TestThresholdFlagRegistration checks that a command offers only the
// thresholds its analysis reads, so setting any other one is an error.
func TestThresholdFlagRegistration(t *testing.T) {
	thresholds := []string{"min-revs", "min-shared-revs", "min-coupling", "max-coupling", "max-changeset-size"}
	for name, want := range map[string][]string{
		"coupling": thresholds,
		"soc":      {"max-changeset-size"},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := findCmd(t, name)
			for _, flag := range thresholds {
				if got := cmd.Flags().Lookup(flag) != nil; got != slices.Contains(want, flag) {
					t.Errorf("--%s registered = %v, want %v", flag, got, !got)
				}
			}
		})
	}
}

// TestCommandsRejectStrayArgs covers every registered command, so a new one
// has to set Args or be listed here as taking arguments.
func TestCommandsRejectStrayArgs(t *testing.T) {
	takesArgs := []string{"whoknows", "rework", "help"}
	for _, cmd := range rootCmd.Commands() {
		if slices.Contains(takesArgs, cmd.Name()) {
			continue
		}
		t.Run(cmd.Name(), func(t *testing.T) {
			assertErrContains(t, cmd.ValidateArgs([]string{"src/api/"}), `"src/api/"`)
		})
	}
}

func TestRepoCommandsRejectLogOnlyFlags(t *testing.T) {
	flags := []struct {
		name  string
		value *string
	}{
		{"--log", &logFile},
		{"--group", &groupFile},
		{"--team-map-file", &teamMapFile},
	}
	for _, newCmd := range []func() *cobra.Command{newClocCmd, newGenerateLogCmd, newReworkCmd} {
		for _, flag := range flags {
			cmd := newCmd()
			t.Run(cmd.Name()+" "+flag.name, func(t *testing.T) {
				resetFlags(t)
				*flag.value = "ignored.txt"
				err := runCmd(t, cmd, map[string]string{"path": t.TempDir()})
				assertErrContains(t, err, flag.name+" is not supported by "+cmd.Name())
			})
		}
	}
}

func TestAgeCmdRunE(t *testing.T) {
	tests := []struct {
		name       string
		ageTimeNow string
		want       string
	}{
		{"valid age-time-now", "2024-06-01", "foo.go,5\n"},
		{"defaults to now", "", fmt.Sprintf("foo.go,%d\n", monthsSince2024(time.Now()))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := runOnFixture(t, findCmd(t, "age"), map[string]string{"age-time-now": tt.ageTimeNow})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if want := "entity,age-months\n" + tt.want; got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

// monthsSince2024 returns the whole months from 2024-01-01, the date in
// validLogFixture, to now. No month is shorter than its 1st, so this needs no
// day arithmetic.
func monthsSince2024(now time.Time) int {
	return (now.Year()-2024)*12 + int(now.Month()) - 1
}

// A teammate in a time zone ahead of this one can already be on tomorrow's
// date. Their change must not leave the file looking old.
func TestAgeCmdCountsTomorrowByDefault(t *testing.T) {
	tomorrow := time.Now().AddDate(0, 0, 1).Format(time.DateOnly)
	logPath := testhelpers.WriteTempFile(t, "age.log",
		"--a--2020-01-01--Jane Doe\n1\t0\tfoo.go\n\n--b--"+tomorrow+"--Jane Doe\n1\t0\tfoo.go\n")
	got, err := runOnLog(t, findCmd(t, "age"), logPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := "entity,age-months\nfoo.go,0\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestExecuteSuccess(t *testing.T) {
	resetFlags(t)
	logFile = ""
	outFile = ""
	fixture := validLogFixture(t)
	outPath := filepath.Join(t.TempDir(), "out.csv")

	origArgs := os.Args
	t.Cleanup(func() { os.Args = origArgs })
	os.Args = []string{"gomaat", "authors", "--log", fixture, "--outfile", outPath}

	Execute()

	if !strings.Contains(readOutputFile(t, outPath), "foo.go") {
		t.Errorf("expected foo.go in output")
	}
}

// TestExecuteErrorPrintedOnce re-runs itself as a child process, since
// Execute calls os.Exit on failure.
func TestExecuteErrorPrintedOnce(t *testing.T) {
	if os.Getenv("GOMAAT_EXECUTE_CHILD") == "1" {
		resetFlags(t)
		logFile = ""
		os.Args = []string{"gomaat", "authors"}
		Execute()
		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestExecuteErrorPrintedOnce$")
	cmd.Env = append(os.Environ(), "GOMAAT_EXECUTE_CHILD=1")
	var stderr strings.Builder
	cmd.Stderr = &stderr

	var exitErr *exec.ExitError
	if err := cmd.Run(); !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
		t.Fatalf("expected exit code 1, got %v", err)
	}
	if n := strings.Count(stderr.String(), "--log (-l) is required"); n != 1 {
		t.Errorf("expected the error once on stderr, got %d times:\n%s", n, stderr.String())
	}
}

func TestAgeBadTimeNow(t *testing.T) {
	resetFlags(t)

	ageCmd, _, err := rootCmd.Find([]string{"age"})
	if err != nil {
		t.Fatalf("finding age command: %v", err)
	}
	if err := ageCmd.Flags().Set("age-time-now", "not-a-date"); err != nil {
		t.Fatalf("setting age-time-now flag: %v", err)
	}
	t.Cleanup(func() {
		_ = ageCmd.Flags().Set("age-time-now", "")
	})

	err = ageCmd.RunE(ageCmd, nil)
	assertErrContains(t, err, "--age-time-now")
}

func TestParseDateFlag(t *testing.T) {
	fallback := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	tests := []struct {
		name    string
		value   string
		want    time.Time
		wantErr bool
	}{
		{"valid date", "2024-06-01", time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC), false},
		{"empty uses fallback", "", fallback, false},
		{"malformed", "06/01/2024", time.Time{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseDateFlag("--some-date", tt.value, fallback)
			if tt.wantErr {
				assertErrContains(t, err, `--some-date: expected YYYY-MM-DD, got "06/01/2024"`)
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !got.Equal(tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCommunicationCmdUniquePairs(t *testing.T) {
	const header = "author,peer,shared,average,strength\n"
	logPath := testhelpers.WriteTempFile(t, "communication.log",
		"--a--2024-01-01--Bob\n1\t0\tfoo.go\n\n--b--2024-01-02--Alice\n1\t0\tfoo.go\n")
	for _, tt := range []struct {
		name  string
		flags map[string]string
		want  string
	}{
		{"default", nil, header + "Alice,Bob,1,1,100\nBob,Alice,1,1,100\n"},
		{"unique pairs", map[string]string{"unique-pairs": "true"}, header + "Alice,Bob,1,1,100\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := runOnLog(t, findCmd(t, "communication"), logPath, tt.flags)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBusFactorCmdRunE(t *testing.T) {
	resetFlags(t)
	logFile = validLogFixture(t)
	outFile = filepath.Join(t.TempDir(), "out.csv")

	cmd, _, err := rootCmd.Find([]string{"bus-factor"})
	if err != nil {
		t.Fatalf("finding bus-factor command: %v", err)
	}
	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got, want := readOutputFile(t, outFile), "foo.go,1,Jane Doe,100.00"; !strings.Contains(got, want) {
		t.Errorf("expected %q in output, got:\n%s", want, got)
	}
}

func TestKnowledgeLossCmdRunE(t *testing.T) {
	formerFile := func(contents string) func(*testing.T) string {
		return func(t *testing.T) string { return testhelpers.WriteTempFile(t, "former.txt", contents) }
	}
	tests := []struct {
		name    string
		former  func(*testing.T) string // returns the --former-authors value
		wantErr string
		wantRow string
	}{
		{name: "missing --former-authors", former: func(*testing.T) string { return "" }, wantErr: "--former-authors is required"},
		{
			name:    "unreadable --former-authors",
			former:  func(t *testing.T) string { return filepath.Join(t.TempDir(), "missing.txt") },
			wantErr: "opening authors file",
		},
		{name: "former author", former: formerFile("author\nJane Doe\n"), wantRow: "foo.go,1,1,100.00"},
		{name: "former author absent from log", former: formerFile("Ghost\n"), wantRow: "foo.go,0,1,0.00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resetFlags(t)
			logFile = validLogFixture(t)
			outFile = filepath.Join(t.TempDir(), "out.csv")

			cmd, _, err := rootCmd.Find([]string{"knowledge-loss"})
			if err != nil {
				t.Fatalf("finding knowledge-loss command: %v", err)
			}
			if err := cmd.Flags().Set("former-authors", tt.former(t)); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_ = cmd.Flags().Set("former-authors", "")
			})

			err = cmd.RunE(cmd, nil)
			if tt.wantErr != "" {
				assertErrContains(t, err, tt.wantErr)
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := readOutputFile(t, outFile); !strings.Contains(got, tt.wantRow) {
				t.Errorf("expected %q in output, got:\n%s", tt.wantRow, got)
			}
		})
	}
}

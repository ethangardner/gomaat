package output

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ethangardner/gomaat/v2/internal/testhelpers"
)

// failWriter always fails. encoding/csv buffers small writes, so a write
// only reaches failWriter once a field is large enough to force a flush
// (see the size checks in the tests below).
type failWriter struct{}

func (failWriter) Write(_ []byte) (int, error) {
	return 0, errors.New("boom")
}

func TestWrite(t *testing.T) {
	rows := [][]string{
		{"entity", "n-revs"},
		{"foo.go", "10"},
		{"bar.go", "5"},
	}
	var buf bytes.Buffer
	if err := Write(&buf, rows, 0); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "entity,n-revs") {
		t.Errorf("header missing from output: %q", out)
	}
	if !strings.Contains(out, "foo.go,10") || !strings.Contains(out, "bar.go,5") {
		t.Errorf("data rows missing from output: %q", out)
	}
}

func TestWriteRowLimit(t *testing.T) {
	rows := [][]string{
		{"entity"},
		{"a.go"},
		{"b.go"},
		{"c.go"},
	}
	var buf bytes.Buffer
	if err := Write(&buf, rows, 2); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	out := buf.String()
	if strings.Contains(out, "c.go") {
		t.Errorf("c.go should be truncated by row limit, got: %q", out)
	}
}

func TestWriteFile(t *testing.T) {
	got := string(writeLimitedFile(t, WriteFile))
	if want := "entity\nfoo.go\n"; got != want {
		t.Errorf("output file = %q, want %q", got, want)
	}
}

func TestWriteEmpty(t *testing.T) {
	var buf bytes.Buffer
	if err := Write(&buf, nil, 0); err != nil {
		t.Fatalf("unexpected error on empty input: %v", err)
	}
	if buf.Len() != 0 {
		t.Errorf("expected empty output, got %q", buf.String())
	}
}

func TestWriteErrors(t *testing.T) {
	tests := []struct {
		name    string
		rows    [][]string
		wantErr string
	}{
		{"header error", [][]string{{strings.Repeat("x", 5000)}}, "writing header"},
		{"rows error", [][]string{{"entity"}, {strings.Repeat("y", 5000)}}, "writing rows"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Write(failWriter{}, tt.rows, 0)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("expected error to mention %q, got: %v", tt.wantErr, err)
			}
		})
	}
}

func TestWriteFileBadPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "does-not-exist", "out.csv")
	if err := WriteFile(path, [][]string{{"entity"}}, 0); err == nil {
		t.Fatal("expected error for unwritable path, got nil")
	}
}

func TestWriteFileTruncatesLongerFile(t *testing.T) {
	path := testhelpers.WriteTempFile(t, "out", "entity\nold1.go\nold2.go\n")
	if err := WriteFile(path, [][]string{{"entity"}, {"foo.go"}}, 0); err != nil {
		t.Fatal(err)
	}
	assertOnlyFile(t, path, "entity\nfoo.go\n")
}

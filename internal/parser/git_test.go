package parser

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ethangardner/gomaat/v2/internal/model"
	"github.com/ethangardner/gomaat/v2/internal/testhelpers"
)

const sampleLog = `--abc123--2024-01-15--Alice
10	5	src/foo.go
3	0	src/bar.go

--def456--2024-01-16--Bob
-	-	image.png
2	1	src/foo.go
`

func TestParseReader(t *testing.T) {
	commits, err := ParseReader(strings.NewReader(sampleLog))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(commits) != 4 {
		t.Fatalf("expected 4 commits, got %d", len(commits))
	}

	wants := []model.Commit{
		{Rev: "abc123", Date: "2024-01-15", Author: "Alice", Entity: "src/foo.go", LocAdded: 10, LocDeleted: 5},
		{Rev: "abc123", Date: "2024-01-15", Author: "Alice", Entity: "src/bar.go", LocAdded: 3},
		{Rev: "def456", Date: "2024-01-16", Author: "Bob", Entity: "image.png"}, // binary
		{Rev: "def456", Date: "2024-01-16", Author: "Bob", Entity: "src/foo.go", LocAdded: 2, LocDeleted: 1},
	}
	for i, want := range wants {
		if commits[i] != want {
			t.Errorf("commit[%d]: got %v, want %v", i, commits[i], want)
		}
	}
}

func TestParseReaderEmpty(t *testing.T) {
	commits, err := ParseReader(strings.NewReader(""))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(commits) != 0 {
		t.Errorf("expected 0 commits, got %d", len(commits))
	}
}

func TestParseFile(t *testing.T) {
	path := testhelpers.WriteTempFile(t, "test.log", sampleLog)

	commits, err := ParseFile(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(commits) != 4 {
		t.Errorf("expected 4 commits, got %d", len(commits))
	}
}

func TestParseReaderHeaderOnly(t *testing.T) {
	input := "--abc123--2024-01-15--Alice\n"
	commits, err := ParseReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(commits) != 0 {
		t.Errorf("expected 0 commits (no file lines), got %d", len(commits))
	}
}

func TestParseFileNotFound(t *testing.T) {
	_, err := ParseFile(filepath.Join(t.TempDir(), "does-not-exist.log"))
	if err == nil {
		t.Fatal("expected error for missing file, got nil")
	}
}

func TestParseReaderMalformedInput(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		wantCommits []model.Commit
	}{
		{
			name:        "malformed header skips commit",
			input:       "--not-enough-dashes\n10\t5\tsrc/foo.go\n",
			wantCommits: nil,
		},
		{
			name:  "numstat before header is dropped",
			input: "10\t5\tsrc/foo.go\n--abc123--2024-01-15--Alice\n3\t0\tsrc/bar.go\n",
			wantCommits: []model.Commit{
				{Rev: "abc123", Date: "2024-01-15", Author: "Alice", Entity: "src/bar.go", LocAdded: 3},
			},
		},
		{
			name:  "stray carriage returns are trimmed from the author",
			input: "--abc123--2024-01-15--Alice\r\r\n3\t0\tsrc/bar.go\r\n",
			wantCommits: []model.Commit{
				{Rev: "abc123", Date: "2024-01-15", Author: "Alice", Entity: "src/bar.go", LocAdded: 3},
			},
		},
		{
			name:  "malformed header with tabs is not read as a file line",
			input: "--abc123--2024-01-15--Alice\n--1\t2\tsrc/foo.go\n3\t0\tsrc/bar.go\n",
			wantCommits: []model.Commit{
				{Rev: "abc123", Date: "2024-01-15", Author: "Alice", Entity: "src/bar.go", LocAdded: 3},
			},
		},
		{
			name:  "malformed numstat line is skipped",
			input: "--abc123--2024-01-15--Alice\nnot-a-numstat-line\n3\t0\tsrc/bar.go\n",
			wantCommits: []model.Commit{
				{Rev: "abc123", Date: "2024-01-15", Author: "Alice", Entity: "src/bar.go", LocAdded: 3},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			commits, err := ParseReader(strings.NewReader(tt.input))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(commits) != len(tt.wantCommits) {
				t.Fatalf("got %d commits, want %d", len(commits), len(tt.wantCommits))
			}
			for i, want := range tt.wantCommits {
				if commits[i] != want {
					t.Errorf("commit[%d]: got %v, want %v", i, commits[i], want)
				}
			}
		})
	}
}

func TestParseHeader(t *testing.T) {
	type header struct {
		rev, date, author string
		ok                bool
	}
	alice := header{"abc123", "2024-01-15", "Alice", true}

	tests := []struct {
		name string
		line string
		want header
	}{
		{"plain header", "--abc123--2024-01-15--Alice", alice},
		{"CRLF remnant", "--abc123--2024-01-15--Alice\r", alice},
		{"doubled CRLF remnant", "--abc123--2024-01-15--Alice\r\r", alice},
		{"author containing --", "--abc123--2024-01-15--Alice--Bob", header{"abc123", "2024-01-15", "Alice--Bob", true}},
		{"empty author", "--abc123--2024-01-15--", header{"abc123", "2024-01-15", "", true}},
		{"missing field", "--abc123--2024-01-15", header{}},
		{"text before the first separator", "x--abc123--2024-01-15--Alice", header{}},
		{"numstat line", "1\t2\tsrc/a--b--c--d.go", header{}},
		{"blank line", "", header{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got header
			got.rev, got.date, got.author, got.ok = ParseHeader(tt.line)
			if got != tt.want {
				t.Errorf("ParseHeader(%q) = %+v, want %+v", tt.line, got, tt.want)
			}
		})
	}
}

type errReader struct{}

func (errReader) Read(_ []byte) (int, error) {
	return 0, errors.New("boom")
}

func TestParseReaderScannerError(t *testing.T) {
	_, err := ParseReader(errReader{})
	if err == nil {
		t.Fatal("expected error from scanner, got nil")
	}
}

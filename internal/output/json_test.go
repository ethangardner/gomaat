package output

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"
)

// decodeRecords decodes WriteJSON output into one map per data row.
func decodeRecords(t *testing.T, data []byte) []map[string]any {
	t.Helper()
	var records []map[string]any
	if err := json.Unmarshal(data, &records); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	return records
}

func TestWriteJSON(t *testing.T) {
	rows := [][]string{
		{"entity", "n-revs"},
		{"foo.go", "10"},
		{"2024", "5.50"},
	}
	var buf bytes.Buffer
	if err := WriteJSON(&buf, rows, 0); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got := decodeRecords(t, buf.Bytes())

	// A file can have a numeric name, which must stay text.
	want := []map[string]any{
		{"entity": "foo.go", "n-revs": 10.0},
		{"entity": "2024", "n-revs": 5.5},
	}
	if len(got) != len(want) {
		t.Fatalf("expected %d records, got %d: %v", len(want), len(got), got)
	}
	for i := range want {
		for k, v := range want[i] {
			if got[i][k] != v {
				t.Errorf("record %d: expected %s=%#v, got %#v", i, k, v, got[i][k])
			}
		}
	}
}

func TestWriteJSONRowLimit(t *testing.T) {
	rows := [][]string{
		{"entity"},
		{"a.go"},
		{"b.go"},
		{"c.go"},
	}
	var buf bytes.Buffer
	if err := WriteJSON(&buf, rows, 2); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got := decodeRecords(t, buf.Bytes())
	if len(got) != 2 {
		t.Errorf("expected 2 records after limit, got %d: %v", len(got), got)
	}
}

func TestWriteJSONFile(t *testing.T) {
	got := decodeRecords(t, writeLimitedFile(t, WriteJSONFile))
	if len(got) != 1 || got[0]["entity"] != "foo.go" {
		t.Errorf("expected [{entity: foo.go}], got %v", got)
	}
}

func TestWriteJSONTextInNumericColumn(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteJSON(&buf, [][]string{{"n-revs"}, {"many"}}, 0); err == nil {
		t.Error("expected error for text in a numeric column, got nil")
	}
	if buf.Len() != 0 {
		t.Errorf("expected no output written on error, got %q", buf.String())
	}
}

func TestWriteJSONRowShorterThanHeader(t *testing.T) {
	rows := [][]string{
		{"entity", "n-revs"},
		{"foo.go"},
	}
	var buf bytes.Buffer
	if err := WriteJSON(&buf, rows, 0); err == nil {
		t.Fatal("expected error for row shorter than header, got nil")
	}
	if buf.Len() != 0 {
		t.Errorf("expected no output written on error, got %q", buf.String())
	}
}

func TestWriteJSONRowLongerThanHeader(t *testing.T) {
	rows := [][]string{
		{"entity"},
		{"foo.go", "10"},
	}
	var buf bytes.Buffer
	if err := WriteJSON(&buf, rows, 0); err == nil {
		t.Fatal("expected error for row longer than header, got nil")
	}
	if buf.Len() != 0 {
		t.Errorf("expected no output written on error, got %q", buf.String())
	}
}

func TestWriteJSONEmpty(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteJSON(&buf, nil, 0); err != nil {
		t.Fatalf("unexpected error on empty input: %v", err)
	}
	if buf.Len() != 0 {
		t.Errorf("expected empty output, got %q", buf.String())
	}
}

func TestWriteJSONEncodeError(t *testing.T) {
	rows := [][]string{{"entity"}, {"foo.go"}}
	if err := WriteJSON(failWriter{}, rows, 0); err == nil {
		t.Fatal("expected error from encoder write failure, got nil")
	}
}

func TestWriteJSONFileBadPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "does-not-exist", "out.json")
	if err := WriteJSONFile(path, [][]string{{"entity"}}, 0); err == nil {
		t.Fatal("expected error for unwritable path, got nil")
	}
}

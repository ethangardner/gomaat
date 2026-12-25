package output

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// writeLimitedFile has write save the data rows foo.go and bar.go with a limit
// of 1, and returns the file's content, which should hold only foo.go.
func writeLimitedFile(t *testing.T, write func(string, [][]string, int) error) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "out")
	if err := write(path, [][]string{{"entity"}, {"foo.go"}, {"bar.go"}}, 1); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading output file: %v", err)
	}
	return data
}

func TestWriteFileReturnsErrors(t *testing.T) {
	errWrite := errors.New("write failed")
	tests := []struct {
		name  string
		write func(io.Writer) error
		want  error
	}{
		{"write error", func(io.Writer) error { return errWrite }, errWrite},
		// Closing the file early makes writeFile's own Close fail.
		{"close error", func(w io.Writer) error { return w.(io.Closer).Close() }, os.ErrClosed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "out")
			err := writeFile(path, nil, 0, func(w io.Writer, _ [][]string, _ int) error { return tt.write(w) })
			if !errors.Is(err, tt.want) {
				t.Errorf("writeFile error = %v, want %v", err, tt.want)
			}
		})
	}
}

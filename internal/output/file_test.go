package output

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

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

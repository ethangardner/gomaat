package output

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// writeFile creates path and has write fill it with rows. A failed close is
// returned, not just logged: some filesystems only report a failed write (disk
// full, lost network mount) on close, so the file may be incomplete.
func writeFile(path string, rows [][]string, limit int, write func(io.Writer, [][]string, int) error) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("creating output file: %w", err)
	}
	return errors.Join(write(f, rows, limit), f.Close())
}

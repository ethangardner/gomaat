package output

import (
	"encoding/csv"
	"fmt"
	"io"
)

// Write writes rows as CSV to w. The first row is treated as the header.
// If limit > 0, at most limit data rows (excluding the header) are written.
func Write(w io.Writer, rows [][]string, limit int) error {
	header, data, ok := splitHeaderData(rows, limit)
	if !ok {
		return nil
	}
	cw := csv.NewWriter(w)
	if err := cw.Write(header); err != nil {
		return fmt.Errorf("writing header: %w", err)
	}
	if err := cw.WriteAll(data); err != nil {
		return fmt.Errorf("writing rows: %w", err)
	}
	cw.Flush()
	return cw.Error()
}

// WriteFile writes rows as CSV to the named file.
func WriteFile(path string, rows [][]string, limit int) error {
	return writeFile(path, rows, limit, Write)
}

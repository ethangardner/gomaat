package output

import (
	"encoding/json"
	"fmt"
	"io"
)

// textColumns lists the columns that hold text. WriteJSON writes every other
// column as numbers. Going by column rather than by value keeps a file or author
// with a numeric name as text, and a text column missing here is an error
// instead of a silent change of type.
var textColumns = map[string]bool{
	"author":     true,
	"coupled":    true,
	"date":       true,
	"entity":     true,
	"language":   true,
	"main-dev":   true,
	"metric":     true,
	"peer":       true,
	"rev":        true,
	"statistic":  true,
	"top-owners": true,
}

// WriteJSON writes rows as a JSON array of objects to w. The first row is
// treated as the header and used as the object keys for each data row. Columns
// not in textColumns are written as numbers, and a value there that isn't one is
// an error. So is a data row whose length differs from the header's.
// If limit > 0, at most limit data rows (excluding the header) are written.
func WriteJSON(w io.Writer, rows [][]string, limit int) error {
	header, data, ok := splitHeaderData(rows, limit)
	if !ok {
		return nil
	}

	records := make([]map[string]any, len(data))
	for i, row := range data {
		if len(row) != len(header) {
			return fmt.Errorf("writing json: row %d has %d columns, want %d (header width)", i, len(row), len(header))
		}
		record := make(map[string]any, len(header))
		for j, col := range header {
			if textColumns[col] {
				record[col] = row[j]
			} else {
				record[col] = json.Number(row[j])
			}
		}
		records[i] = record
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(records); err != nil {
		return fmt.Errorf("writing json: %w", err)
	}
	return nil
}

// WriteJSONFile writes rows as a JSON array of objects to the named file.
func WriteJSONFile(path string, rows [][]string, limit int) error {
	return writeFile(path, rows, limit, WriteJSON)
}

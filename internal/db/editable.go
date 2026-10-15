// Per-column editability, beside the frozen contract it describes. This lived
// in internal/ui, where the grid needed it to grey out a cell; the rule is a
// property of the column's driver type, not of the renderer, and the frontend
// needs it too — it is sent once per catalog rather than re-implemented there.
package db

import "strings"

// EditableCell reports whether a column can be edited as text. BLOB and binary
// columns have no text round-trip: modernc maps a []byte argument to the BLOB
// type, so binding the displayed text would store the wrong type. Postgres
// bytea is worse — it arrives as \x hex.
func EditableCell(col Column) bool {
	t := strings.ToUpper(col.DBType)
	return !strings.Contains(t, "BLOB") && !strings.Contains(t, "BINARY")
}

// IsBinary reports whether a column's type carries raw bytes, which is what the
// grid renders as "<blob N B>" and what the cell viewer shows as hex.
func IsBinary(col Column) bool {
	return !EditableCell(col)
}

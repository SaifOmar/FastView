package ui

import (
	"strings"
	"testing"

	"fastview/internal/core"
)

func TestFormatRowsJSON(t *testing.T) {
	cols := []core.WireColumn{{Name: "name"}, {Name: "missing"}, {Name: "blob", Encoding: core.EncBase64}}
	got := formatRowsJSON(cols, [][]*string{{strptr("O'Reilly"), nil, strptr("AQI=")}})
	for _, want := range []string{`"name": "O'Reilly"`, `"missing": null`, `"blob": "AQI="`} {
		if !strings.Contains(got, want) {
			t.Fatalf("JSON %q missing %q", got, want)
		}
	}
}

func TestFormatRowsSQLInsert(t *testing.T) {
	cols := []core.WireColumn{{Name: "name"}, {Name: "missing"}, {Name: "blob", Encoding: core.EncBase64}}
	got := formatRowsSQLInsert(`people"table`, cols, [][]*string{{strptr("O'Reilly"), nil, strptr("AQI=")}})
	want := `INSERT INTO "people""table" ("name", "missing", "blob") VALUES ('O''Reilly', NULL, X'0102');`
	if got != want {
		t.Fatalf("SQL = %q, want %q", got, want)
	}
}

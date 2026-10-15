package core

import (
	"encoding/base64"
	"testing"

	"fastview/internal/db"
)

func TestWireRowsKeepsNullAndEmptyApart(t *testing.T) {
	cols := []db.Column{{Name: "a", DBType: "TEXT"}, {Name: "b", DBType: "TEXT"}}
	rows := [][][]byte{{nil, []byte("")}, {[]byte("x"), nil}}
	out := WireRows(rows, cols)
	if out[0][0] != nil {
		t.Errorf("a nil cell should marshal as null, got %q", *out[0][0])
	}
	if out[0][1] == nil || *out[0][1] != "" {
		t.Errorf("the empty string must survive as an empty string, got %v", out[0][1])
	}
	if out[1][1] != nil {
		t.Errorf("a nil cell should marshal as null, got %q", *out[1][1])
	}
}

func TestWireRowsBase64sBinaryColumns(t *testing.T) {
	cols := []db.Column{{Name: "a", DBType: "TEXT"}, {Name: "b", DBType: "BLOB"}}
	raw := []byte{0x00, 0xff, 0x10}
	out := WireRows([][][]byte{{[]byte("keep"), raw}}, cols)
	if out[0][0] == nil || *out[0][0] != "keep" {
		t.Errorf("a text cell should pass through unchanged, got %v", out[0][0])
	}
	got, err := base64.StdEncoding.DecodeString(*out[0][1])
	if err != nil {
		t.Fatalf("a binary cell should be valid base64: %v", err)
	}
	if string(got) != string(raw) {
		t.Errorf("binary cell = % x, want % x", got, raw)
	}
}

// A corrupt byte in a text column has no JSON form, so it travels as base64
// rather than being quietly replaced with U+FFFD.
func TestWireRowsBase64sInvalidUTF8(t *testing.T) {
	cols := []db.Column{{Name: "a", DBType: "VARCHAR(10)"}}
	out := WireRows([][][]byte{{[]byte{0xff, 0xfe}}}, cols)
	raw, err := base64.StdEncoding.DecodeString(*out[0][0])
	if err != nil {
		t.Fatalf("invalid UTF-8 should fall back to base64: %v", err)
	}
	if len(raw) != 2 || raw[0] != 0xff {
		t.Errorf("bytes did not survive the round trip: % x", raw)
	}
}

func TestRowsFromWireReversesWireRows(t *testing.T) {
	cols := []db.Column{{Name: "a", DBType: "TEXT"}, {Name: "b", DBType: "BLOB"}}
	original := [][][]byte{{[]byte("keep"), {0x01, 0x02}}, {nil, []byte("")}}
	back, err := RowsFromWire(WireRows(original, cols), cols)
	if err != nil {
		t.Fatalf("RowsFromWire: %v", err)
	}
	if len(back) != len(original) {
		t.Fatalf("got %d rows, want %d", len(back), len(original))
	}
	for i := range original {
		for j := range original[i] {
			got, want := back[i][j], original[i][j]
			if (got == nil) != (want == nil) || (got != nil && string(got) != string(want)) {
				t.Errorf("cell [%d][%d] = %v, want %v", i, j, got, want)
			}
		}
	}
}

// A selection export is bounded: the rows come from the grid, so a user who
// selects everything must not be able to ask for an unbounded write.
func TestRowsFromWireCapsSelection(t *testing.T) {
	cols := []db.Column{{Name: "a", DBType: "TEXT"}}
	rows := make([][]*string, maxSelectionRows+1)
	for i := range rows {
		v := "x"
		rows[i] = []*string{&v}
	}
	if _, err := RowsFromWire(rows, cols); err == nil {
		t.Error("an oversized selection should be refused, not written")
	}
}

// The catalog resolves the two rules the frontend used to have to know: which
// tables can be written at all, and which columns hold raw bytes.
func TestWireNodesResolvesWritability(t *testing.T) {
	nodes := []db.Node{
		{
			Kind: db.KindTable, Name: "users",
			Columns: []db.Column{
				{Name: "id", DBType: "INTEGER", IsPK: true},
				{Name: "avatar", DBType: "BLOB"},
			},
		},
		{
			Kind: db.KindTable, Name: "events",
			Columns: []db.Column{
				{Name: "a", DBType: "INTEGER", IsPK: true},
				{Name: "b", DBType: "INTEGER", IsPK: true},
			},
		},
		{Kind: db.KindView, Name: "recent"},
	}
	out := WireNodes(nodes)

	if !out[0].Writable || out[0].PKCol != "id" {
		t.Errorf("users should be writable by id, got %+v", out[0])
	}
	avatar := out[0].Columns[1]
	if avatar.Editable {
		t.Error("a BLOB column must not be editable")
	}
	if avatar.Encoding != EncBase64 {
		t.Errorf("a BLOB column should travel as base64, got %q", avatar.Encoding)
	}
	if out[0].Columns[0].Encoding != EncText {
		t.Errorf("an INTEGER column should travel as text, got %q", out[0].Columns[0].Encoding)
	}
	if out[1].Writable {
		t.Error("a composite primary key is not addressable, so it is not writable")
	}
	if out[2].Writable || out[2].PKCol != "" {
		t.Error("a view has no rows to write")
	}
	if out[0].Key != "users" {
		t.Errorf("key = %q, want %q", out[0].Key, "users")
	}
	if out[0].Kind != "table" || out[2].Kind != "view" {
		t.Errorf("kinds should be names, got %q and %q", out[0].Kind, out[2].Kind)
	}
}

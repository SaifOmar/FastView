package ui

import (
	"testing"

	"fastview/internal/db"
)

func TestDefaultWidths(t *testing.T) {
	tests := []struct {
		name  string
		cols  []db.Column
		first int // expected first width; others always 120
	}{
		{"text-ish first col", []db.Column{{Name: "a", DBType: "TEXT"}, {Name: "b", DBType: "INTEGER"}}, 220},
		{"numeric first col", []db.Column{{Name: "id", DBType: "INTEGER"}, {Name: "b", DBType: "TEXT"}}, 120},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := DefaultWidths(tt.cols)
			if len(w) != len(tt.cols) {
				t.Fatalf("got %d widths, want %d", len(w), len(tt.cols))
			}
			if int(w[0]) != tt.first {
				t.Errorf("first width = %v, want %d", w[0], tt.first)
			}
			for i := 1; i < len(w); i++ {
				if int(w[i]) != 120 {
					t.Errorf("width[%d] = %v, want 120", i, w[i])
				}
			}
		})
	}
}

func TestFormatCell(t *testing.T) {
	tests := []struct {
		name   string
		col    db.Column
		raw    []byte
		txt    string
		isNull bool
	}{
		{"null cell", db.Column{DBType: "TEXT"}, nil, "NULL", true},
		{"empty cell treated as null", db.Column{DBType: "TEXT"}, []byte{}, "NULL", true},
		{"plain text", db.Column{DBType: "TEXT"}, []byte("hello"), "hello", false},
		{"blob renders size", db.Column{DBType: "BLOB"}, make([]byte, 42), "<blob 42 B>", false},
		{"binary variant", db.Column{DBType: "VARBINARY(16)"}, make([]byte, 7), "<blob 7 B>", false},
		{"blob type but empty is null", db.Column{DBType: "BLOB"}, nil, "NULL", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			txt, isNull := FormatCell(tt.col, tt.raw)
			if txt != tt.txt || isNull != tt.isNull {
				t.Errorf("FormatCell(%s) = (%q, %v), want (%q, %v)",
					tt.col.DBType, txt, isNull, tt.txt, tt.isNull)
			}
		})
	}
}

func TestNextSort(t *testing.T) {
	tests := []struct {
		cur, want db.SortDir
	}{
		{db.SortNone, db.SortAsc},
		{db.SortAsc, db.SortDesc},
		{db.SortDesc, db.SortNone},
	}
	for _, tt := range tests {
		if got := NextSort(tt.cur); got != tt.want {
			t.Errorf("NextSort(%d) = %d, want %d", tt.cur, got, tt.want)
		}
	}
}

func TestSortGlyph(t *testing.T) {
	tests := []struct {
		activeCol string
		dir       db.SortDir
		col       string
		want      string
	}{
		{"name", db.SortAsc, "name", " ▲"},
		{"name", db.SortDesc, "name", " ▼"},
		{"name", db.SortAsc, "age", ""},
		{"name", db.SortNone, "name", ""},
		{"", db.SortAsc, "name", ""},
	}
	for _, tt := range tests {
		got := sortGlyph(tt.activeCol, tt.dir, tt.col)
		if got != tt.want {
			t.Errorf("sortGlyph(%q, %d, %q) = %q, want %q", tt.activeCol, tt.dir, tt.col, got, tt.want)
		}
	}
}

func TestSplitRow(t *testing.T) {
	tests := []struct {
		row  []byte
		want []string
	}{
		{[]byte("a\tb\tc"), []string{"a", "b", "c"}},
		{[]byte("single"), []string{"single"}},
		{[]byte("a\t\tc"), []string{"a", "", "c"}}, // empty middle field = NULL (interim encoding)
		{nil, []string{""}},
	}
	for _, tt := range tests {
		got := splitRow(tt.row)
		if len(got) != len(tt.want) {
			t.Fatalf("splitRow(%q): got %d fields, want %d", tt.row, len(got), len(tt.want))
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Errorf("splitRow(%q)[%d] = %q, want %q", tt.row, i, got[i], tt.want[i])
			}
		}
	}
}

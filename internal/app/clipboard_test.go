package app

import "testing"

func TestTSV(t *testing.T) {
	tests := []struct {
		name  string
		cells [][]byte
		want  string
	}{
		{"empty row", [][]byte{}, ""},
		{"plain cells", [][]byte{[]byte("a"), []byte("b")}, "a\tb"},
		{"nil is empty", [][]byte{[]byte("a"), nil, []byte("c")}, "a\t\tc"},
		{"tab flattened", [][]byte{[]byte("a\tb")}, "a b"},
		{"newline flattened", [][]byte{[]byte("x\ny\r\nz")}, "x y z"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := TSV(tt.cells); got != tt.want {
				t.Fatalf("TSV(%q) = %q, want %q", tt.cells, got, tt.want)
			}
		})
	}
}

func TestTSVFormulaDefused(t *testing.T) {
	got := TSV([][][]byte{{[]byte("=cmd()")}}[0])
	if got != "'=cmd()" {
		t.Fatalf("formula prefix should be defused, got %q", got)
	}
}

func TestTSVRows(t *testing.T) {
	rows := [][][]byte{
		{[]byte("id"), []byte("name")},
		{[]byte("1"), []byte("Ada")},
	}
	want := "id\tname\n1\tAda"
	if got := TSVRows(rows); got != want {
		t.Fatalf("TSVRows = %q, want %q", got, want)
	}
}

package ui

import "testing"

func TestDetailHeaderText(t *testing.T) {
	tests := []struct {
		table string
		idx   int
		want  string
	}{
		{"users", 0, "row #1 · users"},
		{"main.orders", 499, "row #500 · main.orders"},
	}
	for _, tt := range tests {
		if got := DetailHeaderText(tt.table, tt.idx); got != tt.want {
			t.Errorf("DetailHeaderText(%q, %d) = %q, want %q", tt.table, tt.idx, got, tt.want)
		}
	}
}

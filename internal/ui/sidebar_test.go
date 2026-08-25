package ui

import (
	"testing"

	"fastview/internal/db"
)

func sampleNodes() []db.Node {
	cols := []db.Column{
		{Name: "id", DBType: "INTEGER", IsPK: true},
		{Name: "name", DBType: "TEXT"},
	}
	return []db.Node{
		{Kind: db.KindTable, Name: "users", Columns: cols, EstRows: 1200},
		{Kind: db.KindView, Name: "v_all"},
		{Kind: db.KindIndex, Name: "idx_users_name"},
		{Kind: db.KindTable, Schema: "main", Name: "orders", EstRows: 3_400_000},
	}
}

func rowKeys(rows []sidebarRow) []string {
	keys := make([]string, len(rows))
	for i, r := range rows {
		keys[i] = r.key
	}
	return keys
}

func TestFlattenGrouping(t *testing.T) {
	s := NewSidebar()
	rows := s.flatten(SidebarProps{Nodes: sampleNodes()})
	var groups []string
	for _, r := range rows {
		if r.kind == rowGroup {
			groups = append(groups, r.label)
		}
	}
	want := []string{"Tables ▾", "Views ▾", "Indexes ▾"}
	if len(groups) != len(want) {
		t.Fatalf("groups = %v, want %v", groups, want)
	}
	for i := range want {
		if groups[i] != want[i] {
			t.Errorf("group[%d] = %q, want %q", i, groups[i], want[i])
		}
	}
}

func TestFlattenCollapseMemory(t *testing.T) {
	s := NewSidebar()
	p := SidebarProps{Nodes: sampleNodes()}

	s.ToggleGroup("Tables")
	rows := s.flatten(p)
	for _, k := range rowKeys(rows) {
		if k == "users" || k == "main.orders" {
			t.Errorf("table %q visible though group collapsed", k)
		}
	}

	s.ToggleGroup("Tables") // re-expand
	rows = s.flatten(p)
	found := false
	for _, k := range rowKeys(rows) {
		if k == "users" {
			found = true
		}
	}
	if !found {
		t.Error("users missing after re-expanding Tables")
	}
}

func TestFlattenChildrenAndLazyExpand(t *testing.T) {
	s := NewSidebar()
	lazyCalls := 0
	p := SidebarProps{
		Nodes: sampleNodes(),
		OnExpand: func(n db.Node) []db.Column {
			lazyCalls++
			return []db.Column{{Name: "lazy_col", DBType: "TEXT"}}
		},
	}

	s.ExpandNode("users", true)
	rows := s.flatten(p)
	var children []sidebarRow
	for _, r := range rows {
		if r.kind == rowChild && r.key == "users#0" {
			children = append(children, r)
		}
	}
	if len(children) != 1 {
		t.Fatalf("want 1 inline child for users, got %d", len(children))
	}
	if lazyCalls != 0 {
		t.Errorf("OnExpand called despite Columns present")
	}

	s.ExpandNode("v_all", true) // view has no Columns → lazy path
	rows = s.flatten(p)
	var lazy []string
	for _, r := range rows {
		if r.kind == rowChild && r.key == "v_all#0" {
			lazy = append(lazy, r.label)
		}
	}
	if len(lazy) != 1 || lazy[0] != "lazy_col" {
		t.Errorf("lazy children = %v, want [lazy_col]", lazy)
	}
	if lazyCalls != 1 {
		t.Errorf("OnExpand called %d times, want 1", lazyCalls)
	}
}

func TestFlattenSchemaPrefixAndEstRows(t *testing.T) {
	s := NewSidebar()
	rows := s.flatten(SidebarProps{Nodes: sampleNodes()})
	for _, r := range rows {
		switch r.key {
		case "main.orders":
			if r.dim != "main." {
				t.Errorf("schema prefix = %q, want %q", r.dim, "main.")
			}
			if r.right != "3.4M" {
				t.Errorf("EstRows hint = %q, want 3.4M", r.right)
			}
		case "users":
			if r.dim != "" {
				t.Errorf("sqlite table should have empty schema prefix, got %q", r.dim)
			}
			if r.right != "1.2k" {
				t.Errorf("EstRows hint = %q, want 1.2k", r.right)
			}
		case "idx_users_name":
			if r.EstRowsHint() {
				t.Error("index rows should not carry an estimate")
			}
		}
	}
}

// EstRowsHint is a tiny test helper on the row value.
func (r sidebarRow) EstRowsHint() bool { return r.right != "" }

func TestFormatEstRows(t *testing.T) {
	tests := map[int64]string{
		0: "0", 42: "42", 999: "999",
		1000: "1k", 1200: "1.2k", 3400000: "3.4M",
	}
	for in, want := range tests {
		if got := formatEstRows(in); got != want {
			t.Errorf("formatEstRows(%d) = %q, want %q", in, got, want)
		}
	}
}

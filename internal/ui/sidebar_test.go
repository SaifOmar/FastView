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
	want := []string{"Tables", "Views", "Indexes"}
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

func TestCursorStep(t *testing.T) {
	// Expanded so column children are part of the walk; the cursor must be able
	// to land on any painted row, not just tables.
	nodes := sampleNodes()
	s := NewSidebar()
	s.ExpandNode("users", true)
	props := SidebarProps{Nodes: nodes}

	first := s.CursorStep(props, "", 0)
	if first != "" {
		t.Errorf("stepping from an empty key = %q, want no move (the cursor is seeded by CursorEdge)", first)
	}
	if got := s.CursorEdge(props, false); got != "Tables" {
		t.Fatalf("seeding the cursor on an empty key = %q, want %q", got, "Tables")
	}

	tests := []struct {
		name  string
		from  string
		delta int
		want  string
	}{
		{"down from first group", "Tables", 1, "users"},
		{"down to a column child", "users", 1, "users#0"},
		{"down past the last child reaches the next table", "users#1", 1, "main.orders"},
		{"down into the next group", "main.orders", 1, "Views"},
		{"up from second row", "users", -1, "Tables"},
		{"up from the first row is a dead end", "Tables", -1, ""},
		{"down from the last row is a dead end", "idx_users_name", 1, ""},
		{"a huge delta runs off the end", "Tables", 999, ""},
		{"a huge negative delta runs off the start", "idx_users_name", -999, ""},
		{"an unknown key reports no move", "ghost", 1, ""},
		{"staying put keeps the same row", "users", 0, "users"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := s.CursorStep(props, tt.from, tt.delta); got != tt.want {
				t.Errorf("CursorStep(%q, %d) = %q, want %q", tt.from, tt.delta, got, tt.want)
			}
		})
	}
}

// Walking down then back up must land where it started, or the cursor drifts
// out of the tree over a long session.
func TestCursorStepRoundTrip(t *testing.T) {
	s := NewSidebar()
	props := SidebarProps{Nodes: sampleNodes()}
	all := rowKeys(s.flatten(props))
	cur := s.CursorEdge(props, false)
	for i := 0; i < len(all)+5; i++ {
		next := s.CursorStep(props, cur, 1)
		if next == "" {
			break
		}
		cur = next
	}
	if cur != all[len(all)-1] {
		t.Errorf("walking down ended at %q, want the last row %q", cur, all[len(all)-1])
	}
	for i := 0; i < len(all)+5; i++ {
		prev := s.CursorStep(props, cur, -1)
		if prev == "" {
			break
		}
		cur = prev
	}
	if cur != all[0] {
		t.Errorf("walking back up ended at %q, want the first row %q", cur, all[0])
	}
}

// Collapsing a group must not strand the cursor on a row that is no longer
// painted.
func TestCursorStepAfterCollapse(t *testing.T) {
	s := NewSidebar()
	props := SidebarProps{Nodes: sampleNodes()}
	s.ExpandNode("users", true)
	if got := s.CursorStep(props, "users#1", 1); got == "" {
		t.Fatal("expected a row after the expanded users children")
	}
	s.ToggleGroup("Tables")
	if got := s.CursorStep(props, "users#1", 1); got != "" {
		t.Errorf("a collapsed-away row reported a move to %q, want no move", got)
	}
}

func TestCursorActivate(t *testing.T) {
	s := NewSidebar()
	props := SidebarProps{Nodes: sampleNodes()}

	if n, ok := s.CursorActivate(props, "main.orders"); !ok || n.Name != "orders" {
		t.Errorf("activating the orders row = (%q, %v), want (orders, true)", n.Name, ok)
	}
	// Groups and column children are navigation stops, not tables to load.
	if _, ok := s.CursorActivate(props, "Tables"); ok {
		t.Error("activating a group row should not load a table")
	}
	s.ExpandNode("users", true)
	if _, ok := s.CursorActivate(props, "users#0"); ok {
		t.Error("activating a column child should not load a table")
	}
	if _, ok := s.CursorActivate(props, "ghost"); ok {
		t.Error("activating an unknown key should not load a table")
	}
}

func TestCursorToggle(t *testing.T) {
	s := NewSidebar()
	props := SidebarProps{Nodes: sampleNodes()}

	// Groups collapse.
	s.CursorToggle(props, "Tables")
	if !s.collapsedGroups["Tables"] {
		t.Error("toggling a group row should collapse it")
	}
	s.CursorToggle(props, "Tables")
	if s.collapsedGroups["Tables"] {
		t.Error("toggling a group row again should expand it")
	}

	// Table rows toggle their column children.
	s.CursorToggle(props, "users")
	if !s.expandedNodes["users"] {
		t.Error("toggling a table row should show its columns")
	}
	// A column child and an unknown key are both no-ops.
	s.CursorToggle(props, "users#0")
	s.CursorToggle(props, "ghost")
	if len(s.flatten(props)) == 0 {
		t.Error("the tree collapsed unexpectedly")
	}
}

func TestCursorEdge(t *testing.T) {
	s := NewSidebar()
	props := SidebarProps{Nodes: sampleNodes()}

	all := rowKeys(s.flatten(props))
	if got := s.CursorEdge(props, false); got != all[0] {
		t.Errorf("CursorEdge(first) = %q, want %q", got, all[0])
	}
	if got := s.CursorEdge(props, true); got != all[len(all)-1] {
		t.Errorf("CursorEdge(last) = %q, want %q", got, all[len(all)-1])
	}

	// Collapsing everything must not leave End pointing at a hidden row.
	s.ToggleGroup("Tables")
	s.ToggleGroup("Views")
	s.ToggleGroup("Indexes")
	visible := rowKeys(s.flatten(props))
	if got := s.CursorEdge(props, true); got != visible[len(visible)-1] {
		t.Errorf("End after collapsing every group = %q, want %q", got, visible[len(visible)-1])
	}

	// With no catalog nodes the tree still paints its three group headers, so
	// the cursor has somewhere to land. Activating those is a no-op, which
	// TestCursorActivate covers.
	if got := s.CursorEdge(SidebarProps{}, false); got != "Tables" {
		t.Errorf("CursorEdge(first) on a node-less catalog = %q, want the first group", got)
	}
	if got := s.CursorEdge(SidebarProps{}, true); got != "Indexes" {
		t.Errorf("CursorEdge(last) on a node-less catalog = %q, want the last group", got)
	}
}

package ui

import (
	"image"
	"slices"
	"testing"

	"gioui.org/unit"
	"gioui.org/widget"

	"fastview/internal/db"
	"fastview/internal/ui/theme"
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
		// An empty string is a real value, not NULL: since P5-C1 the editor can
		// write one, and rendering it as NULL would show the user the wrong thing.
		{"empty string is not null", db.Column{DBType: "TEXT"}, []byte{}, "", false},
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

func TestHasSortGlyph(t *testing.T) {
	tests := []struct {
		activeCol string
		dir       db.SortDir
		col       string
		want      bool
	}{
		{"name", db.SortAsc, "name", true},
		{"name", db.SortDesc, "name", true},
		{"name", db.SortAsc, "age", false},
		{"name", db.SortNone, "name", false},
		{"", db.SortAsc, "name", false},
	}
	for _, tt := range tests {
		got := hasSortGlyph(tt.activeCol, tt.dir, tt.col)
		if got != tt.want {
			t.Errorf("hasSortGlyph(%q, %d, %q) = %v, want %v", tt.activeCol, tt.dir, tt.col, got, tt.want)
		}
	}
}

func TestSortAsc(t *testing.T) {
	if !sortAsc(db.SortAsc) {
		t.Error("sortAsc(SortAsc) = false, want true")
	}
	if sortAsc(db.SortDesc) {
		t.Error("sortAsc(SortDesc) = true, want false")
	}
	if sortAsc(db.SortNone) {
		t.Error("sortAsc(SortNone) = true, want false")
	}
}

// px is a 1:1 metric so expected pixel values in these tests stay readable.
var px = unit.Metric{PxPerDp: 1, PxPerSp: 1}

func TestCellBounds(t *testing.T) {
	widths := []unit.Dp{220, 120, 80}
	tests := []struct {
		name string
		col  int
		x, w int
	}{
		{"first column starts at the origin", 0, 0, 220},
		{"second column follows the first", 1, 220, 120},
		{"third column accumulates both", 2, 340, 80},
		{"past the last column has no width", 3, 420, 0},
		{"a negative index is empty", -1, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x, w := cellBounds(widths, tt.col, px)
			if x != tt.x || w != tt.w {
				t.Errorf("cellBounds(%d) = (%d, %d), want (%d, %d)", tt.col, x, w, tt.x, tt.w)
			}
		})
	}
}

func TestCellBoundsEmptyWidths(t *testing.T) {
	if x, w := cellBounds(nil, 0, px); x != 0 || w != 0 {
		t.Errorf("cellBounds(nil, 0) = (%d, %d), want (0, 0)", x, w)
	}
}

func TestTotalWidth(t *testing.T) {
	if got := totalWidth([]unit.Dp{220, 120, 80}, px); got != 420 {
		t.Errorf("totalWidth = %d, want 420", got)
	}
	if got := totalWidth(nil, px); got != 0 {
		t.Errorf("totalWidth(nil) = %d, want 0", got)
	}
}

func TestClampColW(t *testing.T) {
	tests := []struct {
		name     string
		in, want unit.Dp
	}{
		{"a normal width is untouched", 220, 220},
		{"below the minimum clamps up", 10, MinColW},
		{"exactly the minimum is kept", MinColW, MinColW},
		{"zero clamps to the minimum", 0, MinColW},
		{"negative clamps to the minimum", -500, MinColW},
		{"above the maximum clamps down", 99999, MaxColW},
		{"exactly the maximum is kept", MaxColW, MaxColW},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := clampColW(tt.in); got != tt.want {
				t.Errorf("clampColW(%v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestWidthsFor(t *testing.T) {
	cols := []db.Column{{Name: "a", DBType: "TEXT"}, {Name: "b", DBType: "INTEGER"}}
	g := NewGrid()

	// No stored widths yet: spec defaults.
	if got := g.widthsFor(GridProps{Columns: cols, TableKey: "users"}); !slices.Equal(got, []unit.Dp{220, 120}) {
		t.Errorf("unstored table widths = %v, want the spec defaults [220 120]", got)
	}

	// A stored set for another table must not leak in.
	g.widths["other"] = []unit.Dp{999, 999}
	if got := g.widthsFor(GridProps{Columns: cols, TableKey: "users"}); !slices.Equal(got, []unit.Dp{220, 120}) {
		t.Errorf("another table's widths leaked: %v", got)
	}

	// Resized widths come back for their own table.
	g.widths["users"] = []unit.Dp{300, 150}
	if got := g.widthsFor(GridProps{Columns: cols, TableKey: "users"}); !slices.Equal(got, []unit.Dp{300, 150}) {
		t.Errorf("stored widths = %v, want [300 150]", got)
	}

	// A schema change under the same key drops the stale set.
	g.widths["users"] = []unit.Dp{300}
	got := g.widthsFor(GridProps{Columns: cols, TableKey: "users"})
	if !slices.Equal(got, []unit.Dp{220, 120}) {
		t.Errorf("widths after a column-count change = %v, want the spec defaults", got)
	}
}

func TestSetColWidthStoresAndClamps(t *testing.T) {
	g := NewGrid()
	g.curKey = "users"
	g.widthsD = []unit.Dp{220, 120, 80}

	g.setColWidth(1, 400)
	if g.widthsD[1] != 400 {
		t.Errorf("widthsD[1] = %v, want 400", g.widthsD[1])
	}
	if got := g.widths["users"]; !slices.Equal(got, []unit.Dp{220, 400, 80}) {
		t.Errorf("stored widths = %v, want [220 400 80]", got)
	}

	// Out-of-range indices are ignored rather than panicking.
	g.setColWidth(-1, 100)
	g.setColWidth(99, 100)
	if !slices.Equal(g.widths["users"], []unit.Dp{220, 400, 80}) {
		t.Errorf("an out-of-range index corrupted the store: %v", g.widths["users"])
	}

	// A drag below the minimum is clamped before it is stored.
	g.setColWidth(1, 1)
	if g.widths["users"][1] != MinColW {
		t.Errorf("a too-small drag stored %v, want the %v minimum", g.widths["users"][1], MinColW)
	}
}

// The stored slice must be a copy: handing back the live slice would let a
// later frame mutate the "stored" widths in place, which is exactly the aliasing
// that makes per-table state leak across tables.
func TestSetColWidthStoresACopy(t *testing.T) {
	g := NewGrid()
	g.curKey = "users"
	g.widthsD = []unit.Dp{220, 120}
	g.setColWidth(0, 300)

	g.widthsD[0] = 111
	if got := g.widths["users"]; !slices.Equal(got, []unit.Dp{300, 120}) {
		t.Errorf("the store aliased the live slice: %v", got)
	}
}

// EnsureCellVisible must never scroll past the content, and must be inert
// before the first Layout when there is no geometry yet.
func TestEnsureCellVisible(t *testing.T) {
	g := NewGrid()
	g.widthsD = []unit.Dp{100, 100, 100, 100, 100} // 500px of columns
	g.viewportW = 200
	g.metric = px
	g.hList.Position = widget.List{}.Position
	g.hList.Position.Length = 500

	// No geometry yet (Length 0) must be a no-op, not a divide by zero.
	g.EnsureCellVisible(0)

	// A column already fully inside the viewport does not move the offset.
	g.hList.Position.Offset = 0
	g.EnsureCellVisible(1) // x=100, w=100, ends at 200 = the right edge
	if g.hList.Position.Offset != 0 {
		t.Errorf("a visible column scrolled the viewport to %d, want 0", g.hList.Position.Offset)
	}

	// Moving right past the edge scrolls by the minimum that brings the cell
	// fully into view, plus 8px of breathing room.
	g.hList.Position.Offset = 0
	g.EnsureCellVisible(3) // x=300, w=100 → 300+100+8-200
	if g.hList.Position.Offset != 208 {
		t.Errorf("scrolling to column 3 gave offset %d, want 208", g.hList.Position.Offset)
	}

	// Moving back left past the leading edge parks the cell 8px from the left.
	g.EnsureCellVisible(0)
	if g.hList.Position.Offset != 0 {
		t.Errorf("scrolling back to column 0 gave offset %d, want 0", g.hList.Position.Offset)
	}

	// An out-of-range column must not corrupt the offset.
	g.hList.Position.Offset = 100
	g.EnsureCellVisible(99)
	g.EnsureCellVisible(-1)
	if g.hList.Position.Offset != 100 {
		t.Errorf("an out-of-range column moved the offset to %d, want it unchanged at 100", g.hList.Position.Offset)
	}

	// The offset can never exceed the scrollable range.
	g.hList.Position.Offset = 9999
	g.EnsureCellVisible(0)
	if got := g.hList.Position.Offset; got != 0 || g.hList.Position.Offset > 300 {
		t.Errorf("offset %d escaped the clamp", got)
	}
}

func TestEditableCell(t *testing.T) {
	tests := []struct {
		dbType string
		want   bool
	}{
		{"INTEGER", true},
		{"TEXT", true},
		{"REAL", true},
		{"NUMERIC", true},
		{"BOOLEAN", true},
		{"TIMESTAMP", true},
		{"VARCHAR(20)", true},
		{"", true},
		// BLOB and binary types have no text round-trip: the cell renders as
		// "<blob N B>" and Postgres bytea arrives as \x hex.
		{"BLOB", false},
		{"VARBINARY(16)", false},
		{"blob", false},
		{"BINARY", false},
	}
	for _, tt := range tests {
		t.Run(tt.dbType, func(t *testing.T) {
			if got := EditableCell(db.Column{DBType: tt.dbType}); got != tt.want {
				t.Errorf("EditableCell(%q) = %v, want %v", tt.dbType, got, tt.want)
			}
		})
	}
}

func TestEditableOutOfRange(t *testing.T) {
	cols := []db.Column{{Name: "a"}}
	if Editable(cols, -1) {
		t.Error("a negative index reported editable")
	}
	if Editable(cols, 5) {
		t.Error("an out-of-range index reported editable")
	}
}

func TestParseEditValue(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		nullable bool
		wantVal  string
		wantNil  bool
		notNull  bool
	}{
		{"plain text", "hello", true, "hello", false, false},
		// The empty string is a real value, not NULL: db.go defines nil as NULL.
		{"empty string stays empty", "", true, "", false, false},
		{"NULL on a nullable column becomes SQL NULL", "NULL", true, "", true, false},
		{"lowercase null too", "null", true, "", true, false},
		{"mixed case null too", "Null", true, "", true, false},
		// Typing NULL into a NOT NULL column is a slip, not an intent.
		{"NULL on a NOT NULL column is refused", "NULL", false, "", true, true},
		{"lowercase null on a NOT NULL column is refused", "null", false, "", true, true},
		// Only the bare token is NULL; "NULLX" is text.
		{"NULL with a suffix is text", "NULLX", true, "NULLX", false, false},
		{"lowercase null with a prefix is text", "xnull", true, "xnull", false, false},
		{"null with surrounding spaces is text", " NULL ", true, " NULL ", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			val, notNull := ParseEditValue(tt.text, tt.nullable)
			if notNull != tt.notNull {
				t.Errorf("notNull = %v, want %v", notNull, tt.notNull)
			}
			if tt.wantNil {
				if val != nil {
					t.Errorf("val = %q, want nil for SQL NULL", val)
				}
				return
			}
			if val == nil {
				t.Fatalf("val = nil, want %q", tt.wantVal)
			}
			if string(val) != tt.wantVal {
				t.Errorf("val = %q, want %q", val, tt.wantVal)
			}
		})
	}
}

// A pending gesture must be reported exactly once. Reading the field and
// clearing only one of its coordinates is what made the context menu open on
// its own: a zero-valued Row reads as "row 0", not "nothing pending".
func TestPendingRequestsAreOneShot(t *testing.T) {
	g := NewGrid()

	if _, ok := g.TakePendingMenu(); ok {
		t.Error("a fresh grid reported a pending menu request")
	}
	if _, ok := g.TakePendingEdit(); ok {
		t.Error("a fresh grid reported a pending edit request")
	}
	if _, ok := g.TakePendingCursor(); ok {
		t.Error("a fresh grid reported a pending cursor request")
	}

	// Simulate the three gestures setting their flags.
	g.pendingMenu, g.hasMenu = GridTarget{Row: 2, Col: 1}, true
	g.pendingEdit, g.hasEdit = GridTarget{Row: 2, Col: 1, Replace: true}, true
	g.pendingCur, g.hasCursor = GridTarget{Row: 2, Col: 1}, true

	// Read all three: the first round gets the values.
	mt, ok := g.TakePendingMenu()
	if !ok || mt.Row != 2 || mt.Col != 1 {
		t.Fatalf("TakePendingMenu = (%+v, %v), want row 2 col 1", mt, ok)
	}
	et, ok := g.TakePendingEdit()
	if !ok || et.Row != 2 || !et.Replace {
		t.Fatalf("TakePendingEdit = (%+v, %v), want row 2 Replace", et, ok)
	}
	ct, ok := g.TakePendingCursor()
	if !ok || ct.Row != 2 {
		t.Fatalf("TakePendingCursor = (%+v, %v), want row 2", ct, ok)
	}

	// The second round must get nothing. This is the bug: with the old
	// clear-one-coordinate scheme, a zero-valued Row read as "row 0" and the
	// shell treated it as a fresh gesture every frame.
	if _, ok := g.TakePendingMenu(); ok {
		t.Error("a menu request was reported twice")
	}
	if _, ok := g.TakePendingEdit(); ok {
		t.Error("an edit request was reported twice")
	}
	if _, ok := g.TakePendingCursor(); ok {
		t.Error("a cursor request was reported twice")
	}
}

func TestCellAt(t *testing.T) {
	g := NewGrid()
	g.metric = px                       // 1:1, so dp == px in the expectations
	g.widthsD = []unit.Dp{100, 200, 50} // 350px of columns
	g.lastRowCount = 10

	rowH := px.Dp(theme.GridRowH)
	tests := []struct {
		name    string
		at      image.Point
		wantRow int
		wantCol int
		ok      bool
	}{
		{"the first cell", image.Pt(0, 0), 0, 0, true},
		{"inside the first column", image.Pt(99, rowH), 1, 0, true},
		{"the second column starts at 100", image.Pt(100, rowH), 1, 1, true},
		{"the third column starts at 300", image.Pt(300, rowH), 1, 2, true},
		{"past the last column clamps to it", image.Pt(999, rowH), 1, 2, true},
		{"a point below the data resolves to nothing", image.Pt(0, rowH*10), 0, 0, false},
		{"a point above the viewport resolves to nothing", image.Pt(0, -1), 0, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := g.CellAt(tt.at)
			if ok != tt.ok {
				t.Fatalf("ok = %v, want %v", ok, tt.ok)
			}
			if !ok {
				return
			}
			if got.Row != tt.wantRow || got.Col != tt.wantCol {
				t.Errorf("CellAt(%v) = (%d,%d), want (%d,%d)", tt.at, got.Row, got.Col, tt.wantRow, tt.wantCol)
			}
		})
	}
}

// Before the first Layout there is no geometry, so a click must resolve to
// nothing rather than to row 0 of a guess.
func TestCellAtBeforeLayout(t *testing.T) {
	g := NewGrid()
	if _, ok := g.CellAt(image.Pt(10, 10)); ok {
		t.Error("CellAt resolved with no widths set")
	}
}

// colAt maps x to a column; the last column absorbs any overshoot, so a click
// in the dead space to the right of the grid still targets the last column
// rather than failing.
func TestColAt(t *testing.T) {
	g := NewGrid()
	g.metric = px
	g.widthsD = []unit.Dp{100, 200}
	tests := []struct {
		x    int
		want int
	}{
		{0, 0},
		{99, 0},
		{100, 1},
		{299, 1},
		{300, 1},
		{5000, 1},
	}
	for _, tt := range tests {
		if got := g.colAt(tt.x); got != tt.want {
			t.Errorf("colAt(%d) = %d, want %d", tt.x, got, tt.want)
		}
	}
	if got := g.colAt(0); got != 0 {
		t.Errorf("colAt with no widths = %d, want 0", got)
	}
}

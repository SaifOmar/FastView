package theme

import (
	"context"
	"strings"
	"testing"

	"fastview/internal/db"
)

func testConn() *FakeConn { return NewFakeConn(120) }

func TestFakeCatalogGrouping(t *testing.T) {
	nodes, err := testConn().Catalog(context.Background())
	if err != nil {
		t.Fatalf("Catalog: %v", err)
	}
	got := map[db.NodeKind]int{}
	for _, n := range nodes {
		got[n.Kind]++
	}
	// Four tables: users, orders, events, and notes. notes exists so the insert
	// path has a table with no NOT NULL column but its key.
	want := map[db.NodeKind]int{db.KindTable: 4, db.KindView: 1, db.KindIndex: 2}
	for kind, n := range want {
		if got[kind] != n {
			t.Errorf("kind %d: got %d nodes, want %d", kind, got[kind], n)
		}
	}
}

func TestFakePageWindows(t *testing.T) {
	tests := []struct {
		name      string
		q         db.PageQuery
		wantRows  int
		wantFirst string // first cell of first row (id column)
	}{
		{"first page", db.PageQuery{Table: "users", Limit: 50}, 50, "1"},
		{"middle page", db.PageQuery{Table: "users", Offset: 100, Limit: 50}, 20, "101"},
		{"offset past end", db.PageQuery{Table: "users", Offset: 500, Limit: 50}, 0, ""},
		{"schema-qualified name", db.PageQuery{Table: "main.users", Limit: 10}, 10, "1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := testConn().Page(context.Background(), tt.q)
			if err != nil {
				t.Fatalf("Page: %v", err)
			}
			if len(p.Rows) != tt.wantRows {
				t.Fatalf("got %d rows, want %d", len(p.Rows), tt.wantRows)
			}
			if len(p.Rows) > 0 && string(p.Rows[0][0]) != tt.wantFirst {
				t.Errorf("first id = %s, want %s", p.Rows[0][0], tt.wantFirst)
			}
		})
	}
}

func TestFakeDeterministic(t *testing.T) {
	q := db.PageQuery{Table: "orders", Offset: 7, Limit: 25, SortCol: "product", SortDir: db.SortAsc}
	c := testConn()
	a, _ := c.Page(context.Background(), q)
	b, _ := c.Page(context.Background(), q)
	for i := range a.Rows {
		for j := range a.Rows[i] {
			if string(a.Rows[i][j]) != string(b.Rows[i][j]) {
				t.Fatalf("row %d col %d differs across identical queries: %q vs %q",
					i, j, a.Rows[i][j], b.Rows[i][j])
			}
		}
	}
}

func TestFakeSortNumericAware(t *testing.T) {
	c := testConn()
	asc, _ := c.Page(context.Background(), db.PageQuery{Table: "users", Limit: 120, SortCol: "id", SortDir: db.SortAsc})
	desc, _ := c.Page(context.Background(), db.PageQuery{Table: "users", Limit: 120, SortCol: "id", SortDir: db.SortDesc})
	if len(asc.Rows) == 0 || len(asc.Rows) != len(desc.Rows) {
		t.Fatalf("row counts differ: %d vs %d", len(asc.Rows), len(desc.Rows))
	}
	if firstID := string(asc.Rows[0][0]); firstID != "1" {
		t.Errorf("asc by id starts at %s, want 1", firstID)
	}
	if lastID := string(desc.Rows[0][0]); lastID != "120" {
		t.Errorf("desc by id starts at %s, want 120 (numeric order, not lexical)", lastID)
	}
	n := len(asc.Rows)
	for i := range asc.Rows {
		a, d := string(asc.Rows[i][0]), string(desc.Rows[n-1-i][0])
		if a != d {
			t.Fatalf("desc is not reversed asc at row %d: %q vs %q", i, a, d)
		}
	}
}

func TestFakeNullAndBlobCells(t *testing.T) {
	p, err := testConn().Page(context.Background(), db.PageQuery{Table: "users", Limit: 120})
	if err != nil {
		t.Fatalf("Page: %v", err)
	}
	var sawNull, sawBinarySafeBlob bool
	for _, row := range p.Rows {
		if row[2] == nil || row[3] == nil || row[5] == nil {
			sawNull = true
		}
		blob := row[5]
		if blob != nil && len(blob) > 8 {
			sawBinarySafeBlob = true
			for _, b := range blob {
				if b < 0x20 && b != '\t' && b != '\n' && b != '\r' {
					// binary-safe means arbitrary bytes are fine now
					continue
				}
			}
		}
	}
	if !sawNull {
		t.Error("no NULL cells generated for nullable columns")
	}
	if !sawBinarySafeBlob {
		t.Error("no BLOB bytes generated for avatar column")
	}
}

func TestFakeErrors(t *testing.T) {
	tests := []struct {
		name    string
		q       db.PageQuery
		wantErr string
	}{
		{
			name:    "unknown table",
			q:       db.PageQuery{Table: "nope", Limit: 10},
			wantErr: `unknown table "nope"`,
		},
		{
			name:    "unknown sort column",
			q:       db.PageQuery{Table: "users", Limit: 10, SortCol: "password_hash"},
			wantErr: `unknown sort column`,
		},
		{
			name:    "zero limit",
			q:       db.PageQuery{Table: "users"},
			wantErr: "limit must be > 0",
		},
		{
			name:    "injection via filter identifiers",
			q:       db.PageQuery{Table: "users", Limit: 10, Filter: "name = 'a'; DROP TABLE users--"},
			wantErr: "unknown identifier(s)",
		},
		{
			name:    "filter references foreign column",
			q:       db.PageQuery{Table: "users", Limit: 10, Filter: "salary > 10 AND age < 30"},
			wantErr: "unknown identifier(s) in filter: salary",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := testConn().Page(context.Background(), tt.q)
			if err == nil {
				t.Fatal("want error, got nil")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error %q does not contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestFakeFilterAccepted(t *testing.T) {
	tests := []struct {
		table  string
		filter string
	}{
		{"users", ""},
		{"users", "age > 30 AND email LIKE '%@example.com'"},
		{"users", "name IS NOT NULL"},
		{"users", "id IN (1, 2, 3)"},
		{"orders", "price BETWEEN 5.5 AND 99 OR qty = 3"},
		{"orders", "(note = 'x' OR note IS NULL)"},
		{"orders", "main.orders.user_id = users.id"},
	}
	for _, tt := range tests {
		t.Run(tt.table+": "+tt.filter, func(t *testing.T) {
			if _, err := testConn().Page(context.Background(),
				db.PageQuery{Table: tt.table, Limit: 10, Filter: tt.filter}); err != nil {
				t.Errorf("filter %q rejected: %v", tt.filter, err)
			}
		})
	}
}

func TestFakeCountAndClose(t *testing.T) {
	c := testConn()
	n, err := c.Count(context.Background(), "events")
	if err != nil || n != 120 {
		t.Fatalf("Count(events) = %d, %v; want 120, nil", n, err)
	}
	if _, err := c.Count(context.Background(), "ghost"); err == nil {
		t.Error("Count on unknown table: want error")
	}
	if err := c.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

// Compile-time interface check.
var _ db.Conn = (*FakeConn)(nil)

// The fake's write side exists so the editor and the confirm flow are testable
// without a database, which means the read side has to reflect the writes.

func TestFakeUpdateCellVisibleInPage(t *testing.T) {
	f := NewFakeConn(20)
	ctx := context.Background()
	pg, err := f.Page(ctx, db.PageQuery{Table: "users", Limit: 5, SortCol: "id", SortDir: db.SortAsc})
	if err != nil {
		t.Fatalf("page: %v", err)
	}
	before := string(pg.Rows[1][1]) // id=2, name
	if err := f.UpdateCell(ctx, "users", "id", []byte("2"), "name", []byte("edited")); err != nil {
		t.Fatalf("UpdateCell: %v", err)
	}
	pg, err = f.Page(ctx, db.PageQuery{Table: "users", Limit: 5, SortCol: "id", SortDir: db.SortAsc})
	if err != nil {
		t.Fatalf("re-page: %v", err)
	}
	if got := string(pg.Rows[1][1]); got != "edited" {
		t.Errorf("name = %q, want %q (was %q)", got, "edited", before)
	}
	// Neighbours must be untouched.
	if got := string(pg.Rows[2][1]); got == "edited" {
		t.Error("the write leaked into the next row")
	}
}

func TestFakeUpdateCellNullAndEmpty(t *testing.T) {
	f := NewFakeConn(10)
	ctx := context.Background()
	if err := f.UpdateCell(ctx, "users", "id", []byte("1"), "email", nil); err != nil {
		t.Fatalf("set NULL: %v", err)
	}
	if err := f.UpdateCell(ctx, "users", "id", []byte("2"), "email", []byte{}); err != nil {
		t.Fatalf("set empty: %v", err)
	}
	pg, err := f.Page(ctx, db.PageQuery{Table: "users", Limit: 5, SortCol: "id", SortDir: db.SortAsc})
	if err != nil {
		t.Fatalf("page: %v", err)
	}
	if pg.Rows[0][2] != nil {
		t.Errorf("the NULL cell came back as %q", pg.Rows[0][2])
	}
	if pg.Rows[1][2] == nil {
		t.Error("the empty-string cell came back as nil")
	}
}

// A delete must remove the row from the stream and shift later rows up, which is
// what makes the shell's afterShiftUp selection arithmetic correct.
func TestFakeDeleteRowShiftsStream(t *testing.T) {
	f := NewFakeConn(10)
	ctx := context.Background()
	q := db.PageQuery{Table: "users", Limit: 10, SortCol: "id", SortDir: db.SortAsc}
	pg, err := f.Page(ctx, q)
	if err != nil {
		t.Fatalf("page: %v", err)
	}
	if len(pg.Rows) != 10 {
		t.Fatalf("got %d rows, want 10", len(pg.Rows))
	}
	third := string(pg.Rows[2][0]) // the id of the row about to go
	fourth := string(pg.Rows[3][0])

	if err := f.DeleteRow(ctx, "users", "id", []byte(third)); err != nil {
		t.Fatalf("DeleteRow: %v", err)
	}
	pg, err = f.Page(ctx, q)
	if err != nil {
		t.Fatalf("re-page: %v", err)
	}
	if len(pg.Rows) != 9 {
		t.Errorf("got %d rows after the delete, want 9", len(pg.Rows))
	}
	if got := string(pg.Rows[2][0]); got != fourth {
		t.Errorf("row 2 is now %q, want the old row 3 (%q) — the stream did not shift up", got, fourth)
	}
	n, err := f.Count(ctx, "users")
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 9 {
		t.Errorf("Count = %d, want 9 — the count disagrees with the stream", n)
	}
}

func TestFakeInsertRowVisibleAtEnd(t *testing.T) {
	f := NewFakeConn(5)
	ctx := context.Background()
	cols := []string{"id", "name"}
	vals := [][]byte{[]byte("99"), []byte("new row")}
	if err := f.InsertRow(ctx, "users", cols, vals); err != nil {
		t.Fatalf("InsertRow: %v", err)
	}
	pg, err := f.Page(ctx, db.PageQuery{Table: "users", Limit: 10, SortCol: "id", SortDir: db.SortAsc})
	if err != nil {
		t.Fatalf("page: %v", err)
	}
	if len(pg.Rows) != 6 {
		t.Fatalf("got %d rows, want 6", len(pg.Rows))
	}
	last := pg.Rows[len(pg.Rows)-1]
	if string(last[0]) != "99" || string(last[1]) != "new row" {
		t.Errorf("last row = %q, %q; want 99, \"new row\"", last[0], last[1])
	}
}

// The guards the real adapter applies must apply here too, or UI code would
// pass its tests against a fake that permits what the database rejects.
func TestFakeWritesRefuseUneditableTables(t *testing.T) {
	f := NewFakeConn(5)
	ctx := context.Background()
	tests := []struct {
		name  string
		table string
	}{
		{"a view has no writable identity", "v_recent_orders"},
		{"an index has no columns at all", "idx_users_email"},
		{"an unknown table", "nope"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := f.UpdateCell(ctx, tt.table, "id", []byte("1"), "name", []byte("x")); err == nil {
				t.Error("UpdateCell succeeded")
			}
			if err := f.DeleteRow(ctx, tt.table, "id", []byte("1")); err == nil {
				t.Error("DeleteRow succeeded")
			}
			if err := f.InsertRow(ctx, tt.table, []string{"id"}, [][]byte{[]byte("1")}); err == nil {
				t.Error("InsertRow succeeded")
			}
		})
	}
}

func TestFakeWritesRejectUnknownColumns(t *testing.T) {
	f := NewFakeConn(5)
	ctx := context.Background()
	bad := `name; DROP TABLE users`
	if err := f.UpdateCell(ctx, "users", "id", []byte("1"), bad, []byte("x")); err == nil {
		t.Error("UpdateCell accepted an unknown column")
	}
	if err := f.UpdateCell(ctx, "users", bad, []byte("1"), "name", []byte("x")); err == nil {
		t.Error("UpdateCell accepted an unknown pk column")
	}
	if err := f.InsertRow(ctx, "users", []string{bad}, [][]byte{[]byte("x")}); err == nil {
		t.Error("InsertRow accepted an unknown column")
	}
}

func TestFakeWriteMissingRow(t *testing.T) {
	f := NewFakeConn(5)
	ctx := context.Background()
	if err := f.UpdateCell(ctx, "users", "id", []byte("9999"), "name", []byte("x")); err == nil {
		t.Error("updating a non-existent row succeeded")
	}
	if err := f.DeleteRow(ctx, "users", "id", []byte("9999")); err == nil {
		t.Error("deleting a non-existent row succeeded")
	}
}

// A NOT NULL column cannot take NULL, and the fake must say so rather than
// accepting what SQLite would reject.
func TestFakeInsertRejectsNullInNotNullColumn(t *testing.T) {
	f := NewFakeConn(5)
	err := f.InsertRow(context.Background(), "users",
		[]string{"id", "name"}, [][]byte{[]byte("99"), nil})
	if err == nil {
		t.Fatal("inserting NULL into the NOT NULL name column succeeded")
	}
}

func TestFakeWriteHonoursContext(t *testing.T) {
	f := NewFakeConn(5)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := f.UpdateCell(ctx, "users", "id", []byte("1"), "name", []byte("x")); err == nil {
		t.Error("UpdateCell ignored a cancelled context")
	}
	if err := f.DeleteRow(ctx, "users", "id", []byte("1")); err == nil {
		t.Error("DeleteRow ignored a cancelled context")
	}
	if err := f.InsertRow(ctx, "users", []string{"id"}, [][]byte{[]byte("1")}); err == nil {
		t.Error("InsertRow ignored a cancelled context")
	}
}

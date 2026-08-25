package theme

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"fastview/internal/db"
)

func testConn() *FakeConn { return NewFakeConn(120) }

// splitRow decodes a row from the interim '\t'-joined Page encoding.
func splitRow(row []byte) [][]byte {
	return bytes.Split(row, []byte{'\t'})
}

func TestFakeCatalogGrouping(t *testing.T) {
	nodes, err := testConn().Catalog(context.Background())
	if err != nil {
		t.Fatalf("Catalog: %v", err)
	}
	got := map[db.NodeKind]int{}
	for _, n := range nodes {
		got[n.Kind]++
	}
	want := map[db.NodeKind]int{db.KindTable: 3, db.KindView: 1, db.KindIndex: 2}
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
			if len(p.Rows) > 0 {
				if got := string(splitRow(p.Rows[0])[0]); got != tt.wantFirst {
					t.Errorf("first id = %s, want %s", got, tt.wantFirst)
				}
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
		if string(a.Rows[i]) != string(b.Rows[i]) {
			t.Fatalf("row %d differs across identical queries: %q vs %q",
				i, a.Rows[i], b.Rows[i])
		}
	}
}

func TestFakeSort(t *testing.T) {
	c := testConn()
	asc, _ := c.Page(context.Background(), db.PageQuery{Table: "users", Limit: 120, SortCol: "id", SortDir: db.SortAsc})
	desc, _ := c.Page(context.Background(), db.PageQuery{Table: "users", Limit: 120, SortCol: "id", SortDir: db.SortDesc})
	if len(asc.Rows) == 0 || len(asc.Rows) != len(desc.Rows) {
		t.Fatalf("row counts differ: %d vs %d", len(asc.Rows), len(desc.Rows))
	}
	firstID := string(splitRow(asc.Rows[0])[0])
	lastID := string(splitRow(desc.Rows[0])[0])
	if firstID != "1" {
		t.Errorf("asc by id starts at %s, want 1", firstID)
	}
	if lastID != "120" {
		t.Errorf("desc by id starts at %s, want 120", lastID)
	}
	n := len(asc.Rows)
	for i := range asc.Rows {
		a := splitRow(asc.Rows[i])[0]
		d := splitRow(desc.Rows[n-1-i])[0]
		if string(a) != string(d) {
			t.Fatalf("desc is not reversed asc at row %d: %q vs %q", i, a, d)
		}
	}
}

func TestFakeNullAndBlobCells(t *testing.T) {
	p, err := testConn().Page(context.Background(), db.PageQuery{Table: "users", Limit: 120})
	if err != nil {
		t.Fatalf("Page: %v", err)
	}
	var sawNull, sawBlob bool
	for _, raw := range p.Rows {
		row := splitRow(raw)
		if len(row) != 6 {
			t.Fatalf("row has %d cells, want 6: %q", len(row), raw)
		}
		if len(row[2]) == 0 || len(row[3]) == 0 || len(row[5]) == 0 {
			sawNull = true // interim encoding: NULL cell = empty field
		}
		if len(row[5]) > 8 {
			sawBlob = true
		}
	}
	if !sawNull {
		t.Error("no NULL cells generated for nullable columns")
	}
	if !sawBlob {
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

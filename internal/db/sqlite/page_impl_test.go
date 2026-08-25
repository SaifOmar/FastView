package sqlite

import (
	"context"
	"database/sql"
	"testing"

	"fastview/internal/db"
)

// seedPageDB creates a small table with NULLs and varied affinities.
func seedPageDB(t *testing.T) string {
	t.Helper()
	path := t.TempDir() + "/page.db"
	s, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("seed open: %v", err)
	}
	defer s.Close()
	if _, err := s.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT, price REAL)`); err != nil {
		t.Fatalf("seed create: %v", err)
	}
	for i := 1; i <= 12; i++ {
		name := "n"
		var price any = float64(i) * 1.5
		if i%3 == 0 {
			price = nil // every third row: NULL price
		}
		if _, err := s.Exec(`INSERT INTO items VALUES (?, ?, ?)`, i, name+string(rune('a'+i)), price); err != nil {
			t.Fatalf("seed insert: %v", err)
		}
	}
	return path
}

func TestCount(t *testing.T) {
	c, err := Open(context.Background(), seedPageDB(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer c.Close()
	n, err := c.Count(context.Background(), "items")
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 12 {
		t.Fatalf("count = %d, want 12", n)
	}
}

func TestPageBasicPaging(t *testing.T) {
	c, err := Open(context.Background(), seedPageDB(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer c.Close()

	pg, err := c.Page(context.Background(), db.PageQuery{
		Table: "items", Offset: 0, Limit: 5, SortCol: "id", SortDir: db.SortAsc,
	})
	if err != nil {
		t.Fatalf("page: %v", err)
	}
	if len(pg.Rows) != 5 {
		t.Fatalf("rows = %d, want 5", len(pg.Rows))
	}
	// First cell of first row is id=1.
	if got := string(pg.Rows[0][0]); got != "1" {
		t.Fatalf("first id = %q, want 1", got)
	}

	pg2, err := c.Page(context.Background(), db.PageQuery{
		Table: "items", Offset: 5, Limit: 5, SortCol: "id", SortDir: db.SortAsc,
	})
	if err != nil {
		t.Fatalf("page2: %v", err)
	}
	if len(pg2.Rows) != 5 || string(pg2.Rows[0][0]) != "6" {
		t.Fatalf("second page start = %v", pg2.Rows[0])
	}

	pg3, err := c.Page(context.Background(), db.PageQuery{
		Table: "items", Offset: 10, Limit: 5, SortCol: "id", SortDir: db.SortAsc,
	})
	if err != nil {
		t.Fatalf("page3: %v", err)
	}
	if len(pg3.Rows) != 2 { // short tail page
		t.Fatalf("tail rows = %d, want 2", len(pg3.Rows))
	}
}

func TestPageNullCellsAndSortDesc(t *testing.T) {
	c, err := Open(context.Background(), seedPageDB(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer c.Close()

	pg, err := c.Page(context.Background(), db.PageQuery{
		Table: "items", Limit: 3, SortCol: "id", SortDir: db.SortDesc,
	})
	if err != nil {
		t.Fatalf("page: %v", err)
	}
	if string(pg.Rows[0][0]) != "12" {
		t.Fatalf("desc first id = %q, want 12", pg.Rows[0][0])
	}
	// Row id=12 is divisible by 3 => price NULL => nil cell.
	if pg.Rows[0][2] != nil {
		t.Fatalf("NULL price rendered as %q, want nil", pg.Rows[0][2])
	}
}

func TestPageFilterValidationEndToEnd(t *testing.T) {
	c, err := Open(context.Background(), seedPageDB(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer c.Close()

	pg, err := c.Page(context.Background(), db.PageQuery{
		Table: "items", Limit: 100, SortCol: "id",
		Filter: `price > 10`,
	})
	if err != nil {
		t.Fatalf("filtered page: %v", err)
	}
	// prices are 1.5*i; >10 means i >= 7; NULLs (i=9,12) excluded by comparison.
	if len(pg.Rows) != 4 {
		t.Fatalf("filtered rows = %d, want 4", len(pg.Rows))
	}

	if _, err := c.Page(context.Background(), db.PageQuery{
		Table: "items", Limit: 10, SortCol: "id", Filter: `1=1; DROP TABLE items`,
	}); err == nil {
		t.Fatal("injection filter must be rejected")
	}
	if _, err := c.Page(context.Background(), db.PageQuery{
		Table: "items", Limit: 10, SortCol: `id; DROP TABLE items`,
	}); err == nil {
		t.Fatal("injection sort column must be rejected")
	}
}

func TestConnSatisfiesContract(t *testing.T) {
	var _ db.Conn = (*Conn)(nil)
}

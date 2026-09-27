package sqlite

import (
	"context"
	"database/sql"
	"testing"

	"fastview/internal/db"
)

// seedNullVsEmptyDB creates a table whose second column holds a NULL in one
// row and the empty string in the next. The two must stay distinguishable all
// the way to the editor, since a write of "" is different from a write of NULL.
func seedNullVsEmptyDB(t *testing.T) string {
	t.Helper()
	path := t.TempDir() + "/nulls.db"
	s, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("seed open: %v", err)
	}
	defer s.Close()
	if _, err := s.Exec(`CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)`); err != nil {
		t.Fatalf("seed create: %v", err)
	}
	// id 1: NULL, id 2: empty string, id 3: a real value.
	if _, err := s.Exec(`INSERT INTO t VALUES (1, NULL), (2, ''), (3, 'x')`); err != nil {
		t.Fatalf("seed insert: %v", err)
	}
	return path
}

// TestPageDistinguishesNullFromEmptyString is the contract the inline editor
// depends on: db.go says "nil cell = SQL NULL", and P5-C1's FormatCell fix
// switches from len(raw)==0 to raw==nil. If the adapter ever handed back a
// non-nil empty slice for NULL, that fix would render NULL as "".
func TestPageDistinguishesNullFromEmptyString(t *testing.T) {
	c, err := Open(context.Background(), seedNullVsEmptyDB(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer c.Close()

	pg, err := c.Page(context.Background(), db.PageQuery{
		Table: "t", Offset: 0, Limit: 10, SortCol: "id", SortDir: db.SortAsc,
	})
	if err != nil {
		t.Fatalf("page: %v", err)
	}
	if len(pg.Rows) != 3 {
		t.Fatalf("got %d rows, want 3", len(pg.Rows))
	}

	nullRow, emptyRow, valueRow := pg.Rows[0][1], pg.Rows[1][1], pg.Rows[2][1]
	if nullRow != nil {
		t.Errorf("a NULL cell came back as %q, want a nil slice", nullRow)
	}
	if emptyRow == nil {
		t.Error("an empty-string cell came back as nil, which the editor cannot tell from NULL")
	}
	if len(emptyRow) != 0 {
		t.Errorf("the empty-string cell came back as %q, want a zero-length slice", emptyRow)
	}
	if string(valueRow) != "x" {
		t.Errorf("value cell = %q, want \"x\"", valueRow)
	}
}

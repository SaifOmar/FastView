package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"fastview/internal/db"
)

// seedWriteDB creates a table with a single-column PK, a NOT NULL column, a
// nullable column, and a column whose name needs quoting.
func seedWriteDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "write.db")
	s, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("seed open: %v", err)
	}
	defer s.Close()
	if _, err := s.Exec(`CREATE TABLE items (
		id       INTEGER PRIMARY KEY,
		name     TEXT NOT NULL,
		note     TEXT,
		"odd""col" INTEGER
	)`); err != nil {
		t.Fatalf("seed create: %v", err)
	}
	for i := 1; i <= 3; i++ {
		if _, err := s.Exec(`INSERT INTO items (id, name) VALUES (?, ?)`, i, "row"+string(rune('0'+i))); err != nil {
			t.Fatalf("seed insert: %v", err)
		}
	}
	return path
}

func openWriteDB(t *testing.T) *Conn {
	t.Helper()
	c, err := Open(context.Background(), seedWriteDB(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestUpdateCellRoundTrip(t *testing.T) {
	c := openWriteDB(t)
	ctx := context.Background()

	if err := c.UpdateCell(ctx, "items", "id", []byte("2"), "name", []byte("edited")); err != nil {
		t.Fatalf("UpdateCell: %v", err)
	}
	var got string
	if err := c.sq.QueryRow(`SELECT name FROM items WHERE id = 2`).Scan(&got); err != nil {
		t.Fatalf("read back: %v", err)
	}
	if got != "edited" {
		t.Errorf("name = %q, want %q", got, "edited")
	}
	// Neighbours must be untouched: a write that matched the wrong row would
	// still "succeed" above.
	var count int
	if err := c.sq.QueryRow(`SELECT COUNT(*) FROM items WHERE name = 'edited'`).Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Errorf("%d rows named 'edited', want 1", count)
	}
}

// nil writes SQL NULL; a non-nil zero-length slice writes the empty string.
// These are the two cases the read path must keep telling apart.
func TestUpdateCellNullVersusEmptyString(t *testing.T) {
	c := openWriteDB(t)
	ctx := context.Background()

	if err := c.UpdateCell(ctx, "items", "id", []byte("1"), "note", nil); err != nil {
		t.Fatalf("set NULL: %v", err)
	}
	if err := c.UpdateCell(ctx, "items", "id", []byte("2"), "note", []byte{}); err != nil {
		t.Fatalf("set empty: %v", err)
	}

	pg, err := c.Page(ctx, db.PageQuery{Table: "items", Offset: 0, Limit: 10, SortCol: "id", SortDir: db.SortAsc})
	if err != nil {
		t.Fatalf("page: %v", err)
	}
	byID := map[string][]byte{}
	for _, r := range pg.Rows {
		byID[string(r[0])] = r[2] // id → note
	}
	if got := byID["1"]; got != nil {
		t.Errorf("the NULL cell came back as %q, want nil", got)
	}
	got, ok := byID["2"]
	if !ok {
		t.Fatal("row 2 missing")
	}
	if got == nil {
		t.Error("the empty-string cell came back as nil, indistinguishable from NULL")
	}
	if len(got) != 0 {
		t.Errorf("the empty-string cell came back as %q", got)
	}
}

// A PK value that no longer matches must be an error, not a silent success —
// otherwise a stale view would show an edit that never landed.
func TestUpdateCellMissingRowIsAnError(t *testing.T) {
	c := openWriteDB(t)
	err := c.UpdateCell(context.Background(), "items", "id", []byte("999"), "name", []byte("ghost"))
	if err == nil {
		t.Fatal("updating a non-existent row must fail")
	}
	if !strings.Contains(err.Error(), "matched 0 rows") {
		t.Errorf("error = %v, want it to mention the zero row count", err)
	}
}

func TestDeleteRow(t *testing.T) {
	c := openWriteDB(t)
	ctx := context.Background()
	before := countRows(t, c, "items")
	if err := c.DeleteRow(ctx, "items", "id", []byte("2")); err != nil {
		t.Fatalf("DeleteRow: %v", err)
	}
	if after := countRows(t, c, "items"); after != before-1 {
		t.Errorf("row count %d, want %d", after, before-1)
	}
	var n int
	if err := c.sq.QueryRow(`SELECT COUNT(*) FROM items WHERE id = 2`).Scan(&n); err != nil {
		t.Fatalf("count id=2: %v", err)
	}
	if n != 0 {
		t.Errorf("the deleted row is still present")
	}
}

func TestDeleteRowMissingIsAnError(t *testing.T) {
	c := openWriteDB(t)
	if err := c.DeleteRow(context.Background(), "items", "id", []byte("999")); err == nil {
		t.Fatal("deleting a non-existent row must fail")
	}
}

func TestInsertRow(t *testing.T) {
	c := openWriteDB(t)
	ctx := context.Background()
	cols := []string{"id", "name", "note"}
	vals := [][]byte{[]byte("10"), []byte("fresh"), nil}
	if err := c.InsertRow(ctx, "items", cols, vals); err != nil {
		t.Fatalf("InsertRow: %v", err)
	}
	var name string
	var note sql.NullString
	if err := c.sq.QueryRow(`SELECT name, note FROM items WHERE id = 10`).Scan(&name, &note); err != nil {
		t.Fatalf("read back: %v", err)
	}
	if name != "fresh" {
		t.Errorf("name = %q, want %q", name, "fresh")
	}
	if note.Valid {
		t.Errorf("note = %q, want NULL", note.String)
	}
}

// A column the catalog does not know must be refused before any SQL is built.
// Identifiers are the only place a value could become syntax, so this is the
// injection barrier; values themselves are always bound.
func TestWritesRejectUnknownColumns(t *testing.T) {
	c := openWriteDB(t)
	ctx := context.Background()
	injections := []string{
		`id; DROP TABLE items`,
		`id" ; DROP TABLE items; --`,
		`1=1`,
		``,
	}
	for _, bad := range injections {
		t.Run(bad, func(t *testing.T) {
			if err := c.UpdateCell(ctx, "items", "id", []byte("1"), bad, []byte("x")); err == nil {
				t.Errorf("UpdateCell accepted column %q", bad)
			}
			if err := c.UpdateCell(ctx, "items", bad, []byte("1"), "name", []byte("x")); err == nil {
				t.Errorf("UpdateCell accepted pk column %q", bad)
			}
			if err := c.DeleteRow(ctx, "items", bad, []byte("1")); err == nil {
				t.Errorf("DeleteRow accepted pk column %q", bad)
			}
			if err := c.InsertRow(ctx, "items", []string{bad}, [][]byte{[]byte("x")}); err == nil {
				t.Errorf("InsertRow accepted column %q", bad)
			}
		})
	}
	// The table must still be there after every rejection.
	if got := countRows(t, c, "items"); got != 3 {
		t.Errorf("row count = %d, want the original 3", got)
	}
}

// A value containing SQL is data, not syntax: it must round-trip untouched.
func TestUpdateCellValueIsNotInterpreted(t *testing.T) {
	c := openWriteDB(t)
	ctx := context.Background()
	nasty := []byte(`'; DROP TABLE items; --`)
	if err := c.UpdateCell(ctx, "items", "id", []byte("1"), "name", nasty); err != nil {
		t.Fatalf("UpdateCell: %v", err)
	}
	var got string
	if err := c.sq.QueryRow(`SELECT name FROM items WHERE id = 1`).Scan(&got); err != nil {
		t.Fatalf("read back: %v", err)
	}
	if got != string(nasty) {
		t.Errorf("value = %q, want it stored verbatim", got)
	}
	if countRows(t, c, "items") != 3 {
		t.Error("the table did not survive a value that looks like SQL")
	}
}

// A catalog column whose name needs quoting must still be writable.
func TestUpdateCellQuotesAwkwardColumnName(t *testing.T) {
	c := openWriteDB(t)
	ctx := context.Background()
	if err := c.UpdateCell(ctx, "items", "id", []byte("1"), "odd\"col", []byte("7")); err != nil {
		t.Fatalf("UpdateCell on a quoted-name column: %v", err)
	}
	var n int
	if err := c.sq.QueryRow(`SELECT "odd""col" FROM items WHERE id = 1`).Scan(&n); err != nil {
		t.Fatalf("read back: %v", err)
	}
	if n != 7 {
		t.Errorf("value = %d, want 7", n)
	}
}

func TestInsertRowArgumentChecks(t *testing.T) {
	c := openWriteDB(t)
	ctx := context.Background()
	tests := []struct {
		name string
		cols []string
		vals [][]byte
	}{
		{"no columns", nil, nil},
		{"empty columns", []string{}, [][]byte{}},
		{"length mismatch", []string{"id", "name"}, [][]byte{[]byte("1")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := c.InsertRow(ctx, "items", tt.cols, tt.vals); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

// Tables that cannot be addressed by a single-column PK are refused by the
// adapter too, not just by the app, so a caller that skips db.Editable fails
// loudly rather than corrupting something.
func TestWritesRefuseNonEditableTables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "noPK.db")
	s, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("seed open: %v", err)
	}
	if _, err := s.Exec(`CREATE TABLE nokey (a TEXT, b TEXT)`); err != nil {
		t.Fatalf("seed create: %v", err)
	}
	if _, err := s.Exec(`CREATE TABLE composite (a TEXT, b TEXT, PRIMARY KEY (a, b))`); err != nil {
		t.Fatalf("seed create composite: %v", err)
	}
	s.Close()

	c, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer c.Close()
	ctx := context.Background()

	if err := c.UpdateCell(ctx, "nokey", "a", []byte("x"), "b", []byte("y")); !errors.Is(err, ErrNotEditable) {
		t.Errorf("UpdateCell on a PK-less table = %v, want ErrNotEditable", err)
	}
	if err := c.DeleteRow(ctx, "nokey", "a", []byte("x")); !errors.Is(err, ErrNotEditable) {
		t.Errorf("DeleteRow on a PK-less table = %v, want ErrNotEditable", err)
	}
	// A composite PK is refused: sqlite's PRAGMA cannot tell key order, so
	// addressing by one column could hit the wrong row.
	if err := c.UpdateCell(ctx, "composite", "a", []byte("x"), "b", []byte("y")); !errors.Is(err, ErrNotEditable) {
		t.Errorf("UpdateCell on a composite-PK table = %v, want ErrNotEditable", err)
	}
}

// A server-side constraint failure must surface verbatim; the editor shows the
// message so the user can fix the value.
func TestWriteConstraintErrorIsReturned(t *testing.T) {
	c := openWriteDB(t)
	err := c.UpdateCell(context.Background(), "items", "id", []byte("1"), "name", nil)
	if err == nil {
		t.Fatal("writing NULL into a NOT NULL column must fail")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "not null") {
		t.Errorf("error = %v, want it to mention the NOT NULL constraint", err)
	}
}

func TestWritesOnClosedConn(t *testing.T) {
	c := openWriteDB(t)
	c.Close()
	ctx := context.Background()
	if err := c.UpdateCell(ctx, "items", "id", []byte("1"), "name", []byte("x")); !errors.Is(err, ErrNoConn) {
		t.Errorf("UpdateCell on a closed conn = %v, want ErrNoConn", err)
	}
	if err := c.InsertRow(ctx, "items", []string{"id"}, [][]byte{[]byte("1")}); !errors.Is(err, ErrNoConn) {
		t.Errorf("InsertRow on a closed conn = %v, want ErrNoConn", err)
	}
	if err := c.DeleteRow(ctx, "items", "id", []byte("1")); !errors.Is(err, ErrNoConn) {
		t.Errorf("DeleteRow on a closed conn = %v, want ErrNoConn", err)
	}
}

func countRows(t *testing.T, c *Conn, table string) int {
	t.Helper()
	var n int
	if err := c.sq.QueryRow("SELECT COUNT(*) FROM " + QuoteIdent(table)).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

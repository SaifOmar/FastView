package app

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	gioapp "gioui.org/app"

	"fastview/internal/db"
	"fastview/internal/db/sqlite"
	"fastview/internal/ui"
)

// writeScopeIsLiveDuringTheWrite is the regression test for the bug that made
// every write in the app a silent no-op: runWrite did `defer done()`, and done()
// cancels the write scope, so by the time the goroutine called do(ctx) the
// context was already dead. The statement never ran and the failure was
// swallowed by `if ctx.Err() != nil { return }`.
//
// The test asserts the context is live at the moment the work runs, which is the
// property that was violated.
func TestWriteScopeIsLiveDuringTheWrite(t *testing.T) {
	a := newBareApp()

	// The write function runs on runWrite's goroutine, so its observations are
	// handed back over a channel: a plain flag read from the test goroutine is a
	// data race, not a synchronisation.
	type outcome struct{ ctxErr error }
	done := make(chan outcome, 1)
	a.runWrite("update", func(ctx context.Context) error {
		done <- outcome{ctxErr: ctx.Err()}
		return nil
	}, "conn-1", afterKeep, 0)

	select {
	case got := <-done:
		if got.ctxErr != nil {
			t.Errorf("the write ran with a cancelled context (%v) — its statement would have been discarded", got.ctxErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the write function never ran")
	}
}

// The same property, against a real database: a write that claims success must
// have actually changed the row.
func TestRunWriteAppliesToRealSQLite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "w.db")
	seedWriteTable(t, path)

	ctx := context.Background()
	conn, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer conn.Close()
	// Assert through the interface, the way the app does.
	var asConn db.Conn = conn
	w, ok := asConn.(db.Writer)
	if !ok {
		t.Fatal("the sqlite connection does not implement db.Writer")
	}

	nodes, err := conn.Catalog(ctx)
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	node := nodes[0]
	pk, editable := db.Editable(node)
	if !editable {
		t.Fatalf("%s has no single-column PK", node.Name)
	}

	a := newBareApp()
	a.state.OpenConn(conn, "c1", "w.db", nodes)
	a.cache = newTestCache()

	a.runWrite("update", func(c context.Context) error {
		return w.UpdateCell(c, "items", pk.Name, []byte("1"), "name", []byte("written"))
	}, "c1", afterKeep, 0)

	// Read back through an independent handle so the assertion does not go
	// through the adapter that performed the write.
	probe, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("probe open: %v", err)
	}
	defer probe.Close()

	// Pump until the row changes, or give up.
	var got string
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := probe.QueryRow(`SELECT name FROM items WHERE id = 1`).Scan(&got); err == nil && got == "written" {
			return // the write landed
		}
		time.Sleep(2 * time.Millisecond)
	}
	if err := probe.QueryRow(`SELECT name FROM items WHERE id = 1`).Scan(&got); err != nil {
		t.Fatalf("read back: %v", err)
	}
	t.Errorf("the row was not written: name = %q, want %q", got, "written")
}

func seedWriteTable(t *testing.T, path string) {
	t.Helper()
	s, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("seed open: %v", err)
	}
	defer s.Close()
	if _, err := s.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatalf("seed create: %v", err)
	}
	if _, err := s.Exec(`INSERT INTO items VALUES (1, 'original'), (2, 'second')`); err != nil {
		t.Fatalf("seed insert: %v", err)
	}
}

// newBareApp is the minimum App the write path needs: the state, a statusbar for
// the busy message, and a zero Window (Invalidate is a no-op on one). It exists
// so these tests do not go through New, which reads the real HOME for recents.
func newBareApp() *App {
	return &App{
		win:       new(gioapp.Window),
		th:        newTheme(),
		actions:   make(chan func(), 32),
		recents:   &Recents{},
		editorBar: ui.NewEditorBar(),
		statusbar: ui.NewStatusbar(),
		confirm:   ui.NewConfirmPanel(),
		menu:      ui.NewContextMenu(),
		grid:      ui.NewGrid(),
	}
}

// newTestCache builds a RowCache over the connection already in State. The App
// normally does this in New; the test constructs App by hand, so it supplies
// one. A nil fetch is never called: these tests write through the adapter
// directly rather than paging.
func newTestCache() *db.RowCache {
	return db.NewRowCache(func(context.Context, db.PageQuery) (*db.Page, error) {
		return nil, errors.New("test cache: paging is not exercised by this test")
	}, 8)
}

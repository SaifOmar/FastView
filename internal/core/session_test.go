package core

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"fastview/internal/db"
)

// recorder collects the events a session emits, so a test can wait for the one
// it cares about instead of sleeping and hoping.
type recorder struct {
	mu     sync.Mutex
	events []recordedEvent
}

type recordedEvent struct {
	name string
	data any
}

func (r *recorder) emit(name string, data any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, recordedEvent{name, data})
}

func (r *recorder) snapshot() []recordedEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]recordedEvent(nil), r.events...)
}

// waitFor polls until an event of that name matching match arrives, or the test
// gives up. Events cross a goroutine boundary by design, so this is the honest
// way to synchronise; the alternative is a sleep, which is a race with extra
// steps.
func (r *recorder) waitFor(t *testing.T, name string, match func(any) bool) any {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, e := range r.snapshot() {
			if e.name == name && (match == nil || match(e.data)) {
				return e.data
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("no %q event matching within the deadline; saw %v", name, names(r.snapshot()))
	return nil
}

func (r *recorder) count(name string) int {
	n := 0
	for _, e := range r.snapshot() {
		if e.name == name {
			n++
		}
	}
	return n
}

func names(events []recordedEvent) []string {
	out := make([]string, 0, len(events))
	for _, e := range events {
		out = append(out, e.name)
	}
	return out
}

// fakeConn is a db.Conn over a fixed table, plus the optional Writer and
// Queryer interfaces. A page fetch at or past holdFrom parks until hold is
// closed, which is how the generation and pending-row tests get a
// deterministic race instead of a sleep.
type fakeConn struct {
	mu       sync.Mutex
	rows     [][][]byte
	cols     []db.Column
	writes   []string
	queries  []string
	failOn   string
	hold     chan struct{}
	holdFrom int
	writesN  int
}

func newFakeConn(rowCount int) *fakeConn {
	cols := []db.Column{{Name: "id", DBType: "INTEGER", IsPK: true}, {Name: "name", DBType: "TEXT"}}
	rows := make([][][]byte, rowCount)
	for i := range rows {
		rows[i] = [][]byte{[]byte(fmt.Sprint(i + 1)), []byte(fmt.Sprintf("row %d", i+1))}
	}
	return &fakeConn{rows: rows, cols: cols}
}

func (c *fakeConn) Catalog(context.Context) ([]db.Node, error) {
	return []db.Node{{Kind: db.KindTable, Name: "things", Columns: c.cols, EstRows: int64(len(c.rows))}}, nil
}

func (c *fakeConn) Count(context.Context, string) (int64, error) { return int64(len(c.rows)), nil }

func (c *fakeConn) Page(ctx context.Context, q db.PageQuery) (*db.Page, error) {
	c.mu.Lock()
	hold, holdFrom := c.hold, c.holdFrom
	c.mu.Unlock()
	if hold != nil && q.Offset >= holdFrom {
		select {
		case <-hold:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	c.mu.Lock()
	failOn := c.failOn
	c.mu.Unlock()
	if failOn != "" && q.Offset == 0 {
		return nil, errors.New(failOn)
	}
	page := &db.Page{Offset: q.Offset}
	for i := q.Offset; i < len(c.rows) && len(page.Rows) < q.Limit; i++ {
		page.Rows = append(page.Rows, c.rows[i])
	}
	return page, nil
}

func (c *fakeConn) Close() error { return nil }

func (c *fakeConn) UpdateCell(_ context.Context, table, pkCol string, pkVal []byte, col string, val []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.writes = append(c.writes, fmt.Sprintf("update %s set %s=%s where %s=%s", table, col, val, pkCol, pkVal))
	pkIdx, colIdx := c.colIndex(pkCol), c.colIndex(col)
	for _, row := range c.rows {
		if pkIdx >= 0 && colIdx >= 0 && pkIdx < len(row) && colIdx < len(row) && string(row[pkIdx]) == string(pkVal) {
			row[colIdx] = append([]byte(nil), val...)
		}
	}
	return nil
}

func (c *fakeConn) InsertRow(_ context.Context, table string, cols []string, vals [][]byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.writes = append(c.writes, fmt.Sprintf("insert into %s (%v) values (%v)", table, cols, vals))
	row := make([][]byte, len(c.cols))
	for i, name := range cols {
		if idx := c.colIndex(name); idx >= 0 && idx < len(row) && i < len(vals) {
			row[idx] = append([]byte(nil), vals[i]...)
		}
	}
	c.rows = append(c.rows, row)
	return nil
}

func (c *fakeConn) FetchRow(_ context.Context, table, pkCol string, pkVal []byte) ([]db.Column, [][]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	pkIdx := c.colIndex(pkCol)
	for _, row := range c.rows {
		if pkIdx >= 0 && pkIdx < len(row) && string(row[pkIdx]) == string(pkVal) {
			out := make([][]byte, len(row))
			copy(out, row)
			return c.cols, out, nil
		}
	}
	return nil, nil, errors.New("no row matches the primary key")
}

func (c *fakeConn) colIndex(name string) int {
	for i, col := range c.cols {
		if col.Name == name {
			return i
		}
	}
	return -1
}

func (c *fakeConn) DeleteRow(_ context.Context, table, pkCol string, pkVal []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.writes = append(c.writes, fmt.Sprintf("delete from %s where %s=%s", table, pkCol, pkVal))
	c.writesN++
	return nil
}

func (c *fakeConn) Query(_ context.Context, stmt string, rowCap int) ([]db.Column, [][][]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.queries = append(c.queries, stmt)
	rows := c.rows
	if rowCap < len(rows) {
		rows = rows[:rowCap]
	}
	return c.cols, rows, nil
}

// newSession wires a session to a recorder, with one table of rowCount rows.
func newSession(t *testing.T, conn *fakeConn) (*Session, *recorder) {
	t.Helper()
	rec := &recorder{}
	nodes, err := conn.Catalog(context.Background())
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	return New("s1", conn, conn, "sqlite", "fake.db", nodes, rec.emit), rec
}

func TestOpenEmitsCatalogThenStreamAndPages(t *testing.T) {
	conn := newFakeConn(10)
	s, rec := newSession(t, conn)

	cat := rec.waitFor(t, EventCatalog, nil).(WireCatalog)
	if len(cat.Nodes) != 1 || cat.Nodes[0].Name != "things" {
		t.Fatalf("catalog = %+v", cat)
	}

	if err := s.SelectNode("things"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	stream := rec.waitFor(t, EventStream, nil).(WireStream)
	if stream.Reason != ReasonSelect || stream.Gen == 0 || stream.NodeKey != "things" {
		t.Errorf("stream = %+v, want a select on a fresh generation", stream)
	}

	page := rec.waitFor(t, EventPage, func(d any) bool { return d.(WirePage).Final }).(WirePage)
	if len(page.Rows) != 10 {
		t.Errorf("a 10-row table should arrive in one page, got %d rows", len(page.Rows))
	}
	if page.Rows[0][0] == nil || *page.Rows[0][0] != "1" {
		t.Errorf("first cell = %v, want the string \"1\"", page.Rows[0][0])
	}
	if page.Loaded != 10 {
		t.Errorf("loaded = %d, want 10", page.Loaded)
	}
}

func TestSelectUnknownNode(t *testing.T) {
	s, _ := newSession(t, newFakeConn(1))
	if err := s.SelectNode("nope"); err == nil {
		t.Error("selecting a table that is not in the catalog should fail")
	}
}

// A superseded loader must not emit: the frontend has already thrown its rows
// away for the newer generation, so a late page would repopulate a view the
// user has moved on from.
func TestSupersededStreamIsDropped(t *testing.T) {
	conn := newFakeConn(10)
	conn.hold, conn.holdFrom = make(chan struct{}), 0
	s, rec := newSession(t, conn)

	if err := s.SelectNode("things"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	// The first loader is parked inside Page; switching tables cancels it.
	if err := s.SelectNode("things"); err != nil {
		t.Fatalf("second SelectNode: %v", err)
	}
	close(conn.hold)

	// Wait for the newer generation to finish loading, then check that no page
	// from the older one arrived.
	rec.waitFor(t, EventPage, func(d any) bool {
		p := d.(WirePage)
		return p.Final && p.Gen == s.Gen()
	})
	for _, e := range rec.snapshot() {
		if e.name == EventPage {
			if p := e.data.(WirePage); p.Gen != s.Gen() {
				t.Errorf("a page from generation %d arrived after the switch to %d", p.Gen, s.Gen())
			}
		}
	}
}

func TestSetFilterRejectsAndKeepsTheStream(t *testing.T) {
	conn := newFakeConn(10)
	s, rec := newSession(t, conn)
	if err := s.SelectNode("things"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	rec.waitFor(t, EventPage, func(d any) bool { return d.(WirePage).Final })

	before := rec.count(EventStream)
	if err := s.SetFilter("name > 'x'; DROP TABLE things"); err == nil {
		t.Error("a statement separator should not survive filter validation")
	}
	if err := s.SetFilter("nosuchcolumn > 1"); err == nil {
		t.Error("an unknown column should not survive filter validation")
	}
	if got := rec.count(EventStream); got != before {
		t.Errorf("a rejected filter restarted the stream (%d events, want %d)", got, before)
	}
	if err := s.SetFilter("name LIKE 'row%'"); err != nil {
		t.Errorf("a valid fragment was refused: %v", err)
	}
	if rec.count(EventStream) != before+1 {
		t.Error("a valid filter should restart the stream")
	}
}

func TestSetSortChecksTheColumn(t *testing.T) {
	conn := newFakeConn(10)
	s, _ := newSession(t, conn)
	if err := s.SelectNode("things"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	if err := s.SetSort("nosuchcolumn", db.SortAsc); err == nil {
		t.Error("sorting by a column the catalog does not know should fail")
	}
	if err := s.SetSort("name", db.SortDesc); err != nil {
		t.Errorf("sorting by a real column was refused: %v", err)
	}
}

func TestPendingInsertStopsPaging(t *testing.T) {
	conn := newFakeConn(2000)
	conn.hold, conn.holdFrom = make(chan struct{}), db.PageSize
	s, rec := newSession(t, conn)
	if err := s.SelectNode("things"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}

	rec.waitFor(t, EventPage, nil)

	row, ok := s.BeginInsert()
	if !ok {
		t.Fatal("BeginInsert refused a session with no insert in flight")
	}
	if row != db.PageSize {
		t.Errorf("the pending row should land at the end of what is loaded, got %d", row)
	}
	if _, ok := s.BeginInsert(); ok {
		t.Error("a second insert must be refused while one is unfinished")
	}

	s.EnsurePages(s.Gen(), []int{1, 2})
	time.Sleep(50 * time.Millisecond)
	for _, e := range rec.snapshot() {
		if e.name == EventPage {
			if off := e.data.(WirePage).Offset; off >= db.PageSize {
				t.Errorf("a page at offset %d landed under a row being filled in", off)
			}
		}
	}
}

func TestUpdatePatchesWithoutReload(t *testing.T) {
	conn := newFakeConn(10)
	s, rec := newSession(t, conn)
	if err := s.SelectNode("things"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	rec.waitFor(t, EventPage, func(d any) bool { return d.(WirePage).Final })
	streams := rec.count(EventStream)

	result, err := s.UpdateCell("id", []byte("3"), []byte("edited"), "name")
	if err != nil {
		t.Fatalf("UpdateCell: %v", err)
	}
	if result == nil || !result.Verified {
		t.Fatalf("UpdateCell result = %+v, want a verified canonical row", result)
	}
	if len(result.Row) != 2 || result.Row[1] == nil || *result.Row[1] != "edited" {
		t.Errorf("canonical row = %v, want the edited name", result.Row)
	}
	if got := rec.count(EventStream); got != streams {
		t.Errorf("an update restarted the stream (%d events, want %d)", got, streams)
	}

	conn.mu.Lock()
	writes := append([]string(nil), conn.writes...)
	conn.mu.Unlock()
	if len(writes) != 1 {
		t.Fatalf("the connection saw %d writes, want 1", len(writes))
	}
	if want := "update things set name=edited where id=3"; writes[0] != want {
		t.Errorf("write = %q, want %q", writes[0], want)
	}
}

func TestDeleteRowsAddressesByPrimaryKey(t *testing.T) {
	conn := newFakeConn(10)
	s, rec := newSession(t, conn)
	if err := s.SelectNode("things"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	rec.waitFor(t, EventPage, func(d any) bool { return d.(WirePage).Final })

	n, err := s.DeleteRows([]db.RowIdentity{{Col: "name", Val: []byte("row 3")}})
	if err == nil {
		t.Error("deleting by a non-key column should be refused")
	}
	n, err = s.DeleteRows([]db.RowIdentity{
		{Col: "id", Val: []byte("3")},
		{Col: "id", Val: []byte("4")},
	})
	if err != nil {
		t.Fatalf("DeleteRows: %v", err)
	}
	if n != 2 {
		t.Errorf("addressed %d rows, want 2", n)
	}
	if got := rec.count(EventStream); got != 1 {
		t.Errorf("a delete restarted the stream (%d events, want 1)", got)
	}
	s.mu.Lock()
	loaded := s.loaded
	s.mu.Unlock()
	if loaded != 8 {
		t.Errorf("loaded = %d, want 8 after removing two loaded rows", loaded)
	}
}

func TestWritesRefuseTheWrongColumn(t *testing.T) {
	conn := newFakeConn(10)
	s, _ := newSession(t, conn)
	if err := s.SelectNode("things"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	if _, err := s.UpdateCell("name", []byte("x"), []byte("y"), "name"); err == nil {
		t.Error("addressing a row by a non-key column should be refused")
	}
	if _, err := s.UpdateCell("id", []byte("1"), []byte("y"), "nosuch"); err == nil {
		t.Error("writing a column that does not exist should be refused")
	}
}

// NULL into a NOT NULL column is refused before the statement runs, so the
// message names the constraint instead of surfacing a driver error.
func TestInsertRefusesNullInNotNullColumn(t *testing.T) {
	cols := []db.Column{
		{Name: "id", DBType: "INTEGER", IsPK: true},
		{Name: "name", DBType: "TEXT", Nullable: false},
		{Name: "note", DBType: "TEXT", Nullable: true},
	}
	conn := newFakeConn(3)
	conn.cols = cols
	s, _ := newSession(t, conn)
	if err := s.SelectNode("things"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	if err := s.InsertRow([]string{"name"}, [][]byte{nil}); err == nil {
		t.Error("a NULL into a NOT NULL column should be refused")
	}
	if err := s.InsertRow([]string{"name", "note"}, [][]byte{[]byte("x"), nil}); err != nil {
		t.Errorf("a valid insert was refused: %v", err)
	}
}

func TestRunQueryStreamsItsResult(t *testing.T) {
	conn := newFakeConn(3)
	s, rec := newSession(t, conn)
	if err := s.RunQuery("DROP TABLE things"); err == nil {
		t.Error("a write statement should never reach the connection")
	}
	if err := s.RunQuery("SELECT * FROM things"); err != nil {
		t.Fatalf("RunQuery: %v", err)
	}
	cols := rec.waitFor(t, EventColumns, nil).(WireColumns)
	if len(cols.Columns) != 2 {
		t.Errorf("columns = %+v, want the table's two", cols.Columns)
	}
	page := rec.waitFor(t, EventPage, func(d any) bool { return d.(WirePage).Final }).(WirePage)
	if len(page.Rows) != 3 {
		t.Errorf("got %d rows, want 3", len(page.Rows))
	}
	conn.mu.Lock()
	queries := append([]string(nil), conn.queries...)
	conn.mu.Unlock()
	if len(queries) != 1 || queries[0] != "SELECT * FROM things" {
		t.Errorf("connection saw %v, want exactly the one statement", queries)
	}
}

// A write must not cancel the page load that is filling the grid. This is the
// trap writeScope exists to avoid: the read scope cancels whatever is in flight.
func TestWriteScopeDoesNotCancelTheLoad(t *testing.T) {
	conn := newFakeConn(2000)
	s, rec := newSession(t, conn)
	if err := s.SelectNode("things"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}

	s.mu.Lock()
	loadCtx, _ := s.queryScopeLocked()
	writeCtx, done := s.writeScopeLocked()
	s.mu.Unlock()
	defer done()

	if loadCtx.Err() != nil {
		t.Error("taking a write scope cancelled the in-flight page load")
	}
	if writeCtx.Err() != nil {
		t.Error("a fresh write scope is already cancelled")
	}
	_ = rec
}

// Closing the connection must cancel an in-flight write: it is bound to the
// connection, not to the table.
func TestWriteScopeCancelledByClose(t *testing.T) {
	conn := newFakeConn(3)
	s, _ := newSession(t, conn)
	s.mu.Lock()
	wctx, _ := s.writeScopeLocked()
	s.mu.Unlock()
	s.Close()
	select {
	case <-wctx.Done():
	default:
		t.Error("closing the session left the write scope alive")
	}
}

// A second write supersedes the first: two concurrent writes would race the
// reload that follows them.
func TestWriteScopeSupersedesPrior(t *testing.T) {
	conn := newFakeConn(3)
	s, _ := newSession(t, conn)
	s.mu.Lock()
	first, _ := s.writeScopeLocked()
	second, done := s.writeScopeLocked()
	s.mu.Unlock()
	defer done()
	if first.Err() == nil {
		t.Error("a second write scope did not cancel the first")
	}
	if second.Err() != nil {
		t.Error("the newer write scope was cancelled by the older one")
	}
}

// A connection with no writer degrades to browsing, with a message rather than
// a crash.
func TestWritesRefusedWithoutAWriter(t *testing.T) {
	conn := &readOnlyConn{fake: newFakeConn(3)}
	rec := &recorder{}
	nodes, _ := conn.Catalog(context.Background())
	s := New("s1", conn, conn, "postgres", "server", nodes, rec.emit)
	if err := s.SelectNode("things"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	if s.Writable() {
		t.Error("a read-only connection should not report itself writable")
	}
	_, err := s.UpdateCell("id", []byte("1"), []byte("x"), "name")
	if err == nil || !errors.Is(err, errNoWriter) {
		t.Errorf("UpdateCell on a read-only connection = %v, want %q", err, errNoWriter)
	}
}

func TestSortLoadsFirstPageOnly(t *testing.T) {
	conn := newFakeConn(1200)
	s, rec := newSession(t, conn)
	if err := s.SelectNode("things"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	rec.waitFor(t, EventPage, func(d any) bool { return d.(WirePage).Offset == 0 })
	if err := s.SetSort("name", db.SortDesc); err != nil {
		t.Fatalf("SetSort: %v", err)
	}
	gen := s.Gen()
	rec.waitFor(t, EventPage, func(d any) bool {
		p := d.(WirePage)
		return p.Gen == gen && p.Offset == 0
	})
	time.Sleep(100 * time.Millisecond)
	for _, e := range rec.snapshot() {
		if e.name == EventPage {
			if p := e.data.(WirePage); p.Gen == gen && p.Offset >= db.PageSize {
				t.Errorf("a sort fetched offset %d before it was scrolled to", p.Offset)
			}
		}
	}
}

func TestEnsurePagesAppendsOnDemand(t *testing.T) {
	conn := newFakeConn(1200)
	s, rec := newSession(t, conn)
	if err := s.SelectNode("things"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	gen := s.Gen()
	rec.waitFor(t, EventPage, func(d any) bool {
		p := d.(WirePage)
		return p.Gen == gen && p.Offset == 0
	})
	s.EnsurePages(gen, []int{1})
	rec.waitFor(t, EventPage, func(d any) bool {
		p := d.(WirePage)
		return p.Gen == gen && p.Offset == db.PageSize
	})
	s.EnsurePages(gen, []int{2})
	rec.waitFor(t, EventPage, func(d any) bool {
		p := d.(WirePage)
		return p.Gen == gen && p.Offset == 2*db.PageSize && p.Final
	})
}

func TestUpdateSortColumnVerifiesLoadedPrefix(t *testing.T) {
	conn := newFakeConn(600)
	s, rec := newSession(t, conn)
	if err := s.SelectNode("things"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	if err := s.SetSort("name", db.SortAsc); err != nil {
		t.Fatalf("SetSort: %v", err)
	}
	gen := s.Gen()
	rec.waitFor(t, EventPage, func(d any) bool {
		p := d.(WirePage)
		return p.Gen == gen && p.Offset == 0
	})
	streams := rec.count(EventStream)
	result, err := s.UpdateCell("id", []byte("3"), []byte("edited"), "name")
	if err != nil {
		t.Fatalf("UpdateCell: %v", err)
	}
	if result == nil || result.Verified {
		t.Fatalf("an edit to the sort column needs a verify pass, got %+v", result)
	}
	rec.waitFor(t, EventPage, func(d any) bool {
		p := d.(WirePage)
		if p.Gen != gen || !p.Replace {
			return false
		}
		for _, row := range p.Rows {
			for _, cell := range row {
				if cell != nil && *cell == "edited" {
					return true
				}
			}
		}
		return false
	})
	if got := rec.count(EventStream); got != streams {
		t.Errorf("a sort-column edit restarted the stream (%d events, want %d)", got, streams)
	}
}

func TestInsertVerifiesLoadedPrefix(t *testing.T) {
	conn := newFakeConn(3)
	s, rec := newSession(t, conn)
	if err := s.SelectNode("things"); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	rec.waitFor(t, EventPage, func(d any) bool { return d.(WirePage).Final })
	streams := rec.count(EventStream)
	if err := s.InsertRow([]string{"name"}, [][]byte{[]byte("added")}); err != nil {
		t.Fatalf("InsertRow: %v", err)
	}
	page := rec.waitFor(t, EventPage, func(d any) bool {
		p := d.(WirePage)
		return p.Replace && p.Final && len(p.Rows) == 4
	}).(WirePage)
	if len(page.Rows) != 4 {
		t.Errorf("the verify pass returned %d rows, want the new row included", len(page.Rows))
	}
	if got := rec.count(EventStream); got != streams {
		t.Errorf("an insert restarted the stream (%d events, want %d)", got, streams)
	}
}

// readOnlyConn satisfies db.Conn and core.Queryer and nothing else. Embedding
// the fake would promote its writer methods, which is the very thing this type
// exists to withhold.
type readOnlyConn struct{ fake *fakeConn }

func (c *readOnlyConn) Catalog(ctx context.Context) ([]db.Node, error) { return c.fake.Catalog(ctx) }
func (c *readOnlyConn) Count(ctx context.Context, t string) (int64, error) {
	return c.fake.Count(ctx, t)
}
func (c *readOnlyConn) Page(ctx context.Context, q db.PageQuery) (*db.Page, error) {
	return c.fake.Page(ctx, q)
}
func (c *readOnlyConn) Close() error { return nil }
func (c *readOnlyConn) Query(ctx context.Context, stmt string, cap int) ([]db.Column, [][][]byte, error) {
	return c.fake.Query(ctx, stmt, cap)
}

func lastStream(rec *recorder) WireStream {
	events := rec.snapshot()
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].name == EventStream {
			return events[i].data.(WireStream)
		}
	}
	return WireStream{}
}

package app

import (
	"context"
	"sync"

	"fastview/internal/db"
)

type view uint8

const (
	viewConnect view = iota
	viewBrowse
)

// Snapshot is the UI-thread's consistent view of State at frame time.
type Snapshot struct {
	View       view
	Connected  bool
	DSLabel    string
	ConnID     string
	Nodes      []db.Node
	SelKey     string
	SelNode    db.Node
	HasSel     bool
	Rows       [][][]byte // accumulated pages of the active stream
	SortCol    string
	SortDir    db.SortDir
	Filter     string
	Loading    bool
	LoadErr    string
	LastMS     int64
	SelRow     int // index within Rows, -1 = none
	ShowDetail bool
	// RowsLoaded and RowsTotal say whether Rows is the whole table. The row
	// detail pane needs this before it will quote an absolute row number: the
	// loaded set is a prefix of a paged, sorted and filtered stream, so SelRow
	// is otherwise a position in the result set and not in the table.
	RowsLoaded bool
	RowsTotal  int
}

// State is FastView's shared application state. Safe for concurrent use:
// DB goroutines mutate under lock via generation-scoped callbacks; the UI
// goroutine reads Snapshots while laying out frames.
type State struct {
	mu         sync.Mutex
	conn       db.Conn
	connID     string
	dsLabel    string
	view       view
	nodes      []db.Node
	selKey     string
	selNode    db.Node
	hasSel     bool
	rows       [][][]byte
	sortCol    string
	sortDir    db.SortDir
	filter     string
	loading    bool
	loadErr    string
	lastMS     int64
	rowsTotal  int // known total once a stream has finished paging
	gen        int
	cancel     context.CancelFunc
	selRow     int
	showDetail bool

	// writeCancel is the scope for in-flight writes (P5-A1). Separate from
	// cancel because writes must outlive a table switch.
	writeCancel context.CancelFunc
	// exportCancel is the scope for a CSV export, kept apart from both the query
	// and write scopes. It shares its rationale with writeScope: an export is a
	// long read of a different shape, and running it through queryScope killed the
	// grid's page load — which never then cleared `loading`, so the "Loading…"
	// chip stayed on screen for the rest of the session.
	exportCancel context.CancelFunc
	// selHow is the pending post-write selection intent; see selectHow.
	selHow selectHow

	// pending is the row the user is still filling in, if any. See BeginInsert.
	pending *pendingInsert
}

// pendingInsert is a row that exists only in the view. The user asked for a new
// row, the grid shows it immediately and the field takes focus, and nothing is
// written until they save it.
//
// This is the only shape that works against real tables. SQL cannot invent a
// value for a NOT NULL column, so inserting a row up front with NULLs — which is
// what this used to do — fails on almost every real table, and then there is no
// row to type into. A row that exists client-side first, and is written when the
// user is satisfied with it, never has that problem and never writes junk.
type pendingInsert struct {
	table  string
	row    int // index into rows; always the last loaded row
	values map[string][]byte
}

func (s *State) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Snapshot{
		View:       s.view,
		Connected:  s.conn != nil,
		DSLabel:    s.dsLabel,
		ConnID:     s.connID,
		Nodes:      s.nodes,
		SelKey:     s.selKey,
		SelNode:    s.selNode,
		HasSel:     s.hasSel,
		Rows:       s.rows,
		SortCol:    s.sortCol,
		SortDir:    s.sortDir,
		Filter:     s.filter,
		Loading:    s.loading,
		LoadErr:    s.loadErr,
		LastMS:     s.lastMS,
		SelRow:     s.selRow,
		ShowDetail: s.showDetail,
		RowsLoaded: s.loading == false && s.rowsTotal > 0,
		RowsTotal:  s.rowsTotal,
	}
}

func (s *State) SetView(v view) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.view = v
}

// OpenConn adopts a live connection with its catalog, replacing any previous
// one and switching to the browse view.
func (s *State) OpenConn(c db.Conn, connID, dsLabel string, nodes []db.Node) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropLocked()
	s.conn = c
	s.connID = connID
	s.dsLabel = dsLabel
	s.nodes = nodes
	s.view = viewBrowse
}

// CloseConn tears down everything; safe to call repeatedly.
func (s *State) CloseConn() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropLocked()
	s.conn = nil
	s.connID = ""
	s.dsLabel = ""
	s.nodes = nil
	s.selKey, s.selNode, s.hasSel = "", db.Node{}, false
	s.rows = nil
	s.view = viewConnect
}

// Select switches the active catalog node and starts a fresh stream with
// cleared sort/filter (column sets differ between tables).
// Returns the stream generation for the loader goroutine.
func (s *State) Select(n db.Node) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancelScopeLocked()
	s.selKey = nodeKey(n)
	s.selNode = n
	s.hasSel = true
	s.sortCol, s.sortDir = "", db.SortNone
	s.filter = ""
	s.resetStreamLocked()
	return s.gen
}

// SetSort re-issues the active stream with a new sort order.
func (s *State) SetSort(col string, dir db.SortDir) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancelScopeLocked()
	s.sortCol, s.sortDir = col, dir
	s.resetStreamLocked()
	return s.gen
}

// SetFilter re-issues the active stream with a new WHERE fragment.
// On error, the previous filter and rows are kept so a typo never wipes
// the view; returns the generation plus the validation error (nil = applied).
func (s *State) SetFilter(fragment string, validate func(table string, cols []db.Column, filter string) error) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if validate != nil && s.hasSel {
		if err := validate(nodeKey(s.selNode), s.selNode.Columns, fragment); err != nil {
			return s.gen, err
		}
	}
	s.cancelScopeLocked()
	s.filter = fragment
	s.resetStreamLocked()
	return s.gen, nil
}

// Refresh invalidates loaded data but keeps all stream parameters.
func (s *State) Refresh() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancelScopeLocked()
	s.resetStreamLocked()
	return s.gen
}

// Gen returns the current stream generation.
func (s *State) Gen() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gen
}

// Conn returns the live connection (nil when disconnected). Callers must not
// cache it across OpenConn/CloseConn.
func (s *State) Conn() db.Conn {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conn
}

// AppendPage appends fetched rows to the active stream if gen still matches;
// ms is the fetch duration of this page, final marks end-of-stream.
func (s *State) AppendPage(gen int, rows [][][]byte, ms int64, final bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if gen != s.gen {
		return
	}
	merged := make([][][]byte, len(s.rows), len(s.rows)+len(rows))
	copy(merged, s.rows)
	merged = append(merged, rows...)
	s.rows = merged
	s.lastMS = ms
	if final {
		s.loading = false
		// A finished stream is the whole table, so the total is now known and an
		// absolute row number becomes truthful.
		s.rowsTotal = len(merged)
		// A write-triggered reload re-establishes the selection here, once the
		// full extent of the stream is known (see applyPendingSelectLocked).
		s.applyPendingSelectLocked(len(merged))
	}
}

// SetLoadError records a stream failure if gen still matches.
func (s *State) SetLoadError(gen int, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if gen != s.gen {
		return
	}
	s.loadErr = msg
	s.loading = false
}

func (s *State) SetSelRow(i int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.selRow = i
}

func (s *State) ToggleDetail() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.showDetail = !s.showDetail
}

// resetStreamLocked clears stream data and opens a new generation.
func (s *State) resetStreamLocked() {
	s.rowsTotal = 0
	// An unfinished row goes with the stream. Switching table, sorting or
	// filtering is the user moving on, and an unfinished row must never be
	// written behind their back.
	s.pending = nil
	s.rows = nil
	s.loadErr = ""
	s.lastMS = 0
	s.loading = true
	s.selRow = -1
	s.showDetail = false
	s.gen++
}

// cancelScopeLocked cancels any in-flight query scope.
func (s *State) cancelScopeLocked() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
}

// dropLocked cancels scopes and closes the connection asynchronously
// (Close may block; never on the UI thread).
func (s *State) dropLocked() {
	s.cancelScopeLocked()
	// A write in flight is bound to the connection, not to the table, so it
	// dies with the connection rather than surviving into the next one.
	if s.writeCancel != nil {
		s.writeCancel()
		s.writeCancel = nil
	}
	if c := s.conn; c != nil {
		go c.Close()
	}
}

// queryScope cancels any prior scope and returns a fresh context for a new
// unit of async work.
func (s *State) queryScope() (context.Context, context.CancelFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancelScopeLocked()
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	return ctx, cancel
}

// nodeKey renders the sidebar identity of a node: "schema.name" or "name".
func nodeKey(n db.Node) string {
	if n.Schema == "" {
		return n.Name
	}
	return n.Schema + "." + n.Name
}

// selectHow is where the row selection should land after a write-triggered
// reload. A write invalidates every cached page, so the view reloads from
// scratch and the selection has to be re-established deliberately.
type selectHow uint8

const (
	howNone selectHow = iota
	// afterKeep: the row is still at the same index. An UPDATE that does not
	// move the sort position lands back where it was.
	afterKeep
	// afterShiftUp: the row is one line earlier, because a DELETE moved every
	// later row up under OFFSET paging.
	afterShiftUp
	// afterEnd: select the last row that loaded, for an INSERT.
	afterEnd
)

// writeScope returns a context for a write, cancelled only when the connection
// closes. It deliberately does not go through queryScope: queryScope cancels
// whatever is in flight, so a write launched through it would kill the page
// load filling the grid, and a table switch would abandon a half-applied edit.
//
// This is plans §3.3 read literally — "closing a connection cancels the previous
// context" — rather than §3.2's "switching tables … cancels", which is correct
// for reads and wrong for writes.
func (s *State) writeScope() (context.Context, context.CancelFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	if s.writeCancel != nil {
		s.writeCancel() // supersede any earlier unclaimed scope
	}
	s.writeCancel = cancel
	return ctx, func() {
		cancel()
		s.mu.Lock()
		if s.writeCancel != nil {
			s.writeCancel = nil
		}
		s.mu.Unlock()
	}
}

// exportScope returns a context for a CSV export, cancelled only when the
// connection closes or a newer export starts. It must not go through queryScope:
// that cancels whatever read is in flight, and an export is not a reason to stop
// the grid loading.
func (s *State) exportScope() (context.Context, context.CancelFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	if s.exportCancel != nil {
		s.exportCancel() // a second export supersedes the first
	}
	s.exportCancel = cancel
	return ctx, func() {
		cancel()
		s.mu.Lock()
		if s.exportCancel != nil {
			s.exportCancel = nil
		}
		s.mu.Unlock()
	}
}

// BeginInsert appends a blank row to the view, selects it, and reports where it
// landed. It refuses while another insert is unfinished, so a second Insert
// cannot orphan the first row's values.
//
// Paging stops while a row is pending: the row lives at the end of the loaded
// set, and appending more pages underneath it would move it. That is the right
// trade — the user is mid-insert, not scrolling — and paging resumes when the
// row is written or discarded.
func (s *State) BeginInsert(table string, cols []db.Column) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending != nil {
		return -1, false
	}
	if len(cols) == 0 {
		return -1, false
	}
	row := make([][]byte, len(cols))
	values := make(map[string][]byte, len(cols))
	// The key is left nil: the database assigns it, which is why it is not in the
	// INSERT at all.
	s.rows = append(s.rows, row)
	s.pending = &pendingInsert{table: table, row: len(s.rows) - 1, values: values}
	s.selRow = s.pending.row
	s.showDetail = false
	return s.pending.row, true
}

// PendingRow reports the index of the unfilled row, or -1 when there is none.
func (s *State) PendingRow() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return -1
	}
	return s.pending.row
}

// PendingTable is the table a pending row would be written to, or "".
func (s *State) PendingTable() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return ""
	}
	return s.pending.table
}

// SetPendingValue records a value the user typed into a pending row, and mirrors
// it into the visible row so the grid shows what was entered.
func (s *State) SetPendingValue(col string, val []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return
	}
	s.pending.values[col] = val
	ci := s.selNodeColumnLocked(col)
	if ci >= 0 && s.pending.row < len(s.rows) {
		s.rows[s.pending.row][ci] = val
	}
}

// PendingValues is everything typed into a pending row, or nil when there is
// none. The key is absent, so the caller sends only the columns the user filled.
func (s *State) PendingValues() map[string][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return nil
	}
	out := make(map[string][]byte, len(s.pending.values))
	for k, v := range s.pending.values {
		out[k] = v
	}
	return out
}

// EndInsert takes the pending row back out of the view. discard drops the typed
// values; either way nothing was written, because the write only happens on save.
//
// It returns the row the selection should return to, and whether a row was
// actually pending.
func (s *State) EndInsert() (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return s.selRow, false
	}
	row := s.pending.row
	was := s.selRow == row
	s.pending = nil
	// Trim the row and everything after it: it is always the last one.
	if row < len(s.rows) {
		s.rows = s.rows[:row]
	}
	if was {
		s.selRow = row - 1
	}
	return s.selRow, true
}

// selNodeColumnLocked is the index of a named column in the selected node.
func (s *State) selNodeColumnLocked(name string) int {
	for i, c := range s.selNode.Columns {
		if c.Name == name {
			return i
		}
	}
	return -1
}

// selectAfter records where the selection should land once a reloaded stream
// finishes. Without it the user's place is simply gone, because
// resetStreamLocked clears selRow and every write reloads the stream.
func (s *State) selectAfter(how selectHow) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.selHow = how
}

// applyPendingSelect moves the selection onto reloaded rows, clamped to what
// actually arrived. The intent is consumed once.
func (s *State) applyPendingSelect(loaded int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.applyPendingSelectLocked(loaded)
}

// applyPendingSelectLocked is applyPendingSelect for callers already holding the
// lock (AppendPage).
func (s *State) applyPendingSelectLocked(loaded int) {
	how := s.selHow
	s.selHow = howNone
	if how == howNone || loaded <= 0 {
		return
	}
	want := s.selRow
	switch how {
	case afterShiftUp:
		want--
	case afterEnd:
		want = loaded - 1
	}
	want = min(max(want, 0), loaded-1)
	s.selRow = want
}

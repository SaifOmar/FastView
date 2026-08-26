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
	gen        int
	cancel     context.CancelFunc
	selRow     int
	showDetail bool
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

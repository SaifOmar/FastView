// Package core owns FastView's session state: one open connection, its
// catalog, the active row stream and the row being inserted.
//
// The split from the old Gio arrangement is deliberate. Gio needed a mutex
// because its UI thread read a Snapshot once per frame; here the frontend holds
// the rows themselves and appends them as page events arrive, so Go keeps only
// what cannot be recomputed from those events — the connection, the stream's
// shape, and the pending insert — and pushes everything else out as it happens.
//
// Threading rule, unchanged: nothing here blocks. Reads run on the loader
// goroutine, writes on the write scope, and both hand their results to EmitFunc
// rather than to a frame.
package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"fastview/internal/db"
	"fastview/internal/export"
)

// Event names. One event per kind, with the session id in the payload, so the
// frontend keeps a single subscription per kind rather than one per tab.
const (
	EventCatalog = "session:catalog"
	EventStream  = "session:stream"
	EventPage    = "session:page"
	EventError   = "session:error"
	EventStatus  = "session:status"
	EventColumns = "session:columns"
	EventLoading = "session:loading"
)

// Why a stream restarted. The frontend uses it only to decide whether to keep
// its column widths and pending editor text, but a write-triggered reload must
// be distinguishable from a user action.
const (
	ReasonSelect  = "select"
	ReasonSort    = "sort"
	ReasonFilter  = "filter"
	ReasonRefresh = "refresh"
	ReasonWrite   = "write"
	ReasonQuery   = "query"
)

const (
	// MaxPages caps one stream at 200 pages: the 100k-row flick-scroll limit.
	MaxPages = 200

	// QueryRowCap bounds a console result. A console statement has no stable
	// ordering to page through, so it is fetched in one capped read; without a
	// cap a runaway cross join would stream rows until the tab died.
	QueryRowCap = 5000

	// maxQueryBytes bounds what a selection export will write in one go.
	maxSelectionRows = 10000
)

// EmitFunc delivers an event to the frontend. The binding layer injects Wails'
// emitter; core takes it as a parameter so no file here imports a GUI runtime
// and the whole package stays testable with a plain function.
type EmitFunc func(name string, data any)

// Queryer is the read-only statement side of an adapter. It is declared here
// rather than added to db.Conn: the contract stays frozen, and a backend that
// cannot run one simply does not implement it — the same reason db.Writer is an
// optional interface instead of extra Conn methods.
type Queryer interface {
	Query(ctx context.Context, stmt string, rowCap int) ([]db.Column, [][][]byte, error)
}

type SQLExecutor interface {
	ExecSQL(ctx context.Context, stmt string) (int64, error)
}

type TableStructure = db.TableStructure
type ColumnInfo = db.ColumnInfo
type IndexInfo = db.IndexInfo
type ForeignKeyInfo = db.ForeignKeyInfo

type RowFetcher interface {
	FetchRow(ctx context.Context, table, pkCol string, pkVal []byte) ([]db.Column, [][]byte, error)
}

// ErrNoQueryer is returned when a connection cannot run console statements.
var ErrNoQueryer = errors.New("this connection cannot run queries")

// errNoWriter is returned when the connection is not writable. SQLite
// implements db.Writer; a connection that does not degrades to browsing.
var errNoWriter = errors.New("this connection is read-only")

// pendingInsert is a row that exists only in the view. The user asked for a new
// row, the grid shows it immediately, and nothing is written until they save it.
//
// This is the only shape that works against real tables: SQL cannot invent a
// value for a NOT NULL column, so inserting up front with NULLs fails on almost
// every real table and then there is no row to type into.
type pendingInsert struct {
	row    int
	values map[string][]byte
}

// Session is one open connection and everything scoped to it.
type Session struct {
	id    string
	kind  string
	label string
	emit  EmitFunc

	queryer Queryer
	fetcher RowFetcher

	mu      sync.Mutex
	conn    db.Conn
	writer  db.Writer
	nodes   []db.Node
	node    db.Node
	hasNode bool
	sortCol string
	sortDir db.SortDir
	filter  string
	gen     int
	loaded  int
	pending *pendingInsert

	cancel       context.CancelFunc
	writeCancel  context.CancelFunc
	exportCancel context.CancelFunc
	cache        *db.RowCache
}

// New adopts a live connection with its catalog. id is the tab's identity and
// appears on every event, which is how the frontend routes them.
func New(id string, c db.Conn, q Queryer, kind, label string, nodes []db.Node, emit EmitFunc) *Session {
	s := &Session{
		id:      id,
		kind:    kind,
		label:   label,
		emit:    emit,
		queryer: q,
		conn:    c,
		nodes:   nodes,
	}
	if w, ok := c.(db.Writer); ok {
		s.writer = w
	}
	if f, ok := c.(RowFetcher); ok {
		s.fetcher = f
	}
	s.cache = db.NewRowCache(s.fetchPage, 64)
	s.emit(EventCatalog, WireCatalog{Session: id, Kind: kind, Label: label, Nodes: WireNodes(nodes)})
	return s
}

// ID is the session's tab identity.
func (s *Session) ID() string { return s.id }

// Label is the datasource name shown in the statusbar and tab.
func (s *Session) Label() string { return s.label }

// Kind is "sqlite" or "postgres".
func (s *Session) Kind() string { return s.kind }

// Writable reports whether this session's rows can be changed at all.
func (s *Session) Writable() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writer != nil
}

// Columns is the active node's column list, for the selection export.
func (s *Session) Columns() ([]db.Column, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasNode {
		return nil, errors.New("select a table first")
	}
	return s.node.Columns, nil
}

func (s *Session) TableStructure(ctx context.Context, schema, name string) (TableStructure, error) {
	s.mu.Lock()
	c := s.conn
	s.mu.Unlock()
	if c == nil {
		return TableStructure{}, errors.New("no connection")
	}
	reader, ok := c.(db.Structurer)
	if !ok {
		return TableStructure{}, errors.New("table structure is unavailable for this connection")
	}
	return reader.TableStructure(ctx, schema, name)
}

// Close tears the session down: scopes are cancelled so nothing lands late, and
// the handle is closed off the caller's goroutine because Close can block.
func (s *Session) Close() {
	s.mu.Lock()
	s.dropLocked()
	c := s.conn
	s.conn = nil
	s.writer = nil
	s.nodes = nil
	s.node, s.hasNode = db.Node{}, false
	s.mu.Unlock()
	go func() {
		if c != nil {
			_ = c.Close()
		}
	}()
}

// fetchPage routes a cache miss to this session's connection.
func (s *Session) fetchPage(ctx context.Context, q db.PageQuery) (*db.Page, error) {
	s.mu.Lock()
	c := s.conn
	s.mu.Unlock()
	if c == nil {
		return nil, errors.New("no connection")
	}
	return c.Page(ctx, q)
}

// Status pushes a statusbar message.
func (s *Session) Status(text string, isErr bool) {
	s.emit(EventStatus, WireStatus{Session: s.id, Text: text, IsError: isErr})
}

// SelectNode makes a catalog entry active and resets the stream: a different
// table has different columns, so sort and filter start empty.
func (s *Session) SelectNode(key string) error {
	s.mu.Lock()
	var found *db.Node
	for i := range s.nodes {
		if NodeKey(s.nodes[i]) == key {
			found = &s.nodes[i]
			break
		}
	}
	if found == nil {
		s.mu.Unlock()
		return fmt.Errorf("no table named %q", key)
	}
	s.cancelScopeLocked()
	s.node = *found
	s.hasNode = true
	s.sortCol, s.sortDir = "", db.SortNone
	s.filter = ""
	gen := s.resetStreamLocked()
	s.mu.Unlock()
	s.restart(gen, ReasonSelect, true, []int{0})
	return nil
}

// SetSort re-issues the stream under a new sort order.
func (s *Session) SetSort(col string, dir db.SortDir) error {
	s.mu.Lock()
	if !s.hasNode {
		s.mu.Unlock()
		return errors.New("select a table first")
	}
	if err := s.checkSortColLocked(col); err != nil {
		s.mu.Unlock()
		return err
	}
	s.cancelScopeLocked()
	s.sortCol, s.sortDir = col, dir
	gen := s.resetStreamLocked()
	s.mu.Unlock()
	s.restart(gen, ReasonSort, false, []int{0})
	return nil
}

// SetFilter re-issues the stream under a new WHERE fragment. On rejection the
// previous filter and rows stand, so a typo never wipes the view.
func (s *Session) SetFilter(fragment string) error {
	s.mu.Lock()
	if !s.hasNode {
		s.mu.Unlock()
		return errors.New("select a table first")
	}
	if err := db.ValidateFilterFor(NodeKey(s.node), s.node.Columns, fragment); err != nil {
		s.mu.Unlock()
		return err
	}
	s.cancelScopeLocked()
	s.filter = fragment
	gen := s.resetStreamLocked()
	s.mu.Unlock()
	s.restart(gen, ReasonFilter, false, []int{0})
	return nil
}

// Refresh re-issues the stream, keeping sort and filter. It is the path behind
// F5 and Ctrl+R, and the one a write takes after invalidating the cache.
func (s *Session) Refresh() {
	s.mu.Lock()
	if !s.hasNode {
		s.mu.Unlock()
		return
	}
	s.cancelScopeLocked()
	gen := s.resetStreamLocked()
	s.mu.Unlock()
	s.restart(gen, ReasonRefresh, true, []int{0})
}

// checkSortColLocked refuses a sort column the catalog does not know. The
// adapters validate too; doing it here turns a typo into a message the status
// bar can show instead of a SQL error in the grid's error panel.
func (s *Session) checkSortColLocked(col string) error {
	if col == "" {
		return nil
	}
	for _, c := range s.node.Columns {
		if c.Name == col {
			return nil
		}
	}
	return fmt.Errorf("%q is not a column of %s", col, s.node.Name)
}

// restart announces a fresh stream and starts fetching it.
func (s *Session) restart(gen int, reason string, replace bool, initial []int) {
	s.mu.Lock()
	if !s.hasNode || s.gen != gen {
		s.mu.Unlock()
		return
	}
	nodeKey := NodeKey(s.node)
	s.mu.Unlock()
	s.emit(EventLoading, WireLoading{Session: s.id, Loading: true})
	s.emit(EventStream, WireStream{Session: s.id, NodeKey: nodeKey, Gen: gen, Reason: reason, Replace: replace})
	s.loadPages(gen, initial, true, false)
}

// loadPages fetches the stream page by page until a short page, the cap, a
// cancellation, or a newer generation. Every page is announced as it lands, so
// the grid fills progressively instead of waiting for the whole stream.
func (s *Session) loadPages(gen int, pages []int, firstReplace bool, allReplace bool) {
	s.mu.Lock()
	if !s.hasNode {
		s.mu.Unlock()
		return
	}
	node, sortCol, sortDir, filter := s.node, s.sortCol, s.sortDir, s.filter
	key := db.CacheKey{
		ConnID:  s.id,
		Table:   NodeKey(node),
		SortCol: sortCol,
		SortDir: sortDir,
		Filter:  filter,
	}
	ctx, done := s.queryScopeLocked()
	s.mu.Unlock()

	if pages == nil {
		pages = make([]int, 0, MaxPages)
		for p := 0; p < MaxPages; p++ {
			pages = append(pages, p)
		}
	}
	go func() {
		defer done()
		first := true
		for _, p := range pages {
			if p < 0 || p >= MaxPages {
				return
			}
			// A row the user is filling in lives at the end of the loaded set, so
			// paging would slide it up as pages landed underneath. Paging resumes
			// when the row is written or discarded.
			if s.PendingRow() >= 0 {
				return
			}
			t0 := time.Now()
			pg, err := s.cache.Get(ctx, key, p)
			ms := time.Since(t0).Milliseconds()
			if ctx.Err() != nil || s.Gen() != gen {
				return
			}
			if err != nil {
				s.emit(EventError, WireError{Session: s.id, Gen: gen, Text: err.Error()})
				return
			}
			final := len(pg.Rows) < db.PageSize || p == MaxPages-1
			replace := allReplace || (firstReplace && first)
			first = false
			loaded := 0
			if !allReplace {
				loaded = s.addLoaded(len(pg.Rows))
			}
			s.emit(EventPage, WirePage{
				Session: s.id,
				Gen:     gen,
				Offset:  pg.Offset,
				Rows:    WireRows(pg.Rows, node.Columns),
				MS:      ms,
				Final:   final,
				Loaded:  loaded,
				Replace: replace,
			})
			if final {
				return
			}
		}
	}()
}

func (s *Session) EnsurePages(gen int, pages []int) {
	s.mu.Lock()
	if !s.hasNode || gen != s.gen {
		s.mu.Unlock()
		return
	}
	node, sortCol, sortDir, filter := s.node, s.sortCol, s.sortDir, s.filter
	key := db.CacheKey{
		ConnID:  s.id,
		Table:   NodeKey(node),
		SortCol: sortCol,
		SortDir: sortDir,
		Filter:  filter,
	}
	s.mu.Unlock()
	go func() {
		for _, p := range pages {
			if p < 0 || p >= MaxPages {
				return
			}
			if s.Gen() != gen || s.PendingRow() >= 0 {
				return
			}
			s.mu.Lock()
			closed := s.conn == nil
			s.mu.Unlock()
			if closed {
				return
			}
			t0 := time.Now()
			pg, err := s.cache.Get(context.Background(), key, p)
			ms := time.Since(t0).Milliseconds()
			if s.Gen() != gen {
				return
			}
			if err != nil {
				s.emit(EventError, WireError{Session: s.id, Gen: gen, Text: err.Error()})
				return
			}
			final := len(pg.Rows) < db.PageSize || p == MaxPages-1
			s.emit(EventPage, WirePage{
				Session: s.id,
				Gen:     gen,
				Offset:  pg.Offset,
				Rows:    WireRows(pg.Rows, node.Columns),
				MS:      ms,
				Final:   final,
				Loaded:  s.addLoaded(len(pg.Rows)),
			})
			if final {
				return
			}
		}
	}()
}

func (s *Session) verifyLoaded(have int) {
	s.mu.Lock()
	if !s.hasNode {
		s.mu.Unlock()
		return
	}
	node, sortCol, sortDir, filter := s.node, s.sortCol, s.sortDir, s.filter
	key := db.CacheKey{
		ConnID:  s.id,
		Table:   NodeKey(node),
		SortCol: sortCol,
		SortDir: sortDir,
		Filter:  filter,
	}
	gen := s.gen
	s.mu.Unlock()
	pages := have / db.PageSize
	if have%db.PageSize != 0 {
		pages++
	}
	if pages < 1 {
		pages = 1
	}
	if pages > MaxPages {
		pages = MaxPages
	}
	list := make([]int, 0, pages)
	for p := 0; p < pages; p++ {
		list = append(list, p)
	}
	go func() {
		for _, p := range list {
			if s.Gen() != gen || s.PendingRow() >= 0 {
				return
			}
			s.mu.Lock()
			closed := s.conn == nil
			s.mu.Unlock()
			if closed {
				return
			}
			t0 := time.Now()
			pg, err := s.cache.Get(context.Background(), key, p)
			ms := time.Since(t0).Milliseconds()
			if s.Gen() != gen {
				return
			}
			if err != nil {
				s.emit(EventError, WireError{Session: s.id, Gen: gen, Text: err.Error()})
				return
			}
			final := p == len(list)-1
			s.emit(EventPage, WirePage{
				Session: s.id,
				Gen:     gen,
				Offset:  pg.Offset,
				Rows:    WireRows(pg.Rows, node.Columns),
				MS:      ms,
				Final:   final,
				Loaded:  have,
				Replace: true,
			})
			if len(pg.Rows) < db.PageSize {
				return
			}
		}
	}()
}

// Gen is the current stream generation; a loader whose generation no longer
// matches has been superseded and must drop its result.
func (s *Session) Gen() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gen
}

// addLoaded accumulates the loaded row count and returns it. The count lives
// here rather than in the frontend because BeginInsert has to say where the new
// row lands, and only Go knows how much it has sent.
func (s *Session) addLoaded(n int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loaded += n
	return s.loaded
}

func (s *Session) loadedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loaded
}

// resetStreamLocked clears stream state and opens a new generation.
func (s *Session) resetStreamLocked() int {
	// An unfinished row goes with the stream. Switching table, sorting or
	// filtering is the user moving on, and an unfinished row must never be
	// written behind their back.
	s.pending = nil
	s.loaded = 0
	s.gen++
	return s.gen
}

// queryScopeLocked cancels any prior read scope and returns a fresh context for
// a new unit of async work.
func (s *Session) queryScopeLocked() (context.Context, context.CancelFunc) {
	s.cancelScopeLocked()
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	return ctx, cancel
}

func (s *Session) cancelScopeLocked() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
}

// dropLocked cancels every scope and releases the handle.
func (s *Session) dropLocked() {
	s.cancelScopeLocked()
	// A write in flight is bound to the connection, not to the table, so it dies
	// with the connection rather than surviving into the next one.
	if s.writeCancel != nil {
		s.writeCancel()
		s.writeCancel = nil
	}
	if s.exportCancel != nil {
		s.exportCancel()
		s.exportCancel = nil
	}
}

// writeScopeLocked returns a context for a write, cancelled only when the
// connection closes. It deliberately does not go through queryScopeLocked:
// queryScopeLocked cancels whatever read is in flight, so a write launched
// through it would kill the page load filling the grid, and a table switch would
// abandon a half-applied edit.
func (s *Session) writeScopeLocked() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	if s.writeCancel != nil {
		s.writeCancel() // supersede any earlier unclaimed scope
	}
	s.writeCancel = cancel
	return ctx, func() {
		cancel()
		s.mu.Lock()
		s.writeCancel = nil
		s.mu.Unlock()
	}
}

// exportScopeLocked is writeScopeLocked's counterpart for an export: a long read
// of a different shape that must not cancel the grid's page load.
func (s *Session) exportScopeLocked() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	if s.exportCancel != nil {
		s.exportCancel() // a second export supersedes the first
	}
	s.exportCancel = cancel
	return ctx, func() {
		cancel()
		s.mu.Lock()
		s.exportCancel = nil
		s.mu.Unlock()
	}
}

// BeginInsert reserves the row the user is about to fill in and reports where it
// lands: one past the last loaded row. It refuses while another insert is
// unfinished, so a second Insert cannot orphan the first row's values.
func (s *Session) BeginInsert() (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending != nil || !s.hasNode || len(s.node.Columns) == 0 {
		return -1, false
	}
	row := s.loaded
	s.pending = &pendingInsert{row: row, values: make(map[string][]byte)}
	return row, true
}

// PendingRow is the index of the unfinished row, or -1 when there is none.
func (s *Session) PendingRow() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return -1
	}
	return s.pending.row
}

// EndInsert discards an unfinished row. Nothing was ever written, so this is a
// discard rather than a delete.
func (s *Session) EndInsert() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return false
	}
	s.pending = nil
	return true
}

func (s *Session) UpdateCell(pkCol string, pkVal, val []byte, col string) (*WriteResult, error) {
	s.mu.Lock()
	node, w, err := s.writeTargetLocked(pkCol, col)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	table := NodeKey(node)
	sortCol := s.sortCol
	key := db.CacheKey{ConnID: s.id, Table: table, SortCol: sortCol, SortDir: s.sortDir, Filter: s.filter}
	ctx, done := s.writeScopeLocked()
	s.mu.Unlock()
	defer done()
	if err := w.UpdateCell(ctx, table, pkCol, pkVal, col, val); err != nil {
		return nil, err
	}
	s.cache.Invalidate(key)
	if sortCol != "" && col == sortCol {
		s.verifyLoaded(s.loadedCount())
		return &WriteResult{Verified: false}, nil
	}
	if s.fetcher == nil {
		return &WriteResult{Verified: false}, nil
	}
	cols, row, err := s.fetcher.FetchRow(ctx, table, pkCol, pkVal)
	if err != nil {
		return &WriteResult{Verified: false}, nil
	}
	return &WriteResult{Row: WireRows([][][]byte{row}, cols)[0], Verified: true}, nil
}

func (s *Session) InsertRow(cols []string, vals [][]byte) error {
	if len(cols) == 0 {
		return errors.New("type something into the new row before saving")
	}
	if len(cols) != len(vals) {
		return errors.New("column and value counts do not match")
	}
	s.mu.Lock()
	node, w, err := s.writeTargetLocked("", "")
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if err := s.checkInsertLocked(node, cols, vals); err != nil {
		s.mu.Unlock()
		return err
	}
	table := NodeKey(node)
	key := db.CacheKey{ConnID: s.id, Table: table, SortCol: s.sortCol, SortDir: s.sortDir, Filter: s.filter}
	s.pending = nil
	ctx, done := s.writeScopeLocked()
	s.mu.Unlock()
	defer done()
	if err := w.InsertRow(ctx, table, cols, vals); err != nil {
		return err
	}
	s.cache.Invalidate(key)
	s.mu.Lock()
	s.loaded++
	have := s.loaded
	s.mu.Unlock()
	s.verifyLoaded(have)
	return nil
}

func (s *Session) DeleteRows(refs []db.RowIdentity) (int, error) {
	if len(refs) == 0 {
		return 0, nil
	}
	s.mu.Lock()
	node, w, err := s.writeTargetLocked(refs[0].Col, "")
	if err != nil {
		s.mu.Unlock()
		return 0, err
	}
	pk, _ := db.Editable(node)
	for _, r := range refs {
		if r.Col != pk.Name {
			s.mu.Unlock()
			return 0, fmt.Errorf("%s is not the primary key of %s", r.Col, node.Name)
		}
	}
	table := NodeKey(node)
	key := db.CacheKey{ConnID: s.id, Table: table, SortCol: s.sortCol, SortDir: s.sortDir, Filter: s.filter}
	ctx, done := s.writeScopeLocked()
	s.mu.Unlock()
	defer done()
	for _, r := range refs {
		if err := w.DeleteRow(ctx, table, r.Col, r.Val); err != nil {
			s.cache.Invalidate(key)
			s.verifyLoaded(s.loadedCount())
			return 0, err
		}
	}
	s.cache.Invalidate(key)
	s.mu.Lock()
	s.loaded -= len(refs)
	if s.loaded < 0 {
		s.loaded = 0
	}
	s.mu.Unlock()
	return len(refs), nil
}

// writeTargetLocked resolves the node a write applies to and refuses the writes
// that could not address a row: no table selected, no writer, or no
// single-column primary key to address one by.
func (s *Session) writeTargetLocked(pkCol, col string) (db.Node, db.Writer, error) {
	if !s.hasNode {
		return db.Node{}, nil, errors.New("select a table first")
	}
	if s.writer == nil {
		return db.Node{}, nil, errNoWriter
	}
	node := s.node
	if _, ok := db.Editable(node); !ok {
		return db.Node{}, nil, fmt.Errorf("%s has no single-column primary key, so its rows cannot be changed", node.Name)
	}
	if pkCol != "" {
		pk, _ := db.Editable(node)
		if pkCol != pk.Name {
			return db.Node{}, nil, fmt.Errorf("%s is not the primary key of %s", pkCol, node.Name)
		}
	}
	if col != "" {
		if err := checkColumn(node, col); err != nil {
			return db.Node{}, nil, err
		}
	}
	return node, s.writer, nil
}

// checkColumn refuses a column the node does not have, or one holding raw
// bytes. Both would otherwise become a SQL error from the driver, or — worse —
// a write that lands with the wrong type.
func checkColumn(node db.Node, col string) error {
	for _, c := range node.Columns {
		if c.Name != col {
			continue
		}
		if !db.EditableCell(c) {
			return fmt.Errorf("%s is binary and cannot be edited as text", c.Name)
		}
		return nil
	}
	return fmt.Errorf("%q is not a column of %s", col, node.Name)
}

// checkInsertLocked validates an insert's columns: each must exist, be
// editable, and accept a NULL. A column left out of the list keeps its default,
// which is the difference between "add a row" and "add a row of nulls".
func (s *Session) checkInsertLocked(node db.Node, cols []string, vals [][]byte) error {
	for i, name := range cols {
		if err := checkColumn(node, name); err != nil {
			return err
		}
		for _, c := range node.Columns {
			if c.Name == name && vals[i] == nil && !c.Nullable {
				return fmt.Errorf("%s is NOT NULL; NULL is not allowed", c.Name)
			}
		}
	}
	return nil
}

// ExportCSV writes the current view to path, or just the rows handed in when
// only is non-empty — the selection export. The streaming path is used for the
// whole view because a view can be a hundred thousand rows, and the rows are
// re-read under the same sort and filter the grid is showing.
func (s *Session) ExportCSV(path string, only [][][]byte) error {
	s.mu.Lock()
	if !s.hasNode {
		s.mu.Unlock()
		return errors.New("select a table first")
	}
	node, sortCol, sortDir, filter := s.node, s.sortCol, s.sortDir, s.filter
	conn := s.conn
	ctx, done := s.exportScopeLocked()
	s.mu.Unlock()

	s.Status("export…", false)
	go func() {
		defer done()
		f, err := createFile(path)
		if err != nil {
			s.Status("export: "+err.Error(), true)
			return
		}
		defer f.Close()

		var n int64
		if len(only) > 0 {
			n, err = export.WriteRows(f, node.Columns, only)
		} else {
			n, err = export.ExportCSV(ctx, conn, NodeKey(node), node.Columns, sortCol, sortDir, filter, f, nil)
		}
		if err != nil {
			s.Status("export: "+err.Error(), true)
			return
		}
		s.Status(fmt.Sprintf("exported %s rows → %s", humanCount(n), path), false)
	}()
	return nil
}

// RowsFromWire turns the frontend's cells back into bytes for the selection
// export. A base64 cell is a binary column, whose bytes survive JSON only in
// that encoding; a text cell is its own bytes.
func RowsFromWire(rows [][]*string, cols []db.Column) ([][][]byte, error) {
	if len(rows) > maxSelectionRows {
		return nil, fmt.Errorf("a selection export is capped at %d rows", maxSelectionRows)
	}
	out := make([][][]byte, 0, len(rows))
	for _, row := range rows {
		cells := make([][]byte, len(row))
		for i, cell := range row {
			if cell == nil {
				continue
			}
			if colEncoding(cols, i) == EncBase64 {
				b, err := decodeBase64(*cell)
				if err != nil {
					return nil, fmt.Errorf("row cell %d: %w", i, err)
				}
				cells[i] = b
				continue
			}
			cells[i] = []byte(*cell)
		}
		out = append(out, cells)
	}
	return out, nil
}

// RunQuery runs one console statement and streams the whole result set back as
// pages. A statement has no stable ordering to page through, so it is one
// capped read rather than the paged stream a table uses.
func (s *Session) RunQuery(stmt string) error {
	return s.RunSQL(stmt, false)
}

func (s *Session) RunSQL(stmt string, allowWrite bool) error {
	if err := GuardQuery(stmt); err == nil {
		return s.runReadQuery(stmt)
	} else if !allowWrite {
		return err
	}
	body, err := stripLeadingNoise(stmt)
	if err != nil {
		return err
	}
	if body == "" {
		return errors.New("type a query first")
	}
	if _, multiple := trailingStatement(body); multiple {
		return errors.New("one statement at a time: the console runs a single query")
	}
	exec, ok := s.conn.(SQLExecutor)
	if !ok {
		return errNoWriter
	}
	t0 := time.Now()
	rows, err := exec.ExecSQL(context.Background(), stmt)
	if err != nil {
		return err
	}
	s.Status(fmt.Sprintf("Statement executed · %s rows affected (%s)", humanCount(rows), time.Since(t0).Round(time.Millisecond)), false)
	nodes, catErr := s.conn.Catalog(context.Background())
	s.mu.Lock()
	if catErr == nil {
		s.nodes = nodes
		if s.hasNode {
			key := NodeKey(s.node)
			s.hasNode = false
			for _, n := range nodes {
				if NodeKey(n) == key {
					s.node = n
					s.hasNode = true
					break
				}
			}
		}
	}
	node := s.hasNode
	s.mu.Unlock()
	if catErr == nil {
		s.emit(EventCatalog, WireCatalog{Session: s.id, Kind: s.kind, Label: s.label, Nodes: WireNodes(nodes)})
	}
	if node {
		s.Refresh()
	}
	return nil
}

func (s *Session) runReadQuery(stmt string) error {
	if s.queryer == nil {
		return ErrNoQueryer
	}
	s.mu.Lock()
	s.cancelScopeLocked()
	s.pending = nil
	s.loaded = 0
	s.gen++
	gen := s.gen
	ctx, done := s.queryScopeLocked()
	s.mu.Unlock()

	s.emit(EventLoading, WireLoading{Session: s.id, Loading: true})
	go func() {
		defer done()
		t0 := time.Now()
		cols, rows, err := s.queryer.Query(ctx, stmt, QueryRowCap)
		ms := time.Since(t0).Milliseconds()
		if ctx.Err() != nil || s.Gen() != gen {
			return
		}
		if err != nil {
			s.emit(EventError, WireError{Session: s.id, Gen: gen, Text: err.Error()})
			return
		}
		s.emit(EventColumns, WireColumns{Session: s.id, Columns: WireColumnsOf(cols)})
		s.emit(EventStream, WireStream{Session: s.id, Gen: gen, Reason: ReasonQuery, Replace: true})
		for off := 0; off < len(rows); off += db.PageSize {
			end := min(off+db.PageSize, len(rows))
			s.emit(EventPage, WirePage{
				Session: s.id,
				Gen:     gen,
				Offset:  off,
				Rows:    WireRows(rows[off:end], cols),
				MS:      ms,
				Final:   end == len(rows),
				Loaded:  s.addLoaded(end - off),
			})
		}
		if len(rows) == 0 {
			// An empty result still has to close the stream, or the grid would
			// sit on its loading chip forever.
			s.emit(EventPage, WirePage{Session: s.id, Gen: gen, Final: true})
		}
		if len(rows) == QueryRowCap {
			s.Status(fmt.Sprintf("showing the first %s rows", humanCount(int64(QueryRowCap))), false)
		}
	}()
	return nil
}

// NodeKey renders a node's sidebar identity: "schema.name" or "name".
func NodeKey(n db.Node) string {
	if n.Schema == "" {
		return n.Name
	}
	return n.Schema + "." + n.Name
}

// humanCount renders 1234567 as "1,234,567".
func humanCount(n int64) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	for i, c := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteByte(c)
	}
	return b.String()
}

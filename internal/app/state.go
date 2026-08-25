package app

import (
	"context"
	"sync"

	"fastview/internal/db"
)

// Snapshot is the UI-thread's consistent view of State at frame time.
type Snapshot struct {
	Connected    bool
	DSLabel      string
	Selected     db.Node
	HasSelection bool
	ShowDetail   bool
}

// State is FastView's shared application state. Safe for concurrent use:
// DB goroutines mutate under lock via queryScope-bound callbacks; the UI
// goroutine reads Snapshots while laying out frames.
type State struct {
	mu         sync.Mutex
	conn       db.Conn
	dsLabel    string
	sel        db.Node
	hasSel     bool
	showDetail bool
	cancel     context.CancelFunc
}

func (s *State) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Snapshot{
		Connected:    s.conn != nil,
		DSLabel:      s.dsLabel,
		Selected:     s.sel,
		HasSelection: s.hasSel,
		ShowDetail:   s.showDetail,
	}
}

func (s *State) OpenConn(c db.Conn, dsLabel string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropLocked()
	s.conn = c
	s.dsLabel = dsLabel
}

func (s *State) CloseConn() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropLocked()
	s.conn = nil
	s.dsLabel = ""
	s.sel, s.hasSel = db.Node{}, false
}

func (s *State) Select(n db.Node) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropLocked()
	s.sel = n
	s.hasSel = true
}

func (s *State) ToggleDetail() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.showDetail = !s.showDetail
}

// dropLocked cancels the active query scope and closes the connection
// asynchronously (Close may block; never on the UI thread).
func (s *State) dropLocked() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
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
	if s.cancel != nil {
		s.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	return ctx, cancel
}

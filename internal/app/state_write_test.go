package app

import (
	"testing"
)

func TestSelectAfterKeepsIndex(t *testing.T) {
	s := &State{}
	s.selRow = 7
	s.selectAfter(afterKeep)
	s.applyPendingSelect(20)
	if s.selRow != 7 {
		t.Errorf("selRow = %d, want 7 — an UPDATE should leave the cursor put", s.selRow)
	}
}

// A DELETE shifts every later row up by one under OFFSET paging, so keeping the
// same index would land the cursor on the row that took its place.
func TestSelectAfterDeleteShiftsUp(t *testing.T) {
	s := &State{}
	s.selRow = 7
	s.selectAfter(afterShiftUp)
	s.applyPendingSelect(20)
	if s.selRow != 6 {
		t.Errorf("selRow = %d, want 6 — a DELETE moves the target one line up", s.selRow)
	}
}

func TestSelectAfterInsertGoesToEnd(t *testing.T) {
	s := &State{}
	s.selRow = 3
	s.selectAfter(afterEnd)
	s.applyPendingSelect(20)
	if s.selRow != 19 {
		t.Errorf("selRow = %d, want 19 — an INSERT should select the last loaded row", s.selRow)
	}
}

// The reload may come back shorter than the cursor was, e.g. the deleted row
// was the last one. The selection must clamp, never point past the end.
func TestSelectAfterClampsToLoaded(t *testing.T) {
	tests := []struct {
		name   string
		how    selectHow
		selRow int
		loaded int
		want   int
	}{
		{"shift past the start clamps to zero", afterShiftUp, 0, 5, 0},
		{"keep beyond the end clamps to the last row", afterKeep, 99, 5, 4},
		{"end with a single row", afterEnd, 0, 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &State{selRow: tt.selRow}
			s.selectAfter(tt.how)
			s.applyPendingSelect(tt.loaded)
			if s.selRow != tt.want {
				t.Errorf("selRow = %d, want %d", s.selRow, tt.want)
			}
		})
	}
}

// An empty reload has nothing to select, so the intent is dropped rather than
// pointing at row 0 of an empty grid.
func TestSelectAfterEmptyStream(t *testing.T) {
	s := &State{selRow: 5}
	s.selectAfter(afterKeep)
	s.applyPendingSelect(0)
	if s.selHow != howNone {
		t.Error("the intent should be consumed even when nothing loaded")
	}
	if s.selRow != 5 {
		t.Errorf("selRow = %d, want it left alone at 5", s.selRow)
	}
}

// The intent is consumed once, so a later ordinary reload does not yank the
// cursor again.
func TestSelectAfterIsConsumedOnce(t *testing.T) {
	s := &State{selRow: 4}
	s.selectAfter(afterEnd)
	s.applyPendingSelect(10) // now 9
	s.selRow = 2             // user moves
	s.applyPendingSelect(10)
	if s.selRow != 2 {
		t.Errorf("selRow = %d, want 2 — a stale intent re-applied the selection", s.selRow)
	}
}

// Without an intent, loading must not touch the selection.
func TestAppendWithoutIntentLeavesSelection(t *testing.T) {
	s := &State{selRow: 3}
	s.appendPageForTest(nil, true)
	if s.selRow != 3 {
		t.Errorf("selRow = %d, want 3 — an ordinary reload moved the selection", s.selRow)
	}
}

// A write must not cancel the page load that is filling the grid. This is the
// trap writeScope exists to avoid: queryScope cancels whatever is in flight.
func TestWriteScopeDoesNotCancelTheLoad(t *testing.T) {
	s := &State{}
	loadCtx, _ := s.queryScope()

	wctx, done := s.writeScope()
	defer done()

	if loadCtx.Err() != nil {
		t.Error("taking a write scope cancelled the in-flight page load")
	}
	if wctx.Err() != nil {
		t.Error("a fresh write scope is already cancelled")
	}
}

// Closing the connection must cancel an in-flight write: it is bound to the
// connection, not to the table.
func TestWriteScopeCancelledByClose(t *testing.T) {
	s := &State{}
	wctx, _ := s.writeScope()
	s.CloseConn()
	select {
	case <-wctx.Done():
	default:
		t.Error("closing the connection left the write scope alive")
	}
}

// A second write supersedes the first: the connID is a data dependency, and two
// concurrent writes to the same cached pages would race the reload.
func TestWriteScopeSupersedesPrior(t *testing.T) {
	s := &State{}
	first, _ := s.writeScope()
	second, done := s.writeScope()
	defer done()
	if first.Err() == nil {
		t.Error("a second write scope did not cancel the first")
	}
	if second.Err() != nil {
		t.Error("the newer write scope was cancelled by the older one")
	}
}

// The reload that follows a write re-establishes the selection when the stream
// completes, through the same path a normal load uses.
func TestAppendAppliesPendingSelect(t *testing.T) {
	s := &State{}
	s.selRow = 5
	s.selectAfter(afterShiftUp)
	s.appendPageForTest([][][]byte{{[]byte("a")}, {[]byte("b")}, {[]byte("c")}}, false)
	if s.selRow != 5 {
		t.Errorf("selRow = %d before the stream ends, want it still 5", s.selRow)
	}
	// Four rows total now, so a delete that shifted the cursor to 5 must clamp
	// to the last valid index, 3.
	s.appendPageForTest([][][]byte{{[]byte("d")}}, true)
	if s.selRow != 3 {
		t.Errorf("selRow = %d, want 3 — the reload landed shorter than the cursor", s.selRow)
	}
}

// appendPageForTest drives AppendPage outside a generation, for the state tests
// above. It deliberately bypasses the generation check so a test can append
// without first opening a connection.
func (s *State) appendPageForTest(rows [][][]byte, final bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows = append(s.rows, rows...)
	if final {
		s.loading = false
		s.applyPendingSelectLocked(len(s.rows))
	}
}

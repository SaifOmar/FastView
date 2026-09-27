package app

import "testing"

func TestNextZone(t *testing.T) {
	tests := []struct {
		name string
		cur  focusZone
		back bool
		want focusZone
	}{
		{"forward from toolbar", zoneToolbar, false, zoneSidebar},
		{"forward from sidebar", zoneSidebar, false, zoneGrid},
		{"forward from grid", zoneGrid, false, zoneFilter},
		{"forward wraps to toolbar", zoneFilter, false, zoneToolbar},
		{"back from toolbar wraps to filter", zoneToolbar, true, zoneFilter},
		{"back from filter", zoneFilter, true, zoneGrid},
		{"back from grid", zoneGrid, true, zoneSidebar},
		{"back from sidebar", zoneSidebar, true, zoneToolbar},
		{"zero value is toolbar", focusZone(0), false, zoneSidebar},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := nextZone(tt.cur, tt.back); got != tt.want {
				t.Errorf("nextZone(%v, %v) = %v, want %v", tt.cur, tt.back, got, tt.want)
			}
		})
	}
}

// The Tab cycle must visit every zone exactly once and return to the start,
// otherwise Shift+Tab from the toolbar can strand the user.
func TestNextZoneCycleVisitsAllZones(t *testing.T) {
	seen := map[focusZone]bool{}
	z := zoneToolbar
	for i := 0; i < int(zoneCount); i++ {
		seen[z] = true
		z = nextZone(z, false)
	}
	if z != zoneToolbar {
		t.Errorf("forward cycle did not return to start: ended at %v", z)
	}
	if len(seen) != int(zoneCount) {
		t.Errorf("forward cycle visited %d zones, want %d", len(seen), zoneCount)
	}

	seen = map[focusZone]bool{}
	z = zoneToolbar
	for i := 0; i < int(zoneCount); i++ {
		seen[z] = true
		z = nextZone(z, true)
	}
	if z != zoneToolbar {
		t.Errorf("backward cycle did not return to start: ended at %v", z)
	}
	if len(seen) != int(zoneCount) {
		t.Errorf("backward cycle visited %d zones, want %d", len(seen), zoneCount)
	}
}

func TestFocusZoneString(t *testing.T) {
	tests := []struct {
		z    focusZone
		want string
	}{
		{zoneToolbar, "toolbar"},
		{zoneSidebar, "sidebar"},
		{zoneGrid, "grid"},
		{zoneFilter, "filter"},
		{zoneCount, "?"},
		{focusZone(99), "?"},
	}
	for _, tt := range tests {
		if got := tt.z.String(); got != tt.want {
			t.Errorf("focusZone(%d).String() = %q, want %q", tt.z, got, tt.want)
		}
	}
}

func TestClampRow(t *testing.T) {
	tests := []struct {
		name  string
		cur   int
		delta int
		count int
		want  int
	}{
		{"down from none enters first row", -1, 1, 10, 0},
		{"up from none enters first row", -1, -1, 10, 0},
		{"down advances", 3, 1, 10, 4},
		{"up retreats", 3, -1, 10, 2},
		{"down clamps at last row", 9, 1, 10, 9},
		{"up clamps at first row", 0, -1, 10, 0},
		{"large delta clamps to last", 0, 999, 10, 9},
		{"large negative delta clamps to first", 9, -999, 10, 0},
		{"empty result set has no selection", 0, 1, 0, -1},
		{"empty result set from none", -1, -1, 0, -1},
		{"single row stays on row zero", 0, 1, 1, 0},
		{"page jump past the end lands on last", 0, 40, 10, 9},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := clampRow(tt.cur, tt.delta, tt.count); got != tt.want {
				t.Errorf("clampRow(%d, %d, %d) = %d, want %d", tt.cur, tt.delta, tt.count, got, tt.want)
			}
		})
	}
}

// A shrinking result set (table switch, filter applied) must not leave the
// cursor pointing past the end.
func TestClampRowStaysInRangeAfterShrink(t *testing.T) {
	for _, newCount := range []int{0, 1, 2, 5} {
		if got := clampRow(9, 0, newCount); got >= newCount && newCount > 0 {
			t.Errorf("clampRow(9, 0, %d) = %d, out of range", newCount, got)
		}
	}
}

func TestClampCol(t *testing.T) {
	tests := []struct {
		name  string
		cur   int
		delta int
		ncols int
		want  int
	}{
		{"right from none enters first column", -1, 1, 4, 0},
		{"right advances", 1, 1, 4, 2},
		{"left retreats", 1, -1, 4, 0},
		{"right clamps at last column", 3, 1, 4, 3},
		{"left clamps at first column", 0, -1, 4, 0},
		{"large delta clamps to last", 0, 999, 4, 3},
		{"no columns yields no cursor", 0, 1, 0, -1},
		{"single column", 0, 1, 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := clampCol(tt.cur, tt.delta, tt.ncols); got != tt.want {
				t.Errorf("clampCol(%d, %d, %d) = %d, want %d", tt.cur, tt.delta, tt.ncols, got, tt.want)
			}
		})
	}
}

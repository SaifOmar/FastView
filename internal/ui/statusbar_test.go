package ui

import (
	"testing"
	"time"
)

func TestTruncateMiddle(t *testing.T) {
	tests := []struct {
		in   string
		max  int
		want string
	}{
		{"short", 10, "short"},
		{"exactly-10", 10, "exactly-10"},
		{"a-very-long-database-name.db", 10, "a-ver…e.db"},
		{"truncate-me", 1, "…"},
		{"anything", 0, "anything"}, // max<=0 → unchanged
	}
	for _, tt := range tests {
		got := TruncateMiddle(tt.in, tt.max)
		if got != tt.want {
			t.Errorf("TruncateMiddle(%q, %d) = %q, want %q", tt.in, tt.max, got, tt.want)
		}
	}
}

func TestMessageAlpha(t *testing.T) {
	s := NewStatusbar()
	t0 := time.Now()

	if a := s.messageAlpha(t0); a != 0 {
		t.Errorf("no message: alpha = %v, want 0", a)
	}
	s.ShowMessage(time.Now(), "export done", false)

	cases := []struct {
		age  time.Duration
		want float64
	}{
		{0, 1},
		{5 * time.Second, 1},
		{6 * time.Second, 1},
		{6*time.Second + 75*time.Millisecond, 0.5},
		{6*time.Second + 150*time.Millisecond, 0},
		{10 * time.Second, 0},
	}
	for _, c := range cases {
		if got := s.messageAlpha(t0.Add(c.age)); absDiff(got, c.want) > 0.01 {
			t.Errorf("alpha at age %v = %v, want %v", c.age, got, c.want)
		}
	}
}

func absDiff(a, b float64) float64 {
	if a < b {
		return b - a
	}
	return a - b
}

func TestApplyAlpha(t *testing.T) {
	base := colorNRGBA{R: 1, G: 2, B: 3, A: 200}
	tests := []struct {
		f    float64
		want uint8
	}{
		{1, 200},
		{0.5, 100},
		{0, 0},
		{-1, 0},  // clamped
		{2, 200}, // clamped
	}
	for _, c := range tests {
		got := applyAlpha(base, c.f)
		if got.A != c.want || got.R != base.R {
			t.Errorf("applyAlpha(f=%v) = %+v, want A=%d R=1", c.f, got, c.want)
		}
	}
}

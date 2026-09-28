// Statusbar per .docs/ui.md §4.4: connection pill (left), transient messages
// with 6s auto-fade (center), last-fetch duration + row range (right).
// Single line only — long text is middle-ellipsized, never wrapped.
package ui

import (
	"image"
	"strconv"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"fastview/internal/ui/theme"
)

const (
	messageHold    = 6 * time.Second        // full visibility before fading (ui.md §4.4)
	messageFade    = 150 * time.Millisecond // fade duration cap (ui.md §6)
	pillMaxChars   = 28
	centerMaxChars = 64
	rightMaxChars  = 32
)

// StatusbarProps carries per-frame state from the app shell.
type StatusbarProps struct {
	Connected  bool
	Datasource string // pill label, e.g. "chinook.db"
	FetchMS    int64  // last page fetch duration; <0 = unknown
	RowRange   string // "501–1000" or "12,345 rows"; "" = hide range part
}

// Statusbar holds transient message state across frames.
type Statusbar struct {
	msg      string
	msgAt    time.Time
	msgIsErr bool
}

func NewStatusbar() *Statusbar { return &Statusbar{} }

// ShowMessage queues a center-slot message; isErr switches to Error color.
// Call from the UI goroutine only.
//
// now is the frame clock, passed in rather than read from time.Now: the fade is
// driven by the same clock as the rest of the app, so the same frames always
// render the same pixels. Reading the wall clock here made the notice's opacity
// depend on how fast the machine happened to be.
func (s *Statusbar) ShowMessage(now time.Time, msg string, isErr bool) {
	s.msg, s.msgAt, s.msgIsErr = msg, now, isErr
}

// ClearMessage empties the transient slot immediately, skipping the hold and
// fade. The write path uses it when a "saving…" notice is superseded, so a
// stale progress message cannot linger over the result.
func (s *Statusbar) ClearMessage() { s.msg = "" }

// MessageIsSuccess reports whether the current message is a non-error notice.
// The headless tests use it to tell "the write worked" from "the write was
// refused", which Message's text alone does not say reliably.
func (s *Statusbar) MessageIsSuccess() bool { return s.msg != "" && !s.msgIsErr }

// Message is the text currently shown, for the headless end-to-end tests. An
// action that refuses to do something always says why on the status bar, so this
// is how a test tells "the button did nothing" apart from "the button worked and
// reported a reason".
func (s *Statusbar) Message() string { return s.msg }

// messageAlpha returns the current opacity of the transient message:
// 1 while held, then linear fade to 0 over messageFade (ui.md §6).
func (s *Statusbar) messageAlpha(now time.Time) float64 {
	if s.msg == "" {
		return 0
	}
	age := now.Sub(s.msgAt)
	switch {
	case age <= messageHold:
		return 1
	case age >= messageHold+messageFade:
		return 0
	default:
		return 1 - float64(age-messageHold)/float64(messageFade)
	}
}

func (s *Statusbar) Layout(gtx layout.Context, mt *material.Theme, p StatusbarProps) layout.Dimensions {
	h := gtx.Dp(theme.StatusbarH)
	gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h))
	stack := clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, h)}.Push(gtx.Ops)
	paintRect(gtx, image.Pt(gtx.Constraints.Max.X, h), theme.Surface)

	// 1px hairline on top edge separates the bar from the grid above.
	line := clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, 1)}.Push(gtx.Ops)
	paint.ColorOp{Color: theme.Border}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	line.Pop()

	layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.pill(gtx, mt, p, h)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return s.center(gtx, mt, h)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.right(gtx, mt, p, h)
		}),
	)
	stack.Pop()
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
}

func (s *Statusbar) pill(gtx layout.Context, mt *material.Theme, p StatusbarProps, h int) layout.Dimensions {
	pad := gtx.Dp(unit.Dp(8))
	dot := gtx.Dp(unit.Dp(8))
	gap := gtx.Dp(unit.Dp(4))

	dotStack := op.Offset(image.Pt(pad, (h-dot)/2)).Push(gtx.Ops)
	dotColor := theme.Error
	if p.Connected {
		dotColor = theme.Ok
	}
	// Round status dot, not a square.
	dotPath := clip.Ellipse{Max: image.Point{X: dot, Y: dot}}.Op(gtx.Ops)
	paint.FillShape(gtx.Ops, dotColor, dotPath)
	dotStack.Pop()

	op.Offset(image.Pt(pad+dot+gap, 0)).Add(gtx.Ops)
	w := min(gtx.Constraints.Max.X-(pad*2+dot+gap), gtx.Dp(unit.Dp(220)))
	if w < 20 {
		w = 20
	}
	drawClippedLabel(gtx, mt, labelOpts{
		txt:  TruncateMiddle(p.Datasource, pillMaxChars),
		face: font.Font{}, size: theme.SizeCaption,
		color: theme.TextDim, w: w, h: h,
	})
	return layout.Dimensions{Size: image.Pt(pad+dot+gap+w, h)}
}

func (s *Statusbar) center(gtx layout.Context, mt *material.Theme, h int) layout.Dimensions {
	// gtx.Now, not time.Now(): the whole app runs on the frame clock, and a
	// second clock here made the fade depend on wall time rather than frames.
	// That is untestable — the same frames render differently under a slow
	// machine — and it also means the fade does not pause when the app does.
	alpha := s.messageAlpha(gtx.Now)
	if alpha == 0 || s.msg == "" {
		return layout.Dimensions{}
	}
	color := theme.TextDim
	if s.msgIsErr {
		color = theme.Error // transient error text in Error color (ui.md §5)
	}
	const lead = 8 // breathing room after the connection pill
	op.Offset(image.Pt(lead, 0)).Add(gtx.Ops)
	w := gtx.Constraints.Max.X - lead
	drawClippedLabel(gtx, mt, labelOpts{
		txt:  TruncateMiddle(s.msg, centerMaxChars),
		face: font.Font{}, size: theme.SizeCaption,
		color: applyAlpha(color, alpha), w: w, h: h,
	})
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
}

func (s *Statusbar) right(gtx layout.Context, mt *material.Theme, p StatusbarProps, h int) layout.Dimensions {
	txt := ""
	if p.FetchMS >= 0 {
		txt += strconv.FormatInt(p.FetchMS, 10) + " ms"
	}
	if p.RowRange != "" {
		if txt != "" {
			txt += " · "
		}
		txt += p.RowRange
	}
	if txt == "" {
		return layout.Dimensions{}
	}
	pad := gtx.Dp(unit.Dp(8))
	w := min(gtx.Dp(unit.Dp(160)), gtx.Constraints.Max.X/3)
	opts := labelOpts{
		txt:  TruncateMiddle(txt, rightMaxChars),
		face: font.Font{}, size: theme.SizeCaption,
		color: theme.TextFaint, w: w, h: h,
	}
	mw := measureLabel(gtx, mt, opts)
	// Right-flush against the window edge, not left-aligned in its slot.
	stack := op.Offset(image.Pt(gtx.Constraints.Max.X-pad-mw, 0)).Push(gtx.Ops)
	opts.w = mw
	drawClippedLabel(gtx, mt, opts)
	stack.Pop()
	return layout.Dimensions{Size: image.Pt(mw+pad, h)}
}

// TruncateMiddle shortens s to at most max runes by keeping both ends and
// inserting an ellipsis in the middle (ui.md §4.4).
func TruncateMiddle(s string, max int) string {
	r := []rune(s)
	if max <= 0 || len(r) <= max {
		return s
	}
	const ell = "…"
	keep := max - len([]rune(ell))
	if keep < 2 {
		return ell
	}
	head := keep - keep/2
	tail := keep / 2
	return string(r[:head]) + ell + string(r[len(r)-tail:])
}

// applyAlpha scales a color's alpha channel by f (clamped 0..1).
func applyAlpha(c colorNRGBA, f float64) colorNRGBA {
	if f < 0 {
		f = 0
	} else if f > 1 {
		f = 1
	}
	c.A = uint8(float64(c.A) * f)
	return c
}

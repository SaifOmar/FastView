// State components per .docs/ui.md §5: every surface implements Loading,
// Empty and Error. These are the shared building blocks.
package ui

import (
	"image"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"fastview/internal/ui/theme"
)

// EmptyHint renders centered TextDim text, e.g. "No rows" or
// "Open a database… (Ctrl+O)".
func EmptyHint(gtx layout.Context, mt *material.Theme, text string) layout.Dimensions {
	return centerLabel(gtx, mt, labelOpts{
		txt: text, face: font.Font{}, size: theme.SizeBody, color: theme.TextDim,
		w: gtx.Constraints.Max.X, h: gtx.Constraints.Max.Y,
	})
}

// LoadingChip is the small "Loading…" overlay chip (Caption on SurfaceHi).
func LoadingChip(gtx layout.Context, mt *material.Theme) layout.Dimensions {
	const pad = 8
	w := gtx.Dp(unit.Dp(72)) + gtx.Dp(unit.Dp(2*pad))
	h := gtx.Dp(theme.SidebarItemH)
	stack := clip.UniformRRect(image.Rectangle{Max: image.Pt(w, h)}, gtx.Dp(theme.Radius)).Push(gtx.Ops)
	paintRect(gtx, image.Pt(w, h), theme.SurfaceHi)
	op.Offset(image.Pt(pad, 0)).Add(gtx.Ops)
	drawClippedLabel(gtx, mt, labelOpts{
		txt: "Loading…", face: font.Font{}, size: theme.SizeCaption,
		color: theme.TextDim, w: w - pad, h: h,
	})
	stack.Pop()
	return layout.Dimensions{Size: image.Pt(w, h)}
}

// OverlayTopRight lays out main content, then draws overlay at its top-right
// corner with an 8dp inset (grid loading state, ui.md §4.1).
func OverlayTopRight(gtx layout.Context, main func(layout.Context) layout.Dimensions, overlay func(layout.Context) layout.Dimensions) layout.Dimensions {
	dims := main(gtx)
	macro := op.Record(gtx.Ops)
	od := overlay(gtx)
	call := macro.Stop()
	inset := gtx.Dp(unit.Dp(8))
	op.Offset(image.Pt(dims.Size.X-od.Size.X-inset, inset)).Add(gtx.Ops)
	call.Add(gtx.Ops)
	return dims
}

// ErrorPanel is the full-surface centered panel: message + Retry button
// (grid error state, ui.md §5).
type ErrorPanel struct {
	retry widget.Clickable

	msg          string
	onRetry      func()
	retryHovered bool // test-only: pointer is over the Retry button
}

func NewErrorPanel() *ErrorPanel { return &ErrorPanel{} }

// Update sets message and callback; call each frame or on state change.
// RetryHovered reports whether the pointer is over the Retry button. Exported
// for the headless end-to-end tests, which click it by name for the same reason
// the editor bar and dialog report their hovered button: the card is laid out
// from tokens, so a hardcoded pixel would break on any spacing change.
func (e *ErrorPanel) RetryHovered() bool { return e.retryHovered }

func (e *ErrorPanel) Update(msg string, onRetry func()) {
	e.retryHovered = false
	e.msg, e.onRetry = msg, onRetry
}

func (e *ErrorPanel) Layout(gtx layout.Context, mt *material.Theme) layout.Dimensions {
	if e.msg == "" {
		return layout.Dimensions{}
	}
	w := min(gtx.Constraints.Max.X-gtx.Dp(unit.Dp(48)), gtx.Dp(unit.Dp(420)))
	h := gtx.Dp(unit.Dp(120))

	center := op.Offset(image.Pt((gtx.Constraints.Max.X-w)/2, max((gtx.Constraints.Max.Y-h)/2, 0))).Push(gtx.Ops)

	stack := clip.UniformRRect(image.Rectangle{Max: image.Pt(w, h)}, gtx.Dp(theme.Radius)).Push(gtx.Ops)
	paintRect(gtx, image.Pt(w, h), theme.Surface)
	stack.Pop()
	strokeRRect(gtx, w, h, gtx.Dp(theme.Radius), theme.Border)

	// Message inset from the panel edges; never flush against the corner.
	const pad = 16
	msg := op.Offset(image.Pt(pad, pad)).Push(gtx.Ops)
	drawClippedLabel(gtx, mt, labelOpts{
		txt:  TruncateMiddle(e.msg, 80),
		face: font.Font{}, size: theme.SizeBody,
		color: theme.Error, w: w - 2*pad, h: h / 2,
	})
	msg.Pop()

	btnW, btnH := gtx.Dp(unit.Dp(96)), gtx.Dp(theme.SidebarItemH)
	// Update before Layout. widget.Clickable.Layout drains the pending click
	// itself, so a Layout-then-Update pair always reports no click and the button
	// is inert — the same order bug this package's other buttons document. The
	// failure mode was the worst kind: an error panel whose only way out did
	// nothing, with no test clicking it.
	e.retryHovered = false
	_, clicked := e.retry.Update(gtx)
	btnOff := op.Offset(image.Pt((w-btnW)/2, h-btnH-pad)).Push(gtx.Ops)
	e.retry.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		bg := theme.SurfaceHi
		if e.retry.Hovered() {
			bg = theme.Border
			e.retryHovered = true
		}
		stack := clip.UniformRRect(image.Rectangle{Max: image.Pt(btnW, btnH)}, gtx.Dp(theme.Radius)).Push(gtx.Ops)
		paintRect(gtx, image.Pt(btnW, btnH), bg)
		stack.Pop()
		drawCenteredLabel(gtx, mt, labelOpts{
			txt: "Retry", face: font.Font{}, size: theme.SizeBody,
			color: theme.Text, w: btnW, h: btnH,
		})
		return layout.Dimensions{Size: image.Pt(btnW, btnH)}
	})
	btnOff.Pop()

	if clicked && e.onRetry != nil {
		e.onRetry()
	}
	center.Pop()

	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Max.Y)}
}

// InlineGroupError is the sidebar group-level inline error with a retry link
// (ui.md §5 sidebar row).
type InlineGroupError struct {
	tag widget.Clickable

	msg     string
	OnRetry func()
}

func (g *InlineGroupError) Update(msg string, onRetry func()) {
	g.msg, g.OnRetry = msg, onRetry
}

func (g *InlineGroupError) Layout(gtx layout.Context, mt *material.Theme) layout.Dimensions {
	if g.msg == "" {
		return layout.Dimensions{}
	}
	h := gtx.Dp(theme.SidebarItemH)
	gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h))
	g.tag.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		msgOpts := labelOpts{
			txt:  TruncateMiddle(g.msg+" — ", 40),
			face: font.Font{}, size: theme.SizeCaption,
			color: theme.TextFaint, w: gtx.Constraints.Max.X, h: h,
		}
		mw := measureLabel(gtx, mt, msgOpts)
		msgOpts.w = mw
		drawClippedLabel(gtx, mt, msgOpts)
		// "retry" reads as a link → Accent (token table: Accent = links).
		drawClippedLabel(gtx, mt, labelOpts{
			txt: "retry", face: font.Font{}, size: theme.SizeCaption,
			color: theme.Accent, w: gtx.Constraints.Max.X - mw, h: h,
		})
		return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
	})
	if _, clicked := g.tag.Update(gtx); clicked && g.OnRetry != nil {
		g.OnRetry()
	}
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
}

// CenteredLabel draws a single-line label centered both axes in (w, h).
// Used by toolbar buttons and other flat chrome.
func CenteredLabel(gtx layout.Context, mt *material.Theme, txt string, h int, col colorNRGBA) layout.Dimensions {
	w := gtx.Constraints.Max.X
	o := labelOpts{
		txt: txt, face: font.Font{}, size: theme.SizeBody,
		color: col, w: w, h: h,
	}
	// Contain drawClippedLabel's x-advance; callers re-layout from their own
	// transform on the next frame and must not see the pen move.
	tr := op.Offset(image.Pt(0, 0)).Push(gtx.Ops)
	drawCenteredLabel(gtx, mt, o)
	tr.Pop()
	return layout.Dimensions{Size: image.Pt(w, h)}
}

func centerLabel(gtx layout.Context, mt *material.Theme, o labelOpts) layout.Dimensions {
	x := (gtx.Constraints.Max.X - o.w) / 2
	if x < 0 {
		x = 0
	}
	y := (gtx.Constraints.Max.Y - o.h) / 3 // slightly above optical center
	stack := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
	drawClippedLabel(gtx, mt, o)
	stack.Pop()
	return layout.Dimensions{Size: gtx.Constraints.Min}
}

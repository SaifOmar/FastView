// ConfirmPanel is a modal confirmation dialog (P5-C1). The delete path needs
// one: a destructive key on a connection that is now writable must never be
// one keystroke away from firing.
//
// Modelled on ErrorPanel's centered card, but genuinely modal — the shell
// routes all keys here while it is open, so the grid cannot re-trigger the
// action that opened the dialog. The scrim dims the content behind it, which is
// the visual signal that input is captured rather than merely suggested.
package ui

import (
	"image"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"fastview/internal/ui/theme"
)

// ConfirmPanelProps describes one confirmation request.
type ConfirmPanelProps struct {
	Title   string
	Message string
	// ConfirmLabel and CancelLabel default to "Delete" and "Cancel" when empty.
	ConfirmLabel string
	CancelLabel  string
	// Destructive tints the confirm button with theme.Error, for actions that
	// cannot be undone. False for merely consequential ones.
	Destructive bool
	// OnConfirm and OnCancel run on the click that dismissed the panel.
	OnConfirm func()
	OnCancel  func()
}

// ConfirmPanel is a modal confirm/cancel dialog. One instance per app; the
// shell shows and hides it.
type ConfirmPanel struct {
	confirm widget.Clickable
	cancel  widget.Clickable

	confirmHover bool
	cancelHover  bool

	// hoverBtn is "confirm", "cancel" or "" — the button under the pointer this
	// frame. Read by HoveredButton, which exists for the headless end-to-end
	// tests so they can aim at a button by name.
	hoverBtn string

	// focusConfirm is which button Enter/Space acts on. It starts on cancel:
	// a destructive action should not be the default the user can fire by
	// reflex.
	focusConfirm bool

	props ConfirmPanelProps
	shown bool
}

func NewConfirmPanel() *ConfirmPanel { return &ConfirmPanel{} }

// Show opens the dialog with a request. focusCancel is the safe default.
func (c *ConfirmPanel) Show(p ConfirmPanelProps) {
	c.props = p
	c.shown = true
	c.focusConfirm = false
}

// Hide closes the dialog without firing either callback.
func (c *ConfirmPanel) Hide() { c.shown = false }

// Open reports whether the dialog is currently up. The shell consults this to
// decide whether keys belong to the grid or to the dialog.
func (c *ConfirmPanel) Open() bool { return c.shown }

// HoveredButton names the dialog button the pointer is over, or "". Exported for
// the headless end-to-end tests, which need to click Confirm and Cancel by name:
// the pair is laid out from the card's right edge with token-derived offsets, so
// a hardcoded pixel would break on any spacing change, and hover is free of side
// effects, so scanning for it is safe.
func (c *ConfirmPanel) HoveredButton() string { return c.hoverBtn }

// FocusConfirm reports which button Enter currently activates.
func (c *ConfirmPanel) FocusConfirm() bool { return c.focusConfirm }

// HandleKeys routes Enter, Escape and Tab while the dialog is open. It returns
// true when it consumed the frame's keys, so the caller can skip its own
// handling — otherwise the Delete key that opened the dialog would also reach
// the grid and re-fire it.
func (c *ConfirmPanel) HandleKeys(gtx layout.Context) bool {
	if !c.shown {
		return false
	}
	consumed := false
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameReturn})
		if !ok {
			break
		}
		if e, isKey := ev.(key.Event); isKey && e.State == key.Press {
			consumed = true
			c.activate(gtx)
		}
	}
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
		if !ok {
			break
		}
		if e, isKey := ev.(key.Event); isKey && e.State == key.Press {
			consumed = true
			c.dismiss(gtx, false)
		}
	}
	// Tab and Shift+Tab move between the two buttons rather than cycling zones.
	//
	// One filter with Shift optional, then toggle. As two filters it was worse
	// than merely redundant: a plain Tab matched both, so the second pass won and
	// focus landed on Confirm — the destructive button — from a single Tab. The
	// old assignment `focusConfirm = back` had the same effect, pointing
	// Shift+Tab at Confirm and plain Tab at Cancel, which is backwards for a
	// dialog that starts on Cancel precisely so a reflexive keypress is safe.
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameTab, Optional: key.ModShift})
		if !ok {
			break
		}
		if e, isKey := ev.(key.Event); isKey && e.State == key.Press {
			consumed = true
			c.focusConfirm = !c.focusConfirm
		}
	}
	return consumed
}

// activate runs the focused action.
func (c *ConfirmPanel) activate(gtx layout.Context) {
	if c.focusConfirm {
		c.dismiss(gtx, true)
	} else {
		c.dismiss(gtx, false)
	}
}

// dismiss closes the dialog and fires exactly one callback.
func (c *ConfirmPanel) dismiss(gtx layout.Context, confirmed bool) {
	confirm, cancel := c.props.OnConfirm, c.props.OnCancel
	c.shown = false
	gtx.Execute(key.FocusCmd{Tag: nil}) // the dialog owned focus; give it back
	if confirmed {
		if confirm != nil {
			confirm()
		}
		return
	}
	if cancel != nil {
		cancel()
	}
}

// Layout draws the scrim and the card. It must be called from the shell after
// the body so it paints on top, and it returns the full surface size.
func (c *ConfirmPanel) Layout(gtx layout.Context, mt *material.Theme) layout.Dimensions {
	if !c.shown {
		return layout.Dimensions{}
	}
	p := c.props

	// Scrim first, at low alpha so the content behind stays legible enough to
	// recognise but clearly inactive.
	scrim := applyAlpha(theme.Bg, 0.72)
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	paintRect(gtx, gtx.Constraints.Max, scrim)

	w := min(gtx.Constraints.Max.X-gtx.Dp(unit.Dp(48)), gtx.Dp(unit.Dp(420)))
	cardH := gtx.Dp(unit.Dp(150))
	center := op.Offset(image.Pt((gtx.Constraints.Max.X-w)/2, max((gtx.Constraints.Max.Y-cardH)/2, 0))).Push(gtx.Ops)
	defer center.Pop()

	radius := gtx.Dp(theme.Radius)
	card := clip.UniformRRect(image.Rectangle{Max: image.Pt(w, cardH)}, radius).Push(gtx.Ops)
	paintRect(gtx, image.Pt(w, cardH), theme.Surface)
	card.Pop()
	strokeRRect(gtx, w, cardH, radius, theme.Border)

	const pad = 16
	msgW := w - 2*pad
	drawClippedLabel(gtx, mt, labelOpts{
		txt: p.Title, face: font.Font{Weight: font.SemiBold}, size: theme.SizeBody,
		color: theme.Text, w: msgW, h: gtx.Dp(unit.Dp(20)),
	})
	body := op.Offset(image.Pt(0, gtx.Dp(unit.Dp(24)))).Push(gtx.Ops)
	drawClippedLabel(gtx, mt, labelOpts{
		txt: TruncateMiddle(p.Message, 120), face: font.Font{}, size: theme.SizeBody,
		color: theme.TextDim, w: msgW, h: gtx.Dp(unit.Dp(48)),
	})
	body.Pop()

	confirmLabel, cancelLabel := p.ConfirmLabel, p.CancelLabel
	if confirmLabel == "" {
		confirmLabel = "Delete"
	}
	if cancelLabel == "" {
		cancelLabel = "Cancel"
	}

	btnW := gtx.Dp(unit.Dp(96))
	btnH := gtx.Dp(theme.SidebarItemH)
	// Cancel sits left, confirm right: the safe option is the one under the
	// reading-order start of the pair.
	rowY := cardH - btnH - pad
	c.hoverBtn = "" // reset per frame, so a pointer that left reports no button
	cancelOff := op.Offset(image.Pt(w-2*pad-2*btnW-gtx.Dp(theme.Sp8), rowY)).Push(gtx.Ops)
	cancelClicked := c.button(gtx, mt, &c.cancel, cancelLabel, btnW, btnH, !c.focusConfirm, false)
	if c.cancel.Hovered() {
		c.hoverBtn = "cancel"
	}
	cancelOff.Pop()
	if cancelClicked {
		c.dismiss(gtx, false)
		return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Max.Y)}
	}

	confirmOff := op.Offset(image.Pt(w-pad-btnW, rowY)).Push(gtx.Ops)
	confirmClicked := c.button(gtx, mt, &c.confirm, confirmLabel, btnW, btnH, c.focusConfirm, p.Destructive)
	if c.confirm.Hovered() {
		c.hoverBtn = "confirm"
	}
	confirmOff.Pop()
	if confirmClicked {
		c.dismiss(gtx, true)
	}

	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Max.Y)}
}

// button paints one dialog button and reports whether it was clicked.
//
// The order is Update-then-Layout, and both halves are load-bearing:
//
//   - Update is what consumes the click, so it must come first.
//   - Layout is what registers the hit area (event.Op). Clickable.update
//     synthesizes a click from gesture.Click events, which only reach a
//     registered area — so painting by hand and calling Clicked afterwards draws
//     the button correctly and never fires. That is why Delete and Cancel looked
//     right and did nothing.
//   - Layout calls update internally, so a Update *after* it finds the event
//     already consumed. Calling the pair the other way round is the same bug.
func (c *ConfirmPanel) button(gtx layout.Context, mt *material.Theme, click *widget.Clickable, label string, w, h int, focused, destructive bool) bool {
	gtx.Constraints = layout.Exact(image.Pt(w, h))
	_, clicked := click.Update(gtx)

	bg := theme.SurfaceHi
	fg := theme.Text
	switch {
	case destructive:
		bg, fg = theme.Error, theme.Text
		if click.Hovered() {
			bg = theme.Accent
			fg = theme.Bg
		}
	case click.Hovered():
		bg = theme.Border
	}
	if click.Pressed() {
		bg = theme.Border
	}

	click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		stack := clip.UniformRRect(image.Rectangle{Max: image.Pt(w, h)}, gtx.Dp(theme.Radius)).Push(gtx.Ops)
		paintRect(gtx, image.Pt(w, h), bg)
		stack.Pop()
		if focused {
			FocusRingRRect(gtx, w, h, gtx.Dp(theme.Radius), theme.Accent)
		}
		drawCenteredLabel(gtx, mt, labelOpts{
			txt: label, face: font.Font{}, size: theme.SizeBody,
			color: fg, w: w, h: h,
		})
		return layout.Dimensions{Size: image.Pt(w, h)}
	})
	return clicked
}

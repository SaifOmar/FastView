// ContextMenu is a right-click popup menu (P5-C3 mouse-first). Gio has no menu
// widget, so this is built from the same primitives as the rest of the app: a
// card, a scrim to catch the click that dismisses it, and a row of clickables.
//
// It is drawn last by the shell, over everything, and while it is open the
// shell routes keys to it — the same all-input contract ConfirmPanel uses, so a
// right-click cannot leave a menu stranded with no way out.
package ui

import (
	"image"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"fastview/internal/ui/theme"
)

// maxMenuW caps the card's width, and maxMenuText is the measurement ceiling for
// a single label. A context menu is a compact popup: one long item name must not
// stretch it into a full-width bar, the way a naive max-over-labels does.
const (
	maxMenuW    = unit.Dp(260)
	maxMenuText = unit.Dp(220)
)

// MenuItem is one row of a ContextMenu.
type MenuItem struct {
	Label string
	// Disabled greys the row and makes it unclickable. Used to show an action
	// that exists but cannot apply right now (insert into a read-only table),
	// rather than hiding it — a vanishing item is a worse answer than a
	// greyed one, because the user cannot tell it was ever possible.
	Disabled bool
	// Danger marks a destructive action, so the label is Error-coloured.
	Danger bool
	// Shortcut is shown right-aligned as a hint. Keyboard bindings are
	// secondary here, so this is a reminder, not the primary affordance.
	Shortcut string
	OnSelect func()
}

// ContextMenu is a popup menu. One instance per app; the shell opens and closes
// it.
type ContextMenu struct {
	items []MenuItem
	click []widget.Clickable
	hover int

	open     bool
	scrimTag struct{} // input target for the dismissal scrim (see ScrimTag)

	// Pending is the index of the clicked row, reported to the shell for the
	// next layout pass. The menu does NOT call OnSelect itself: a click lands
	// during Layout, where the shell's clipboard and editor calls have no
	// layout.Context to work with. Reporting the index and letting the shell
	// dispatch keeps that dependency in one place — the same arrangement the
	// grid uses for PendingEdit.
	Pending      int
	PendingValid bool
	// at is the window-space position of the menu's top-left corner.
	at   image.Point
	size image.Point
}

func NewContextMenu() *ContextMenu { return &ContextMenu{hover: -1} }

// Open shows the menu with its top-left at p, in window coordinates. It flips
// the position when the menu would fall off the right or bottom edge, so a
// right-click near the edge still shows the whole menu.
func (c *ContextMenu) Open(items []MenuItem, p image.Point) {
	c.items = items
	c.open = len(items) > 0
	c.hover = -1
	c.Pending, c.PendingValid = 0, false
	c.at = p
	// Lazily sized to the longest label; the real size is fixed in Layout and
	// this is only used for the edge-flip estimate.
	w := 0
	for _, it := range items {
		w = max(w, len(it.Label)+len(it.Shortcut)+4)
	}
	c.size = image.Pt(w*8+40, len(items)*28+8)
}

// Close dismisses without firing anything.
func (c *ContextMenu) Close() {
	c.open = false
	c.hover = -1
}

// TakePending returns the clicked item's index and clears it, so exactly one
// click produces exactly one action.
func (c *ContextMenu) TakePending() (int, bool) {
	i, ok := c.Pending, c.PendingValid
	c.Pending, c.PendingValid = 0, false
	return i, ok
}

// IsOpen reports whether the menu is showing. Named to read well at the call
// site, which reads this once per frame.
func (c *ContextMenu) IsOpen() bool { return c.open }

// HandleDismiss consumes a press outside the menu and closes it, returning true
// when one was received.
//
// The caller must pass a tag that was registered with event.Op for the scrim.
// It must NOT be a PassOp: Gio delivers a pointer event to the topmost interested
// area, so a pass-through click would fall through to the grid and start a cell
// edit underneath the menu that is closing.
func (c *ContextMenu) HandleDismiss(gtx layout.Context, tag event.Tag) bool {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press})
		if !ok {
			break
		}
		if e, isPointer := ev.(pointer.Event); isPointer && e.Kind == pointer.Press {
			c.Close()
			return true
		}
	}
	return false
}

// ScrimTag is the input tag the shell registers for the dismissal scrim, so the
// tag identity stays in one place.
func (c *ContextMenu) ScrimTag() event.Tag { return &c.scrimTag }

// Layout draws the menu over the current surface. It returns the full surface
// size so the shell can keep its own dimensions unchanged.
func (c *ContextMenu) Layout(gtx layout.Context, mt *material.Theme) layout.Dimensions {
	if !c.open {
		return layout.Dimensions{}
	}
	full := gtx.Constraints.Max

	// Scrim: a catch-all behind the card, so the menu reads as floating rather
	// than painted onto the grid. Lighter than the confirm dialog's, since a
	// context menu is a transient gesture and not a decision point.
	//
	// It is also the dismissal target: clicking anywhere outside the card closes
	// the menu. Without it a right-click could only be dismissed by Escape or by
	// choosing an item, which is why it used to look stuck. It must NOT be a
	// PassOp — Gio hands a pointer event to the topmost interested area, so a
	// pass-through click would reach the grid and open a cell editor underneath.
	event.Op(gtx.Ops, &c.scrimTag)
	defer clip.Rect{Max: full}.Push(gtx.Ops).Pop()
	paintRect(gtx, full, applyAlpha(theme.Bg, 0.35))

	// Size to the widest actual content, then keep the card inside the window.
	//
	// A context menu is a compact popup, so the width is driven by the real
	// measurements of this item set and nothing else: no stretch, and a cap so
	// one long label cannot make a full-width bar out of the card.
	rowH := gtx.Dp(unit.Dp(26))
	padX := gtx.Dp(theme.Sp12)
	gapX := gtx.Dp(theme.Sp16)
	h := gtx.Dp(theme.Sp4)
	textW := gtx.Dp(maxMenuText)
	labels := make([]labelOpts, len(c.items))
	widestLabel, widestShortcut := 0, 0
	for i, it := range c.items {
		opts := labelOpts{
			txt: it.Label, face: font.Font{}, size: theme.SizeBody,
			color: theme.Text, w: textW, h: rowH,
		}
		if it.Disabled {
			opts.color = theme.TextFaint
		} else if it.Danger {
			opts.color = theme.Error
		}
		labels[i] = opts
		widestLabel = max(widestLabel, measureLabel(gtx, mt, opts))
		if it.Shortcut != "" {
			widestShortcut = max(widestShortcut, measureLabel(gtx, mt, labelOpts{
				txt: it.Shortcut, face: font.Font{}, size: theme.SizeCaption,
				w: textW, h: rowH,
			}))
		}
	}
	w := min(widestLabel+padX*2, gtx.Dp(maxMenuW))
	if widestShortcut > 0 && w+widestShortcut+gapX <= gtx.Dp(maxMenuW) {
		w += widestShortcut + gapX // shortcut column, right-aligned
	}
	h += rowH * len(c.items)

	at := c.at
	if at.X+w > full.X {
		at.X = max(full.X-w-gtx.Dp(theme.Sp4), 0)
	}
	if at.Y+h > full.Y {
		at.Y = max(full.Y-h-gtx.Dp(theme.Sp4), 0)
	}

	card := op.Offset(at).Push(gtx.Ops)
	radius := gtx.Dp(theme.Radius)
	stack := clip.UniformRRect(image.Rectangle{Max: image.Pt(w, h)}, radius).Push(gtx.Ops)
	paintRect(gtx, image.Pt(w, h), theme.Surface)
	stack.Pop()
	strokeRRect(gtx, w, h, radius, theme.Border)

	// Grow the clickable slice as items are rebuilt each frame.
	if len(c.click) < len(c.items) {
		c.click = append(c.click, make([]widget.Clickable, len(c.items)-len(c.click))...)
	}

	for i, it := range c.items {
		if it.Disabled {
			continue // inert: no hit area is registered, so it cannot be clicked
		}
		row := op.Offset(image.Pt(0, gtx.Dp(theme.Sp4)+rowH*i)).Push(gtx.Ops)

		// Update first, then Layout for the painting — see ConfirmPanel.button
		// for why the order is load-bearing. Layout registers the hit area;
		// Update is what consumes the click. Doing it the other way round means
		// the item draws correctly and never fires.
		gtx.Constraints = layout.Exact(image.Pt(w, rowH))
		_, clicked := c.click[i].Update(gtx)

		bg := colorTransparent
		switch {
		case c.click[i].Pressed():
			bg = theme.Border
		case c.hover == i:
			bg = theme.SurfaceHi
		}
		c.click[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if bg != colorTransparent {
				paintRect(gtx, image.Pt(w, rowH), bg)
			}
			inner := op.Offset(image.Pt(padX, 0)).Push(gtx.Ops)
			drawClippedLabel(gtx, mt, labels[i])
			inner.Pop()
			if it.Shortcut != "" {
				shortcutW := measureLabel(gtx, mt, labelOpts{
					txt: it.Shortcut, face: font.Font{}, size: theme.SizeCaption,
					w: textW, h: rowH,
				})
				sc := op.Offset(image.Pt(w-padX-shortcutW, 0)).Push(gtx.Ops)
				drawClippedLabel(gtx, mt, labelOpts{
					txt: it.Shortcut, face: font.Font{}, size: theme.SizeCaption,
					color: theme.TextFaint, w: shortcutW, h: rowH,
				})
				sc.Pop()
			}
			return layout.Dimensions{Size: image.Pt(w, rowH)}
		})
		row.Pop()

		// The click is reported, not dispatched: the shell runs it after layout,
		// where its clipboard and editor calls have a layout.Context.
		if clicked {
			c.Pending, c.PendingValid = i, true
			c.open = false
		}
	}
	card.Pop()

	return layout.Dimensions{Size: full}
}

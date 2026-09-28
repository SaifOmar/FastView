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

	// rowH and padTop are the card's row metrics, recorded alongside cardBox.
	rowH, padTop int
	// cardBox is the card's rectangle in window coordinates, recorded each frame.
	// HandleDismiss needs it because the scrim is an event.Op area, and Gio
	// delivers a press to an area and to all of its ancestors — so the scrim sees
	// presses that landed on an item too.
	cardBox image.Rectangle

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
// ItemCenter is the window point at the middle of the named item, or ok=false if
// the menu has no such item. Exported for the headless end-to-end tests: the card
// is anchored to the click that opened it and flips at the window edges, so
// locating an item by scanning for it costs tens of thousands of frames. A
// disabled item has no hit area and reports no point, which is the same answer the
// menu itself gives.
func (c *ContextMenu) ItemCenter(label string) (image.Point, bool) {
	if c.cardBox.Empty() {
		return image.Point{}, false
	}
	for i, it := range c.items {
		if it.Label != label || it.Disabled {
			continue
		}
		rowH := c.rowH
		y := c.cardBox.Min.Y + c.padTop + rowH*i + rowH/2
		x := (c.cardBox.Min.X + c.cardBox.Max.X) / 2
		return image.Pt(x, y), true
	}
	return image.Point{}, false
}

// Labels are the item labels currently in the menu, in order. For the headless
// end-to-end tests, so a failure can say what the menu actually offered.
func (c *ContextMenu) Labels() []string {
	out := make([]string, len(c.items))
	for i, it := range c.items {
		out[i] = it.Label
	}
	return out
}

// HoveredLabel is the label of the item under the pointer, or "". Exported for
// the headless end-to-end tests, which click menu items by name: the card is
// anchored to the click that opened it and grows downward from token-derived
// offsets, so a hardcoded pixel would be wrong the moment the item list or a
// spacing token changed.
func (c *ContextMenu) HoveredLabel() string {
	if c.hover < 0 || c.hover >= len(c.items) {
		return ""
	}
	return c.items[c.hover].Label
}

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
	dismissed := false
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press})
		if !ok {
			break
		}
		e, isPointer := ev.(pointer.Event)
		if !isPointer || e.Kind != pointer.Press {
			continue
		}
		// Only a press *outside* the card dismisses. The scrim covers the whole
		// window, so it is an ancestor of every item row and Gio hands it the
		// press as well — which is why clicking any item used to close the menu
		// instead of choosing it, and the whole menu was unreachable by mouse.
		// Testing the geometry is what distinguishes the two; the comment above
		// about items "claiming the event first" describes an intent Gio does not
		// implement for sibling-less nested areas.
		at := image.Pt(int(e.Position.X), int(e.Position.Y))
		if c.cardBox.Empty() || !(at.X >= c.cardBox.Min.X && at.X < c.cardBox.Max.X &&
			at.Y >= c.cardBox.Min.Y && at.Y < c.cardBox.Max.Y) {
			dismissed = true
		}
	}
	if dismissed {
		c.Close()
	}
	return dismissed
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
	padTop := gtx.Dp(theme.Sp4)
	h := padTop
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

	c.cardBox = image.Rectangle{Min: at, Max: image.Pt(at.X+w, at.Y+h)}
	c.rowH, c.padTop = rowH, padTop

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
		row := op.Offset(image.Pt(0, padTop+rowH*i)).Push(gtx.Ops)

		// Update first, then Layout for the painting — see ConfirmPanel.button
		// for why the order is load-bearing. Layout registers the hit area;
		// Update is what consumes the click. Doing it the other way round means
		// the item draws correctly and never fires.
		gtx.Constraints = layout.Exact(image.Pt(w, rowH))
		_, clicked := c.click[i].Update(gtx)

		// Hover comes from the Clickable itself. This used to read a c.hover
		// field that nothing ever assigned: it was initialised to -1 and reset in
		// two places, and never written. So no row ever highlighted, and the user
		// had no way to tell which item they were on before clicking a destructive
		// one.
		hovered := c.click[i].Hovered()
		if hovered {
			c.hover = i
		} else if c.hover == i {
			c.hover = -1
		}

		bg := colorTransparent
		switch {
		case c.click[i].Pressed():
			bg = theme.Border
		case hovered:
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

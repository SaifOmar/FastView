// SQLite connect card per .docs/ui.md §4.3: mono path editor, inline
// validation, recents list (cap/dedupe owned by app.Recents), Open gating.
// Card sits centered vertically, max-width 480px, on Bg.
package ui

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"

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

// RecentEntry mirrors app.Recents entries structurally: the shell adapts
// (ui must not import app — it would cycle once app imports ui at G1).
type RecentEntry struct {
	Kind string // "sqlite" | "postgres"
	Path string
}

// ConnectProps wires the card to app state.
type ConnectProps struct {
	Recents        []RecentEntry           // already capped/deduped by the store
	Validate       func(path string) error // nil → built-in file checks
	OnOpen         func(path string)
	OnSelectRecent func(path string) // click on a recent row prefills the editor
}

// Connect holds the screen's persistent state.
type Connect struct {
	editor widget.Editor
	open   widget.Clickable

	errMsg string
}

func NewConnect() *Connect {
	c := &Connect{}
	c.editor.SingleLine = true
	c.editor.Submit = true // Enter submits (handled via SubmitEvent)
	return c
}

// Path returns the current editor contents.
func (c *Connect) Path() string { return c.editor.Text() }

// SetPath overwrites the editor (e.g. recent selected).
func (c *Connect) SetPath(p string) { c.editor.SetText(p) }

// EditorTag is the path field's focus tag, so the shell can hand Gio a focus
// command when the connect screen comes up. Without it the card is the one
// screen the user cannot type into: every cell click focuses the editor bar, and
// nothing ever focuses this field.
func (c *Connect) EditorTag() event.Tag { return &c.editor }

// ValidateSQLitePath is the built-in validation used when Props.Validate is nil.
func ValidateSQLitePath(path string) error {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("file not found: %s", path)
	case err != nil:
		return fmt.Errorf("cannot access path: %w", err)
	case info.IsDir():
		return fmt.Errorf("path is a directory, not a database file")
	default:
		return nil
	}
}

// applyValidation maps a fragment+validator to an inline message ("" = ok).
func applyValidation(validator func(string) error, path string) string {
	if path == "" {
		return ""
	}
	if err := validator(path); err != nil {
		return err.Error()
	}
	return ""
}

type recentTag string

func (c *Connect) Layout(gtx layout.Context, mt *material.Theme, p ConnectProps) layout.Dimensions {
	validator := p.Validate
	if validator == nil {
		validator = ValidateSQLitePath
	}

	for {
		ev, ok := c.editor.Update(gtx)
		if !ok {
			break
		}
		if _, changed := ev.(widget.ChangeEvent); changed {
			c.errMsg = applyValidation(validator, c.editor.Text())
		}
		if sub, isSubmit := ev.(widget.SubmitEvent); isSubmit {
			c.submit(p, sub.Text)
		}
	}
	if _, clicked := c.open.Update(gtx); clicked {
		c.submit(p, c.editor.Text())
	}

	maxX, maxY := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
	cardW := min(maxX-gtx.Dp(unit.Dp(32)), gtx.Dp(unit.Dp(480)))
	side := max((maxX-cardW)/2, 0)

	// Record the card at a local origin so the finished height is known,
	// then center the whole card vertically (ui.md §4.3: cards centered).
	macro := op.Record(gtx.Ops)
	h := c.layoutCard(gtx, mt, p, cardW)
	call := macro.Stop()

	top := max((maxY-h)/2, gtx.Dp(theme.Sp24))
	center := op.Offset(image.Pt(side, top)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	center.Pop()

	return layout.Dimensions{Size: gtx.Constraints.Max}
}

// layoutCard draws the connect card at the current transform and returns its
// height. Elements are anchored via push/pop so the label helper's x-advance
// can never drift the stack off-card.
func (c *Connect) layoutCard(gtx layout.Context, mt *material.Theme, p ConnectProps, cardW int) int {
	seg := func(y int, fn func()) {
		t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		fn()
		t.Pop()
	}
	fullLabel := func(txt string, face font.Font, size unit.Sp, col colorNRGBA, h int) {
		drawClippedLabel(gtx, mt, labelOpts{
			txt: txt, face: face, size: size, color: col, w: cardW, h: h,
		})
	}

	y := 0

	// Quiet eyebrow + title: the path editor is the hero, not the heading.
	seg(y, func() { fullLabel("FASTVIEW", font.Font{}, theme.SizeCaption, theme.Accent, gtx.Dp(theme.Sp16)) })
	y += gtx.Dp(theme.Sp16)
	seg(y, func() {
		fullLabel("Open a SQLite database", theme.FaceTitle, theme.SizeTitle, theme.Text, gtx.Dp(theme.Sp24))
	})
	y += gtx.Dp(theme.Sp24) + gtx.Dp(theme.Sp16)

	editorH := gtx.Dp(theme.SidebarItemH) * 2
	seg(y, func() { c.pathField(gtx, mt, cardW, editorH) })
	y += editorH + gtx.Dp(theme.Sp8)

	if c.errMsg != "" {
		msg := TruncateMiddle(c.errMsg, 60)
		seg(y, func() { fullLabel(msg, font.Font{}, theme.SizeCaption, theme.Error, gtx.Dp(theme.Sp16)) })
		y += gtx.Dp(theme.Sp16)
	}

	y += gtx.Dp(theme.Sp16)
	seg(y, func() { fullLabel("Recent", font.Font{}, theme.SizeCaption, theme.TextFaint, gtx.Dp(theme.Sp16)) })
	y += gtx.Dp(theme.Sp16)

	if len(p.Recents) == 0 {
		seg(y, func() {
			fullLabel("Nothing here yet — paste a path above to get started.",
				font.Font{}, theme.SizeCaption, theme.TextFaint, gtx.Dp(theme.SidebarItemH))
		})
		y += gtx.Dp(theme.SidebarItemH)
	}
	for _, r := range p.Recents {
		row := r
		seg(y, func() { c.recentRow(gtx, mt, row, p, cardW) })
		y += gtx.Dp(theme.SidebarItemH)
	}

	btnW := gtx.Dp(unit.Dp(120))
	btnH := gtx.Dp(theme.SidebarItemH) * 2
	y += gtx.Dp(theme.Sp16)
	btnY := y
	enabled := c.editor.Text() != "" && c.errMsg == ""

	seg(btnY, func() {
		c.open.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			bg, labelColor := theme.SurfaceHi, theme.TextFaint
			borderCol := theme.Border
			if enabled {
				bg, labelColor, borderCol = theme.Accent, theme.Bg, theme.Accent
				if c.open.Pressed() {
					bg = theme.Error // pressed state
				} else if c.open.Hovered() {
					// Brighten accent on hover
					bg = color.NRGBA{R: 0xF9, G: 0xD8, B: 0x74, A: 0xFF}
				}
			}
			stack := clip.UniformRRect(image.Rectangle{Max: image.Pt(btnW, btnH)}, gtx.Dp(theme.Radius)).Push(gtx.Ops)
			paintRect(gtx, image.Pt(btnW, btnH), bg)
			stack.Pop()
			strokeRRect(gtx, btnW, btnH, gtx.Dp(theme.Radius), borderCol)
			drawCenteredLabel(gtx, mt, labelOpts{
				txt: "Open", face: theme.FaceTitle, size: theme.SizeBody,
				color: labelColor, w: btnW, h: btnH,
			})
			return layout.Dimensions{Size: image.Pt(btnW, btnH)}
		})
	})

	return btnY + btnH
}

// pathField is the hero input: Surface fill (visible on Bg), 1px border that
// signals state — Error when invalid, Accent when focused or ready — and a
// mono body-size editor vertically centered in the field.
func (c *Connect) pathField(gtx layout.Context, mt *material.Theme, w, h int) {
	stack := clip.UniformRRect(image.Rectangle{Max: image.Pt(w, h)}, gtx.Dp(theme.Radius)).Push(gtx.Ops)
	paintRect(gtx, image.Pt(w, h), theme.Surface)
	stack.Pop()

	borderCol := theme.Border
	switch {
	case c.errMsg != "":
		borderCol = theme.Error
	case gtx.Focused(&c.editor), c.editor.Text() != "":
		borderCol = theme.Accent
	}
	strokeRRect(gtx, w, h, gtx.Dp(theme.Radius), borderCol)

	ed := material.Editor(mt, &c.editor, "/path/to/database.db")
	ed.Font = theme.FaceMono
	ed.TextSize = theme.SizeBody
	t := op.Offset(image.Pt(gtx.Dp(theme.Sp12), (h-gtx.Sp(theme.SizeBody))/2)).Push(gtx.Ops)
	ed.Layout(gtx)
	t.Pop()
}

// submit fires OnOpen only when gating passes (non-empty, valid).
func (c *Connect) submit(p ConnectProps, text string) {
	if text == "" || c.errMsg != "" || p.OnOpen == nil {
		return
	}
	p.OnOpen(text)
}

func (c *Connect) recentRow(gtx layout.Context, mt *material.Theme, r RecentEntry, p ConnectProps, rowW int) int {
	h := gtx.Dp(theme.SidebarItemH)
	gtx.Constraints = layout.Exact(image.Pt(rowW, h))
	stack := clip.Rect{Max: image.Pt(rowW, h)}.Push(gtx.Ops)

	tag := recentTag(r.Path)
	event.Op(gtx.Ops, tag)
	pointer.CursorPointer.Add(gtx.Ops)
	pressed := false
	hovered := false
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press | pointer.Enter | pointer.Leave})
		if !ok {
			break
		}
		e, isP := ev.(pointer.Event)
		if !isP {
			continue
		}
		switch e.Kind {
		case pointer.Enter:
			hovered = true
		case pointer.Leave:
			hovered = false
		case pointer.Press:
			pressed = true
		}
	}
	if hovered || pressed {
		paintRect(gtx, image.Pt(rowW, h), theme.SurfaceHi)
	}

	// Mono path left (aligned with the field's 12px inset), kind badge pinned
	// to the right edge with an 8px gutter.
	padL := gtx.Dp(theme.Sp12)
	gutter := gtx.Dp(theme.Sp8)
	kindW := gtx.Dp(unit.Dp(52))
	pathW := rowW - padL - gutter - gtx.Dp(theme.Sp12) - kindW

	lp := op.Offset(image.Pt(padL, 0)).Push(gtx.Ops)
	drawClippedLabel(gtx, mt, labelOpts{
		txt: r.Path, face: theme.FaceMono, size: theme.SizeCaption,
		color: theme.TextDim, w: pathW, h: h,
	})
	lp.Pop()
	kp := op.Offset(image.Pt(rowW-gutter-kindW, 0)).Push(gtx.Ops)
	drawClippedLabel(gtx, mt, labelOpts{
		txt: r.Kind, face: font.Font{}, size: theme.SizeCaption,
		color: theme.TextFaint, w: kindW, h: h,
	})
	kp.Pop()
	stack.Pop()

	if pressed && p.OnSelectRecent != nil {
		p.OnSelectRecent(r.Path)
	}
	return h
}

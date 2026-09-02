// Shell composition: connect screen pre-connection; toolbar | sidebar | grid
// (+filter row, detail pane) | statusbar once browsing. Placeholder chrome
// from P1-A2 is replaced here by C's real widgets (gate G1).
package app

import (
	"image"
	"image/color"
	"strconv"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"fastview/internal/db"
	"fastview/internal/ui"
	"fastview/internal/ui/theme"
)

type shellWidgets struct {
	btnOpen    widget.Clickable
	btnExport  widget.Clickable
	btnRefresh widget.Clickable
	copyTag    struct{}
}

func (a *App) layoutShell(gtx layout.Context) layout.Dimensions {
	a.handleShortcuts(gtx)
	snap := a.state.Snapshot()
	if snap.View == viewConnect || !snap.Connected {
		return a.layoutConnectScreen(gtx)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(a.layoutToolbar),
		layout.Flexed(1, a.layoutBody),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.layoutStatusbar(gtx, snap)
		}),
	)
}

// handleShortcuts processes window-level copy keys (G4); ui.md §7 map.
func (a *App) handleShortcuts(gtx layout.Context) {
	event.Op(gtx.Ops, &a.w.copyTag)
	for {
		ev, ok := gtx.Event(key.Filter{Focus: &a.w.copyTag, Name: "C", Required: key.ModShortcut})
		if !ok {
			break
		}
		if _, isKey := ev.(key.Event); !isKey {
			continue
		}
		a.copySelectedRow(gtx)
	}
}

func (a *App) copySelectedRow(gtx layout.Context) {
	snap := a.state.Snapshot()
	if snap.SelRow < 0 || snap.SelRow >= len(snap.Rows) {
		return
	}
	CopyCellsTSV(gtx, snap.Rows[snap.SelRow])
}

func (a *App) layoutConnectScreen(gtx layout.Context) layout.Dimensions {
	recs := a.recents.List()
	entries := make([]ui.RecentEntry, len(recs))
	for i, r := range recs {
		entries[i] = ui.RecentEntry{Kind: r.Kind, Path: r.Path}
	}
	// Fill the entire window background before centering the card.
	fillRect(gtx, theme.Bg)
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		// 512 so the card lands at its 480px spec width with 16px margins;
		// the card centers itself vertically inside (ui.md §4.3).
		gtx.Constraints.Max.X = min(gtx.Dp(unit.Dp(512)), gtx.Constraints.Max.X)
		return a.connect.Layout(gtx, a.th, ui.ConnectProps{
			Recents:        entries,
			Validate:       ui.ValidateSQLitePath,
			OnOpen:         a.openSQLite,
			OnSelectRecent: a.connect.SetPath,
		})
	})
}

func (a *App) layoutToolbar(gtx layout.Context) layout.Dimensions {
	h := gtx.Metric.Dp(theme.ToolbarH)
	gtx.Constraints = layout.Exact(image.Pt(
		gtx.Constraints.Max.X, h))
	fillRect(gtx, theme.Surface)

	snap := a.state.Snapshot()
	dataReady := snap.Connected && snap.HasSel

	for a.w.btnOpen.Clicked(gtx) {
		a.state.SetView(viewConnect)
		a.win.Invalidate()
	}
	for a.w.btnRefresh.Clicked(gtx) {
		if !dataReady {
			continue // nothing loaded yet — Refresh is a no-op, not an error
		}
		a.cache.InvalidateConn(snap.ConnID)
		gen := a.state.Refresh()
		snap = a.state.Snapshot()
		a.loadPages(snap.SelNode, snap.SortCol, snap.SortDir, snap.Filter, snap.ConnID, gen)
	}
	for a.w.btnExport.Clicked(gtx) {
		if !dataReady {
			continue
		}
		a.exportCSV()
	}

	btn := func(c *widget.Clickable, label string, enabled bool) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			h := gtx.Dp(unit.Dp(28))
			gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h))
			bg := theme.SurfaceHi
			if enabled && c.Pressed() {
				bg = theme.Accent
			} else if enabled && c.Hovered() {
				bg = theme.Border
			}
			fg := theme.TextDim // disabled affordance until data is loaded
			if enabled {
				fg = theme.Text
			}
			if enabled && c.Pressed() {
				fg = theme.Bg
			}
			// Clickable owns the full button rect — no dead margin ring.
			c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				stack := clip.UniformRRect(image.Rectangle{Max: image.Pt(gtx.Constraints.Max.X, h)}, gtx.Dp(theme.Radius)).Push(gtx.Ops)
				fillRect(gtx, bg)
				stack.Pop()
				return ui.CenteredLabel(gtx, a.th, label, h, fg)
			})
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
		}
	}
	// Buttons sit on the 12px left margin, vertically centered in the 48dp
	// bar; the slot returns its full size so nothing downstream shifts.
	btnH := gtx.Dp(unit.Dp(28))
	rowY := (h - btnH) / 2
	row := op.Offset(image.Pt(gtx.Dp(theme.Sp12), rowY)).Push(gtx.Ops)
	layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = gtx.Dp(unit.Dp(90))
			return btn(&a.w.btnOpen, "Open…", true)(gtx)
		}),
		layout.Rigid(gap(theme.Sp8)),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = gtx.Dp(unit.Dp(120))
			return btn(&a.w.btnExport, "Export CSV", dataReady)(gtx)
		}),
		layout.Rigid(gap(theme.Sp8)),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = gtx.Dp(unit.Dp(100))
			return btn(&a.w.btnRefresh, "Refresh", dataReady)(gtx)
		}),
	)
	row.Pop()

	// 1px hairline separates the toolbar from the body below it.
	line := op.Offset(image.Pt(0, h-1)).Push(gtx.Ops)
	hr := clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, 1)}.Push(gtx.Ops)
	paint.Fill(gtx.Ops, theme.Border)
	hr.Pop()
	line.Pop()

	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
}

func (a *App) layoutBody(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Rigid(a.layoutSidebar),
		layout.Flexed(1, a.layoutMain),
		layout.Rigid(a.layoutDetail),
	)
}

func (a *App) layoutSidebar(gtx layout.Context) layout.Dimensions {
	w := gtx.Metric.Dp(theme.SidebarW)
	gtx.Constraints = layout.Exact(image.Pt(w, gtx.Constraints.Max.Y))
	fillRect(gtx, theme.Surface)

	// 1px hairline on the sidebar's right edge separates it from the grid.
	line := op.Offset(image.Pt(w-1, 0)).Push(gtx.Ops)
	hr := clip.Rect{Max: image.Pt(1, gtx.Constraints.Max.Y)}.Push(gtx.Ops)
	paint.Fill(gtx.Ops, theme.Border)
	hr.Pop()
	line.Pop()

	snap := a.state.Snapshot()
	return a.sidebar.Layout(gtx, a.th, ui.SidebarProps{
		Nodes:    snap.Nodes,
		Selected: selOrEmpty(snap),
		OnSelect: func(n db.Node) {
			gen := a.state.Select(n)
			snap := a.state.Snapshot()
			a.loadPages(n, snap.SortCol, snap.SortDir, snap.Filter, snap.ConnID, gen)
			a.SetTitle(nodeKey(n))
		},
		OnExpand: func(n db.Node) []db.Column { return n.Columns },
	})
}

func (a *App) layoutMain(gtx layout.Context) layout.Dimensions {
	snap := a.state.Snapshot()
	fillRect(gtx, theme.Bg)
	main := func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(a.layoutFilterRow(snap)),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				switch {
				case snap.LoadErr != "":
					a.errPanel.Update(snap.LoadErr, func() { a.restartStream() })
					return a.errPanel.Layout(gtx, a.th)
				case !snap.HasSel:
					return ui.EmptyHint(gtx, a.th, "Select a table")
				case len(snap.Rows) == 0 && snap.Loading:
					fillRect(gtx, theme.Bg)
					// Chip floats mid-panel like the other states, not pinned
					// to the top-left corner.
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return ui.LoadingChip(gtx, a.th)
					})
				case len(snap.Rows) == 0:
					return ui.EmptyHint(gtx, a.th, "No rows")
				default:
					return a.layoutGrid(gtx, snap)
				}
			}),
		)
	}
	if snap.Loading && len(snap.Rows) > 0 {
		return ui.OverlayTopRight(gtx, main, func(gtx layout.Context) layout.Dimensions {
			return ui.LoadingChip(gtx, a.th)
		})
	}
	return main(gtx)
}

func (a *App) layoutGrid(gtx layout.Context, snap Snapshot) layout.Dimensions {
	dims := a.grid.Layout(gtx, a.th, ui.GridProps{
		Columns:  snap.SelNode.Columns,
		Rows:     snap.Rows,
		SortCol:  snap.SortCol,
		SortDir:  snap.SortDir,
		Selected: snap.SelRow,
		OnSort: func(col string, dir db.SortDir) {
			gen := a.state.SetSort(col, dir)
			a.restartStreamGen(gen)
		},
		OnSelect: func(i int) {
			a.state.SetSelRow(i)
			a.win.Invalidate()
		},
	})
	if a.grid.PendingActivate >= 0 {
		a.state.ToggleDetail()
		a.grid.PendingActivate = -1
		a.win.Invalidate()
	}
	return dims
}

func (a *App) layoutFilterRow(snap Snapshot) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return a.filterRow.LayoutWithSep(gtx, a.th, ui.FilterRowProps{
			Invalid: a.filterRow.Invalid,
		}, func(fragment string) {
			gen, err := a.state.SetFilter(fragment, db.ValidateFilterFor)
			if err != nil {
				a.filterRow.SetInvalid(err.Error())
				// Rejection reason surfaces in the statusbar center per
				// ui.md §4.5 — the row itself only signals via red border.
				a.statusbar.ShowMessage(err.Error(), true)
				a.win.Invalidate()
				return // keep the previous filter and loaded rows
			}
			a.filterRow.ClearInvalid()
			a.restartStreamGen(gen)
		})
	}
}

func (a *App) layoutDetail(gtx layout.Context) layout.Dimensions {
	snap := a.state.Snapshot()
	if !snap.ShowDetail || snap.SelRow < 0 || snap.SelRow >= len(snap.Rows) {
		return layout.Dimensions{}
	}
	row := snap.Rows[snap.SelRow]
	cells := make([]string, len(row))
	for i, c := range row {
		cells[i] = string(c)
	}
	w := gtx.Metric.Dp(theme.RowDetailW)
	gtx.Constraints = layout.Exact(image.Pt(w, gtx.Constraints.Max.Y))
	fillRect(gtx, theme.Surface)

	// 1px hairline on the pane's left edge separates it from the grid.
	line := op.Offset(image.Pt(0, 0)).Push(gtx.Ops)
	hr := clip.Rect{Max: image.Pt(1, gtx.Constraints.Max.Y)}.Push(gtx.Ops)
	paint.Fill(gtx.Ops, theme.Border)
	hr.Pop()
	line.Pop()

	return a.detail.Layout(gtx, a.th, ui.RowDetailProps{
		Table:    snap.SelNode.Name,
		RowIndex: absoluteRowIndex(snap),
		Columns:  snap.SelNode.Columns,
		Cells:    cells,
		OnClose: func() {
			a.state.ToggleDetail()
			a.win.Invalidate()
		},
	})
}

func (a *App) layoutStatusbar(gtx layout.Context, snap Snapshot) layout.Dimensions {
	rangeStr := ""
	if n := len(snap.Rows); n > 0 {
		rangeStr = humanCount(int64(n)) + " rows"
		if snap.Loading {
			rangeStr += " (loading…)"
		}
	}
	return a.statusbar.Layout(gtx, a.th, ui.StatusbarProps{
		Connected:  snap.Connected,
		Datasource: snap.DSLabel,
		FetchMS:    snap.LastMS,
		RowRange:   rangeStr,
	})
}

// restartStreamGen reloads with an already-obtained generation.
func (a *App) restartStreamGen(gen int) {
	snap := a.state.Snapshot()
	a.loadPages(snap.SelNode, snap.SortCol, snap.SortDir, snap.Filter, snap.ConnID, gen)
}

func selOrEmpty(snap Snapshot) string {
	if snap.HasSel {
		return snap.SelKey
	}
	return ""
}

func absoluteRowIndex(snap Snapshot) int { return snap.SelRow }

// humanCount renders 1234567 as "1,234,567".
func humanCount(n int64) string {
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		return s
	}
	var b []byte
	for i, c := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			b = append(b, ',')
		}
		b = append(b, c)
	}
	return string(b)
}

func fillRect(gtx layout.Context, col color.NRGBA) {
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, col)
}

func gap(d unit.Dp) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(gtx.Metric.Dp(d), 0)}
	}
}

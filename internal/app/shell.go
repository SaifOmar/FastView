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
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = min(gtx.Dp(unit.Dp(480)), gtx.Constraints.Max.X)
		return a.connect.Layout(gtx, a.th, ui.ConnectProps{
			Recents:        entries,
			Validate:       ui.ValidateSQLitePath,
			OnOpen:         a.openSQLite,
			OnSelectRecent: a.connect.SetPath,
		})
	})
}

func (a *App) layoutToolbar(gtx layout.Context) layout.Dimensions {
	gtx.Constraints = layout.Exact(image.Pt(
		gtx.Constraints.Max.X, gtx.Metric.Dp(theme.ToolbarH)))
	fillRect(gtx, theme.Surface)
	for a.w.btnOpen.Clicked(gtx) {
		a.state.SetView(viewConnect)
		a.win.Invalidate()
	}
	for a.w.btnRefresh.Clicked(gtx) {
		snap := a.state.Snapshot()
		if !snap.Connected || !snap.HasSel {
			continue // nothing loaded yet — Refresh is a no-op, not an error
		}
		a.cache.InvalidateConn(snap.ConnID)
		gen := a.state.Refresh()
		snap = a.state.Snapshot()
		a.loadPages(snap.SelNode, snap.SortCol, snap.SortDir, snap.Filter, snap.ConnID, gen)
	}
	for a.w.btnExport.Clicked(gtx) {
		a.exportCSV()
	}
	return layout.UniformInset(theme.Sp12).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		btn := func(c *widget.Clickable, label string) layout.Widget {
			return func(gtx layout.Context) layout.Dimensions {
				h := gtx.Dp(unit.Dp(28))
				gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h))
				bg := theme.SurfaceHi
				if c.Hovered() {
					bg = theme.Border
				}
				stack := clip.UniformRRect(image.Rectangle{Max: image.Pt(gtx.Constraints.Max.X, h)}, gtx.Dp(theme.Radius)).Push(gtx.Ops)
				fillRect(gtx, bg)
				stack.Pop()
				inset := layout.UniformInset(theme.Sp4)
				return inset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return ui.CenteredLabel(gtx, a.th, label, h)
					})
					return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
				})
			}
		}
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.X = gtx.Dp(unit.Dp(90))
				return btn(&a.w.btnOpen, "Open…")(gtx)
			}),
			layout.Rigid(gap(theme.Sp8)),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.X = gtx.Dp(unit.Dp(120))
				return btn(&a.w.btnExport, "Export CSV")(gtx)
			}),
			layout.Rigid(gap(theme.Sp8)),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.X = gtx.Dp(unit.Dp(100))
				return btn(&a.w.btnRefresh, "Refresh")(gtx)
			}),
		)
	})
}

func (a *App) layoutBody(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Rigid(a.layoutSidebar),
		layout.Flexed(1, a.layoutMain),
		layout.Rigid(a.layoutDetail),
	)
}

func (a *App) layoutSidebar(gtx layout.Context) layout.Dimensions {
	gtx.Constraints = layout.Exact(image.Pt(
		gtx.Metric.Dp(theme.SidebarW), gtx.Constraints.Max.Y))
	fillRect(gtx, theme.Surface)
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
					return ui.LoadingChip(gtx, a.th)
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
		invalid := a.filterRow.Invalid
		errMsg := a.filterRow.ErrMsg
		return a.filterRow.Layout(gtx, a.th, ui.FilterRowProps{
			Invalid: invalid,
			ErrMsg:  errMsg,
		}, func(fragment string) {
			gen, err := a.state.SetFilter(fragment, db.ValidateFilterFor)
			if err != nil {
				a.filterRow.SetInvalid(err.Error())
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
	gtx.Constraints = layout.Exact(image.Pt(
		gtx.Metric.Dp(theme.RowDetailW), gtx.Constraints.Max.Y))
	fillRect(gtx, theme.Surface)
	inset := layout.UniformInset(theme.Sp12)
	return inset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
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

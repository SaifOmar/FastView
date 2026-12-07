package ui

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"fastview/internal/core"
)

type cellViewerState struct {
	open     bool
	column   string
	dbType   string
	encoding string
	hasValue bool
	value    string
}

func formatGridCell(cell *string, col core.WireColumn) string {
	if cell == nil {
		return "NULL"
	}
	v := *cell
	if col.Encoding == core.EncBase64 {
		if decoded, err := base64.StdEncoding.DecodeString(v); err == nil {
			return fmt.Sprintf("<BLOB %d bytes>", len(decoded))
		}
		return "<BLOB>"
	}
	v = strings.ReplaceAll(v, "\r", " ")
	v = strings.ReplaceAll(v, "\n", " ")
	return v
}

func formatCellPreview(cell *string, col core.WireColumn) string {
	if cell == nil {
		return "NULL"
	}
	if col.Encoding == core.EncBase64 {
		if decoded, err := base64.StdEncoding.DecodeString(*cell); err == nil {
			return fmt.Sprintf("<BLOB %d bytes>", len(decoded))
		}
		return "<BLOB>"
	}
	return *cell
}

func formatPrettyJSON(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
		return "", false
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(trimmed), "", "  "); err != nil {
		return "", false
	}
	return buf.String(), true
}

func formatHexDump(raw []byte) string {
	if len(raw) == 0 {
		return "(empty)"
	}
	return strings.TrimRight(hex.Dump(raw), "\n")
}

func (u *UI) openCellViewer(tab *TabState, row, col int) {
	if tab == nil {
		return
	}
	rowData, ok := tab.rows[row]
	if !ok || col < 0 || col >= len(rowData) {
		return
	}
	colInfo := colMeta(tab.activeNode, col)
	v := cellViewerState{
		open:     true,
		column:   colInfo.Name,
		dbType:   colInfo.DBType,
		encoding: colInfo.Encoding,
	}
	if rowData[col] != nil {
		v.hasValue = true
		v.value = *rowData[col]
	}
	tab.viewer = v
}

func (u *UI) renderInspector(c *ui.Context, tab *TabState) {
	t := c.Theme()
	node := tab.activeNode
	ui.Column(c).Fill().Padding(10).Gap(8).Background(t.Surface).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			title := "Row Inspector"
			if tab.selected >= 0 {
				title = fmt.Sprintf("%s · Row %d", node.Name, tab.selected+1)
			}
			ui.Text(c, title).Bold().SingleLine().Ellipsis("…").Grow(1)
			if ui.Button(c, "×").Label("Close Inspector").Padding(2, 6).Clicked() {
				tab.inspectorOpen = false
			}
		})
		ui.Divider(c)
		if tab.selected < 0 {
			ui.Text(c, "Select a row to inspect").TextColor(t.TextMuted)
			return
		}
		rowData, ok := tab.rows[tab.selected]
		if !ok {
			ui.Text(c, "Row not loaded").TextColor(t.TextMuted)
			return
		}
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				for i, col := range node.Columns {
					var cell *string
					if i < len(rowData) {
						cell = rowData[i]
					}
					btn := ui.ButtonBase(c.Key(fmt.Sprintf("insp-col-%d", i))).
						Label("Inspect "+col.Name).
						FillWidth().
						Padding(8, 10).
						Radius(6).
						Background(t.Background).
						Border(1, t.Border).
						Children(func() {
							ui.Column(c).FillWidth().Gap(3).Children(func() {
								ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
									ui.Text(c, col.Name).FontSize(12).Bold().SingleLine()
									if col.DBType != "" {
										ui.Text(c, col.DBType).FontSize(11).TextColor(t.TextMuted).SingleLine()
									}
									if col.IsPK {
										ui.Badge(c, "PK")
									}
								})
								if cell == nil {
									ui.Text(c, "NULL").Italic().TextColor(t.TextMuted)
								} else {
									ui.Text(c, formatCellPreview(cell, col)).FontSize(13)
								}
							})
						})
					if btn.Clicked() {
						u.openCellViewer(tab, tab.selected, i)
					}
				}
			})
		})
	})
}

func (u *UI) renderCellViewer(c *ui.Context, tab *TabState) {
	if !tab.viewer.open {
		return
	}
	t := c.Theme()
	v := tab.viewer

	var meta string
	var bodyText string
	var copyText string
	isMono := false
	isNull := !v.hasValue

	if isNull {
		meta = "NULL"
		bodyText = "NULL"
		copyText = ""
	} else if v.encoding == core.EncBase64 {
		isMono = true
		if raw, err := base64.StdEncoding.DecodeString(v.value); err == nil {
			meta = fmt.Sprintf("BLOB · %d bytes", len(raw))
			bodyText = formatHexDump(raw)
		} else {
			meta = "BLOB"
			bodyText = v.value
		}
		copyText = bodyText
	} else if pretty, ok := formatPrettyJSON(v.value); ok {
		isMono = true
		meta = "JSON"
		bodyText = pretty
		copyText = pretty
	} else {
		meta = v.dbType
		bodyText = v.value
		copyText = v.value
	}

	ui.Modal(c, &tab.viewer.open, func() {
		ui.Column(c).Width(640).MaxHeight(560).Padding(16).Gap(12).Radius(8).Background(t.Surface).Border(1, t.Border).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, v.column).FontSize(16).Bold()
				if meta != "" {
					ui.Text(c, meta).FontSize(12).TextColor(t.TextMuted)
				}
				ui.Spacer(c)
				if ui.Button(c, "×").Label("Close Cell Viewer").Clicked() {
					tab.viewer.open = false
				}
			})
			ui.Divider(c)
			ui.Scroll(c).FillWidth().Grow(1).Padding(8).Radius(6).Background(t.Background).Border(1, t.Border).Children(func() {
				if isNull {
					ui.Text(c, "NULL").Italic().TextColor(t.TextMuted)
					return
				}
				txt := ui.Text(c, bodyText).Selectable()
				if isMono {
					txt.Font("monospace")
				}
			})
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, "Copy").Clicked() {
					c.WriteClipboard(copyText)
					u.setStatus("Copied cell value", false)
					c.Toast("Copied")
				}
				if ui.PrimaryButton(c, "Close").Clicked() {
					tab.viewer.open = false
				}
			})
		})
	})
}

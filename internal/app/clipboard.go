package app

import (
	"bytes"
	"io"
	"strings"

	"gioui.org/io/clipboard"
	"gioui.org/layout"
)

// CopyText places s on the system clipboard as text/plain.
// UI-thread only: must be called during frame layout.
func CopyText(gtx layout.Context, s string) {
	lastCopy = s // UI goroutine only; see LastCopy.
	gtx.Source.Execute(clipboard.WriteCmd{
		Type: "text/plain",
		Data: io.NopCloser(strings.NewReader(s)),
	})
}

// lastCopy is the most recent text handed to the clipboard. Gio's io/input
// exposes no way to read a clipboard back, so this is the only way a test can
// tell "Ctrl+C copied the cell" from "Ctrl+C copied the whole row" — which is
// exactly the distinction a shadowed key filter got wrong. Written only from the
// UI goroutine.
var lastCopy string

// LastCopy is the most recent text the app copied. For the headless end-to-end
// tests; see lastCopy.
func LastCopy() string { return lastCopy }

// CopyCellsTSV copies one row of cells in TSV form.
func CopyCellsTSV(gtx layout.Context, cells [][]byte) {
	CopyText(gtx, TSV(cells))
}

// CopyRowsTSV copies multiple rows, newline-separated.
func CopyRowsTSV(gtx layout.Context, rows [][][]byte) {
	CopyText(gtx, TSVRows(rows))
}

// TSV renders a single row; tabs/newlines/carriage returns inside values are
// flattened to spaces so the result always pastes back as exactly one row
// (spreadsheet paste semantics). nil cells become empty strings.
func TSV(cells [][]byte) string {
	var b strings.Builder
	for i, c := range cells {
		if i > 0 {
			b.WriteByte('\t')
		}
		b.Write(escapeTSV(c))
	}
	return b.String()
}

func TSVRows(rows [][][]byte) string {
	var b strings.Builder
	for i, r := range rows {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(TSV(r))
	}
	return b.String()
}

func escapeTSV(cell []byte) []byte {
	if cell == nil {
		return nil
	}
	if !bytes.ContainsAny(cell, "\t\n\r") && !bytes.HasPrefix(cell, []byte("=")) {
		return cell
	}
	out := make([]byte, 0, len(cell))
	if bytes.HasPrefix(cell, []byte("=")) {
		out = append(out, '\'') // defuse formula injection on paste
	}
	for _, b := range cell {
		if b == '\t' || b == '\n' || b == '\r' {
			if len(out) > 0 && out[len(out)-1] == ' ' {
				continue
			}
			out = append(out, ' ')
			continue
		}
		out = append(out, b)
	}
	return bytes.TrimSuffix(out, []byte(" "))
}

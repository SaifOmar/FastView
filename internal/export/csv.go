// Package export provides streaming exporters for table data,
// currently RFC4180-compliant CSV.
package export

import (
	"bytes"
	"context"
	"fmt"
	"io"

	"fastview/internal/db"
)

// PageSize matches the RowCache page size (plans P1-B4) so exporter
// and cache share one IO rhythm.
const PageSize = 500

// Progress reports cumulative exporter state on the caller's channel
// after every fetched page. RowsWritten counts data rows (no header).
type Progress struct {
	RowsWritten int64
}

// ExportCSV streams a table through paged reads so memory stays flat regardless
// of row count. It writes an RFC4180 header row plus data rows; SQL NULL cells
// become empty fields. Progress is sent after each page unless progressCh is nil
// or the consumer has gone away. Cancelling ctx stops between pages and returns
// ctx.Err().
//
// The sort and filter are part of the query, not an afterthought: "export what I
// am looking at" is the only reading of the button that matches what the user
// sees on screen. An earlier version passed neither, so sorting by a column or
// typing a WHERE fragment changed nothing about the file — and the status bar
// still reported the unfiltered row count as though the view had been exported.
func ExportCSV(
	ctx context.Context,
	conn db.Conn,
	table string,
	columns []db.Column,
	sortCol string,
	dir db.SortDir,
	filter string,
	w io.Writer,
	progressCh chan<- Progress,
) (int64, error) {
	var buf bytes.Buffer // page-sized staging buffer; one write per page

	if err := writeHeader(&buf, columns); err != nil {
		return 0, err
	}
	if _, err := w.Write(buf.Bytes()); err != nil {
		return 0, fmt.Errorf("csv header: %w", err)
	}

	var written int64
	for offset := 0; ; offset += PageSize {
		if err := ctx.Err(); err != nil {
			return written, fmt.Errorf("csv export canceled after %d rows: %w", written, err)
		}
		page, err := conn.Page(ctx, db.PageQuery{
			Table:   table,
			SortCol: sortCol,
			SortDir: dir,
			Filter:  filter,
			Offset:  offset,
			Limit:   PageSize,
		})
		if err != nil {
			return written, fmt.Errorf("csv export page at offset %d: %w", offset, err)
		}
		buf.Reset()
		for _, row := range page.Rows {
			writeRow(&buf, row)
			written++
		}
		if _, err := w.Write(buf.Bytes()); err != nil {
			return written, fmt.Errorf("csv write at row %d: %w", written, err)
		}
		sendProgress(ctx, progressCh, Progress{RowsWritten: written})
		if len(page.Rows) < PageSize {
			return written, nil
		}
	}
}

// WriteRows writes a header plus an in-memory result set: RFC4180, same rules
// as ExportCSV. It exists for the selection export, where the rows to write are
// the ones already in the grid rather than a stream to re-read — re-reading
// them would need a dialect-specific WHERE ... IN, and a selection is by
// definition bounded by what the user could see.
func WriteRows(w io.Writer, columns []db.Column, rows [][][]byte) (int64, error) {
	var buf bytes.Buffer
	if err := writeHeader(&buf, columns); err != nil {
		return 0, err
	}
	for _, row := range rows {
		writeRow(&buf, row)
	}
	if _, err := w.Write(buf.Bytes()); err != nil {
		return 0, fmt.Errorf("csv write: %w", err)
	}
	return int64(len(rows)), nil
}

func writeHeader(w *bytes.Buffer, columns []db.Column) error {
	row := make([][]byte, len(columns))
	for i, c := range columns {
		row[i] = []byte(c.Name)
	}
	writeRow(w, row)
	return nil
}

func writeRow(w *bytes.Buffer, row [][]byte) {
	for i, cell := range row {
		if i > 0 {
			w.WriteByte(',')
		}
		appendField(w, cell)
	}
	w.WriteByte('\n')
}

// appendField quotes only when required by RFC4180:
// leading/trailing spaces kept raw; comma, quote, CR or LF force quoting.
// nil cell = SQL NULL = empty field.
func appendField(w *bytes.Buffer, cell []byte) {
	if cell == nil {
		return
	}
	needsQuoting := bytes.ContainsAny(cell, ",\"\r\n")
	if !needsQuoting {
		w.Write(cell)
		return
	}
	w.WriteByte('"')
	var field []byte = cell
	w.Write(bytes.ReplaceAll(field, []byte(`"`), []byte(`""`)))
	w.WriteByte('"')
}

func sendProgress(ctx context.Context, ch chan<- Progress, p Progress) {
	if ch == nil {
		return
	}
	select {
	case ch <- p:
	case <-ctx.Done():
	default:
		// Consumer not keeping up: drop rather than stall the export loop.
	}
}

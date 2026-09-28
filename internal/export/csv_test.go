package export

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"fastview/internal/db"
)

// fakeConn serves a fixed set of rows across pages.
// Shape follows the 2026-08-26 contract proposal: one row = one [][]byte of cells.
type fakeConn struct {
	cols    []db.Column
	rows    [][][]byte
	fetches []int // offsets requested
	queries []db.PageQuery
}

func (f *fakeConn) Catalog(ctx context.Context) ([]db.Node, error) { return nil, nil }
func (f *fakeConn) Count(ctx context.Context, table string) (int64, error) {
	return int64(len(f.rows)), nil
}
func (f *fakeConn) Close() error { return nil }

func (f *fakeConn) Page(ctx context.Context, q db.PageQuery) (*db.Page, error) {
	f.queries = append(f.queries, q)
	if q.Limit != PageSize {
		return nil, fmt.Errorf("fake: unexpected limit %d", q.Limit)
	}
	f.fetches = append(f.fetches, q.Offset)
	start := q.Offset
	end := start + q.Limit
	if end > len(f.rows) {
		end = len(f.rows)
	}
	if start >= end {
		return &db.Page{Offset: q.Offset}, nil
	}
	return &db.Page{Offset: q.Offset, Rows: f.rows[start:end]}, nil
}

func cols(names ...string) []db.Column {
	out := make([]db.Column, len(names))
	for i, n := range names {
		out[i] = db.Column{Name: n}
	}
	return out
}

func row(cells ...string) [][]byte {
	out := make([][]byte, len(cells))
	for i, s := range cells {
		if s == "\x00NULL" {
			continue // leave nil = SQL NULL
		}
		out[i] = []byte(s)
	}
	return out
}

func TestExportCSVMultiPageAndEscaping(t *testing.T) {
	tests := []struct {
		name     string
		conn     *fakeConn
		want     string
		wantRows int
	}{
		{
			name: "plain single short page",
			conn: &fakeConn{
				cols: cols("id", "name"),
				rows: [][][]byte{row("1", "alice"), row("2", "bob")},
			},
			want:     "id,name\n1,alice\n2,bob\n",
			wantRows: 2,
		},
		{
			name: "commas quotes newlines quoted and doubled",
			conn: &fakeConn{
				cols: cols("a", "b", "c"),
				rows: [][][]byte{
					row(`has,comma`, `has"quote`, "line1\nline2"),
					row(`plain`, "\x00NULL", `,leadcomma`),
				},
			},
			// note: the \n inside a quoted field must not inflate row count
			want:     "a,b,c\n\"has,comma\",\"has\"\"quote\",\"line1\nline2\"\nplain,,\",leadcomma\"\n",
			wantRows: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			n, err := ExportCSV(context.Background(), tt.conn, "t", tt.conn.cols, "", db.SortNone, "", &out, nil)
			if err != nil {
				t.Fatalf("ExportCSV: %v", err)
			}
			if n != int64(tt.wantRows) {
				t.Fatalf("rows written = %d, want %d", n, tt.wantRows)
			}
			if out.String() != tt.want {
				t.Fatalf("csv mismatch:\n got %q\nwant %q", out.String(), tt.want)
			}
		})
	}
}

func TestExportCSVPagesUntilShortPage(t *testing.T) {
	if PageSize < 4 {
		t.Skip("test tuned for realistic page sizes")
	}
	// Two full pages plus a short tail => loop must stop after short page.
	totalRows := 2*PageSize + 7
	conn := &fakeConn{cols: cols("n")}
	for i := 0; i < totalRows; i++ {
		conn.rows = append(conn.rows, row(fmt.Sprintf("r%d", i)))
	}
	var out bytes.Buffer
	progress := make(chan Progress, PageSize+8)
	n, err := ExportCSV(context.Background(), conn, "t", conn.cols, "", db.SortNone, "", &out, progress)
	if err != nil {
		t.Fatalf("ExportCSV: %v", err)
	}
	if n != int64(totalRows) {
		t.Fatalf("rows = %d, want %d", n, totalRows)
	}
	if !strings.HasPrefix(out.String(), "n\nr0\nr1\n") ||
		!strings.HasSuffix(out.String(), fmt.Sprintf("r%d\n", totalRows-1)) {
		t.Fatal("unexpected output bounds")
	}
	// Fetch offsets must walk in PageSize steps starting at 0.
	wantFetches := []int{0, PageSize, 2 * PageSize}
	if len(conn.fetches) != len(wantFetches) {
		t.Fatalf("fetches = %v, want %v", conn.fetches, wantFetches)
	}
	for i, w := range wantFetches {
		if conn.fetches[i] != w {
			t.Fatalf("fetches = %v, want %v", conn.fetches, wantFetches)
		}
	}
	// Final cumulative progress must have been delivered.
	var last Progress
	sawAny := false
	for {
		select {
		case p := <-progress:
			last, sawAny = p, true
			continue
		default:
		}
		break
	}
	if !sawAny || last.RowsWritten != int64(totalRows) {
		t.Fatalf("final progress not observed; sawAny=%v last=%+v", sawAny, last)
	}
}

func TestExportCSVContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	conn := &fakeConn{cols: cols("n"), rows: [][][]byte{row("x")}}
	var out bytes.Buffer
	if _, err := ExportCSV(ctx, conn, "t", conn.cols, "", db.SortNone, "", &out, nil); err == nil {
		t.Fatal("expected ctx error before first page")
	}
}

// TestExportCSVForwardsSortAndFilter is the regression for "export what I am
// looking at" not being true. The exporter built its own PageQuery from the table
// name alone, so sorting the grid or typing a WHERE fragment changed nothing about
// the file — and the status bar still reported the unfiltered row count as if it
// had. Asserting at the adapter boundary is the only place this is observable:
// by the time rows come back, a correct adapter and an ignored filter look alike.
func TestExportCSVForwardsSortAndFilter(t *testing.T) {
	conn := &fakeConn{cols: []db.Column{{Name: "id"}, {Name: "price"}}}
	var out bytes.Buffer
	_, err := ExportCSV(context.Background(), conn, "t", conn.cols,
		"price", db.SortDesc, "price > 10 AND id < 99", &out, nil)
	if err != nil {
		t.Fatalf("ExportCSV: %v", err)
	}
	if len(conn.queries) == 0 {
		t.Fatal("the adapter was never asked for rows")
	}
	first := conn.queries[0]
	if first.SortCol != "price" || first.SortDir != db.SortDesc {
		t.Errorf("the export asked to sort by %q/%v, want price/desc — the grid's sort was dropped", first.SortCol, first.SortDir)
	}
	if first.Filter != "price > 10 AND id < 99" {
		t.Errorf("the export passed filter %q, want the grid's — the filter was dropped", first.Filter)
	}
	// Every page must carry it, not just the first.
	for i, q := range conn.queries {
		if q.Filter != first.Filter || q.SortCol != first.SortCol {
			t.Errorf("page %d lost the sort/filter: %+v", i, q)
		}
	}
}

// TestExportCSVWithNoViewStateSendsNothing guards the default: an unsorted,
// unfiltered grid must not have a filter conjured for it, or a stale fragment
// would silently ride along.
func TestExportCSVWithNoViewStateSendsNothing(t *testing.T) {
	conn := &fakeConn{cols: []db.Column{{Name: "id"}}}
	var out bytes.Buffer
	if _, err := ExportCSV(context.Background(), conn, "t", conn.cols, "", db.SortNone, "", &out, nil); err != nil {
		t.Fatalf("ExportCSV: %v", err)
	}
	q := conn.queries[0]
	if q.SortCol != "" || q.SortDir != db.SortNone || q.Filter != "" {
		t.Errorf("an unfiltered grid produced a query with %q/%v/%q", q.SortCol, q.SortDir, q.Filter)
	}
}

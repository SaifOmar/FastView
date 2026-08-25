// Fake Conn for standalone UI development: deterministic generated data, no
// real database. Widgets and screens run against this from day one (agents.md
// §8: Agent C consumes mocks, not real DBs).
package theme

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"fastview/internal/db"
)

// FakeConn implements db.Conn over an in-memory generated catalog. All data is
// a pure function of (table, row, column) so paging/sorting is stable across
// instances — safe to construct one per test or per screen preview.
type FakeConn struct {
	rowsPerTable int
	tables       []fakeTable
}

type fakeTable struct {
	node db.Node
	cols []db.Column
}

var words = []string{
	"amber", "basalt", "cinder", "dune", "ember", "fjord", "garnet", "harbor",
	"indigo", "juniper", "kelp", "lagoon", "marble", "nectar", "opal", "pine",
	"quartz", "ridge", "slate", "tundra", "umber", "vellum", "willow", "zephyr",
}

// NewFakeConn returns a connection with rowsPerTable generated rows per table.
func NewFakeConn(rowsPerTable int) *FakeConn {
	if rowsPerTable <= 0 {
		rowsPerTable = 1000
	}
	f := &FakeConn{rowsPerTable: rowsPerTable}
	t := func(kind db.NodeKind, name string, cols ...db.Column) {
		f.tables = append(f.tables, fakeTable{
			node: db.Node{Kind: kind, Name: name, Columns: cols, EstRows: int64(rowsPerTable)},
			cols: cols,
		})
	}
	pk := func(name string) db.Column { return db.Column{Name: name, DBType: "INTEGER", IsPK: true} }
	col := func(name, typ string) db.Column { return db.Column{Name: name, DBType: typ} }
	null := func(name, typ string) db.Column {
		return db.Column{Name: name, DBType: typ, Nullable: true}
	}

	t(db.KindTable, "users",
		pk("id"), col("name", "TEXT"), null("email", "TEXT"),
		null("age", "INTEGER"), col("created_at", "TEXT"), null("avatar", "BLOB"),
	)
	t(db.KindTable, "orders",
		pk("id"), col("user_id", "INTEGER"), col("product", "TEXT"),
		col("qty", "INTEGER"), col("price", "REAL"), null("note", "TEXT"),
	)
	t(db.KindTable, "events",
		pk("id"), col("kind", "TEXT"), null("payload", "TEXT"), col("ts", "INTEGER"),
	)
	t(db.KindView, "v_recent_orders",
		col("id", "INTEGER"), col("user_id", "INTEGER"), col("product", "TEXT"),
	)
	t(db.KindIndex, "idx_users_email")
	t(db.KindIndex, "idx_orders_user_id")
	return f
}

// Catalog returns the generated nodes grouped Tables → Views → Indexes.
func (f *FakeConn) Catalog(ctx context.Context) ([]db.Node, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	out := make([]db.Node, 0, len(f.tables))
	for _, t := range f.tables {
		n := t.node
		n.Columns = append([]db.Column(nil), t.cols...)
		out = append(out, n)
	}
	return out, nil
}

// Count returns the per-table row count; unknown names error like a real adapter.
func (f *FakeConn) Count(ctx context.Context, table string) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("count: %w", err)
	}
	for _, t := range f.tables {
		if t.node.Name == table {
			return int64(f.rowsPerTable), nil
		}
	}
	return 0, fmt.Errorf("count: unknown table %q", table)
}

// Page deterministically generates the requested window of rows.
func (f *FakeConn) Page(ctx context.Context, q db.PageQuery) (*db.Page, error) {
	if q.Limit <= 0 {
		return nil, fmt.Errorf("page: limit must be > 0, got %d", q.Limit)
	}
	t := f.table(q.Table)
	if t == nil {
		return nil, fmt.Errorf("page: unknown table %q", q.Table)
	}
	if q.SortCol != "" && !hasColumn(t.cols, q.SortCol) {
		return nil, fmt.Errorf("page: unknown sort column %q on %q", q.SortCol, q.Table)
	}
	if err := validateFilter(q.Filter, t.cols); err != nil {
		return nil, fmt.Errorf("page: %w", err)
	}
	idx := make([]int, f.rowsPerTable)
	for i := range idx {
		idx[i] = i
	}
	if q.SortCol != "" && q.SortDir != db.SortNone {
		si, _ := colIndex(t.cols, q.SortCol)
		num := t.cols[si].DBType == "INTEGER" || t.cols[si].DBType == "REAL"
		keys := make(map[int]string, len(idx))
		for _, i := range idx {
			keys[i] = string(f.cell(t, i, si))
		}
		less := func(x, y int) bool {
			if num {
				fx, _ := strconv.ParseFloat(keys[x], 64)
				fy, _ := strconv.ParseFloat(keys[y], 64)
				return fx < fy
			}
			return keys[x] < keys[y]
		}
		sort.SliceStable(idx, func(a, b int) bool {
			if q.SortDir == db.SortDesc {
				a, b = b, a
			}
			return less(idx[a], idx[b])
		})
	}
	if q.Offset >= len(idx) {
		return &db.Page{Offset: q.Offset}, nil
	}
	end := min(q.Offset+q.Limit, len(idx))
	rows := make([][]byte, 0, end-q.Offset)
	for _, i := range idx[q.Offset:end] {
		cells := make([][]byte, len(t.cols))
		for c := range t.cols {
			cells[c] = f.cell(t, i, c)
		}
		// Interim encoding while the frozen contract keeps Rows [][]byte:
		// one row = its cells joined by '\t' (same convention as the copy-as-TSV
		// feature). Proposal to change Rows to [][][]byte filed in plans.md §6.
		rows = append(rows, bytes.Join(cells, []byte{'\t'}))
	}
	return &db.Page{Offset: q.Offset, Rows: rows}, ctx.Err()
}

// Close is a no-op; the fake holds no external resources.
func (f *FakeConn) Close() error { return nil }

// cell generates one value as a pure function of (table, row, column):
// hash → word pairs for text, numbers for numerics, NULL for ~1/5 nullable
// cells, and real bytes (length varies) for BLOB columns so the grid's blob
// rendering path gets exercised with genuine non-text data.
func (f *FakeConn) cell(t *fakeTable, row, c int) []byte {
	col := t.cols[c]
	if col.Nullable && hashByte(fmt.Sprintf("%s/%d/%s/null", t.node.Name, row, col.Name))%5 == 0 {
		return nil
	}
	key := fmt.Sprintf("%s/%d/%s", t.node.Name, row, col.Name)
	switch col.DBType {
	case "INTEGER":
		if col.IsPK {
			return []byte(fmt.Sprint(row + 1))
		}
		return []byte(fmt.Sprint(int(hashByte(key+".a"))%90 + 1))
	case "REAL":
		return []byte(fmt.Sprintf("%d.%02d", hashByte(key+".a")%250, hashByte(key+".b")%100))
	case "BLOB":
		n := 8 + int(hashByte(key+".len"))%56
		b := make([]byte, n)
		h := hash64(key)
		binary.BigEndian.PutUint64(b[:8], h)
		for i := 0; i < 8; i++ {
			if b[i] == '\t' || b[i] == '\n' || b[i] == '\r' {
				b[i] = '?'
			}
		}
		for i := 8; i < n; i++ {
			b[i] = hashByte(key + fmt.Sprint(i))
			// Interim TSV row encoding cannot carry raw separators inside a
			// BLOB; swap them out (binary-safe blobs arrive with [][][]byte).
			if b[i] == '\t' || b[i] == '\n' || b[i] == '\r' {
				b[i] = '?'
			}
		}
		return b
	default: // TEXT
		w1 := words[hash64(key)%uint64(len(words))]
		w2 := words[hash64(key+".2")%uint64(len(words))]
		return []byte(w1 + "." + w2 + "@" + key[strings.LastIndex(key, "/")+1:] + ".example")
	}
}

func (f *FakeConn) table(name string) *fakeTable {
	for i := range f.tables {
		if f.tables[i].node.Name == name || strings.HasSuffix(name, "."+f.tables[i].node.Name) {
			return &f.tables[i]
		}
	}
	return nil
}

// sqlKeywords are accepted anywhere in a filter fragment; any other
// identifier-like token must be a known column or the filter is rejected.
var sqlKeywords = map[string]bool{
	"AND": true, "OR": true, "NOT": true, "NULL": true, "IS": true,
	"LIKE": true, "IN": true, "BETWEEN": true, "GLOB": true, "ESCAPE": true,
	"TRUE": true, "FALSE": true, "EXISTS": true, "SELECT": true,
	"FROM": true, "WHERE": true, "CAST": true, "AS": true,
}

func validateFilter(filter string, cols []db.Column) error {
	if filter == "" {
		return nil
	}
	var bad []string
	for _, tok := range tokenize(stripQuoted(filter)) {
		if sqlKeywords[strings.ToUpper(tok)] {
			continue
		}
		if !identRe.MatchString(tok) {
			continue // numbers, LIKE patterns, other non-identifier debris
		}
		name := tok
		if i := strings.LastIndexAny(tok, "."); i >= 0 {
			name = tok[i+1:]
		}
		if hasColumn(cols, name) {
			continue
		}
		bad = append(bad, tok)
	}
	if len(bad) > 0 {
		return fmt.Errorf("unknown identifier(s) in filter: %s", strings.Join(bad, ", "))
	}
	return nil
}

var identRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)

// stripQuoted blanks out single/double-quoted string literals so their
// contents never reach identifier validation.
func stripQuoted(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inQ := rune(0)
	for _, r := range s {
		switch {
		case inQ != 0:
			if r == inQ {
				inQ = 0
			}
		case r == '\'' || r == '"':
			inQ = r
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// tokenize blanks out operators/parens, then keeps the remaining
// whitespace-separated identifiers and numbers.
func tokenize(s string) []string {
	return strings.Fields(strings.Map(func(r rune) rune {
		if strings.ContainsRune("()=<>!+-*/%,;", r) {
			return ' '
		}
		return r
	}, s))
}

func hasColumn(cols []db.Column, name string) bool {
	_, ok := colIndex(cols, name)
	return ok
}

func colIndex(cols []db.Column, name string) (int, bool) {
	for i, c := range cols {
		if strings.EqualFold(c.Name, name) {
			return i, true
		}
	}
	return -1, false
}

func hash64(key string) uint64 {
	sum := sha256.Sum256([]byte(key))
	return binary.BigEndian.Uint64(sum[:8])
}

func hashByte(key string) byte {
	return byte(hash64(key))
}

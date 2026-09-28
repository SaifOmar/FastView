// Fake Conn for standalone UI development: deterministic generated data, no
// real database. Widgets and screens run against this from day one (agents.md
// §8: Agent C consumes mocks, not real DBs).
package theme

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"fastview/internal/db"
)

// FakeConn implements db.Conn over an in-memory generated catalog. All data is
// a pure function of (table, row, column) so paging/sorting is stable across
// instances — safe to construct one per test or per screen preview.
type FakeConn struct {
	rowsPerTable int
	tables       []fakeTable

	// Write overlays (P5-C3). Keyed by table, row index and column index, so the
	// generator stays a pure function and a written-to fake is still
	// deterministic.
	mu       sync.Mutex
	overlays map[overlayKey][]byte
	deleted  map[string][]int

	// block/release hold a Page mid-flight so a test can act while a load is
	// genuinely in progress. Timing alone cannot do that: paging a generated
	// table finishes in a frame or two, so "export while loading" would race and
	// pass whether or not the scopes were isolated.
	block   chan struct{}
	release chan struct{}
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
	// "notes" has no NOT NULL column other than its key, so a row can be inserted
	// into it with nothing but the key's default. The other tables deliberately
	// have NOT NULL columns, so an insert into them is expected to be refused —
	// which is what lets the tests cover both halves of the insert path.
	t(db.KindTable, "notes",
		pk("id"), null("body", "TEXT"), null("tag", "TEXT"),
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
			// Deleted rows must not be counted, or the statusbar's total
			// disagrees with the stream after a delete.
			return int64(f.rowsPerTable - len(f.deleted[t.node.Name])), nil
		}
	}
	return 0, fmt.Errorf("count: unknown table %q", table)
}

// BlockPaging makes every Page block until ReleasePaging is called.
func (f *FakeConn) BlockPaging() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.block = make(chan struct{})
	f.release = make(chan struct{})
}

// ReleasePaging lets blocked pages proceed and stops blocking new ones.
func (f *FakeConn) ReleasePaging() {
	f.mu.Lock()
	rel := f.release
	f.block, f.release = nil, nil
	f.mu.Unlock()
	if rel != nil {
		close(rel)
	}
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
	f.mu.Lock()
	blk, rel := f.block, f.release
	f.mu.Unlock()
	if blk != nil {
		select {
		case <-rel:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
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
	// Paging walks the live set: deleted rows are skipped, so they vanish from
	// the stream and later rows shift up, exactly as a real DELETE would.
	live := make([]int, 0, len(idx))
	for _, i := range idx {
		if !f.isDeleted(t.node.Name, i) {
			live = append(live, i)
		}
	}
	if q.Offset >= len(live) {
		return &db.Page{Offset: q.Offset}, ctx.Err()
	}
	end := min(q.Offset+q.Limit, len(live))
	rows := make([][][]byte, 0, end-q.Offset)
	for _, i := range live[q.Offset:end] {
		cells := make([][]byte, len(t.cols))
		for c := range t.cols {
			cells[c] = f.cellAt(t, i, c) // nil = SQL NULL per contract
		}
		rows = append(rows, cells)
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
		binary.BigEndian.PutUint64(b[:8], hash64(key))
		for i := 8; i < n; i++ {
			b[i] = hashByte(key + fmt.Sprint(i))
		}
		return b // arbitrary bytes: rows-of-cells contract is binary-safe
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

// --- write side (P5-C3) -----------------------------------------------------
//
// The fake implements db.Writer so the inline editor, the confirm dialog and
// the whole write path are developable and testable without a real database —
// which is the point of the fake (agents.md §8: C consumes mocks, not real DBs).
//
// Writes are stored as an overlay on top of the generated data rather than
// mutating it, so the generator stays a pure function of (table, row, column)
// and a fake that has been written to is still deterministic.

type overlayKey struct {
	table string
	row   int
	col   int
}

// ensureOverlay initializes the write maps. Callers hold f.mu.
func (f *FakeConn) ensureOverlay() {
	if f.overlays == nil {
		f.overlays = map[overlayKey][]byte{}
	}
	if f.deleted == nil {
		f.deleted = map[string][]int{}
	}
}

// cellAt returns the effective value of one cell: the overlay if a write has
// touched it, otherwise the generated value.
func (f *FakeConn) cellAt(t *fakeTable, row, c int) []byte {
	if v, ok := f.overlays[overlayKey{t.node.Name, row, c}]; ok {
		return v
	}
	return f.cell(t, row, c)
}

// findRow locates a row by its primary key value, returning its index. The fake
// assigns PKs as row+1, so this is a lookup rather than a scan.
func (f *FakeConn) findRow(t *fakeTable, pkVal []byte) (int, error) {
	pk := -1
	for i, c := range t.cols {
		if c.IsPK {
			pk = i
			break
		}
	}
	if pk < 0 {
		return 0, fmt.Errorf("fake: table %q has no primary key", t.node.Name)
	}
	for r := 0; r < f.rowsPerTable; r++ {
		if string(f.cellAt(t, r, pk)) == string(pkVal) {
			return r, nil
		}
	}
	return 0, fmt.Errorf("fake: no row with %s = %q in %q", t.cols[pk].Name, pkVal, t.node.Name)
}

// colIndexOf resolves a column name to its index, mirroring the adapter's
// case-insensitive catalog lookup.
func (f *FakeConn) colIndexOf(t *fakeTable, name string) (int, error) {
	if i, ok := colIndex(t.cols, name); ok {
		return i, nil
	}
	return 0, fmt.Errorf("fake: column %q is not in %q", name, t.node.Name)
}

// editableRef resolves a table plus primary key, refusing what db.Editable
// refuses, so the fake exercises the same guards the real adapter does.
func (f *FakeConn) editableRef(table string) (*fakeTable, int, error) {
	t := f.table(table)
	if t == nil {
		return nil, 0, fmt.Errorf("fake: unknown table %q", table)
	}
	if _, ok := db.Editable(t.node); !ok {
		return nil, 0, fmt.Errorf("fake: %q has no single-column primary key", table)
	}
	for i, c := range t.cols {
		if c.IsPK {
			return t, i, nil
		}
	}
	return nil, 0, fmt.Errorf("fake: %q has no single-column primary key", table)
}

// UpdateCell overrides one cell, by row identity.
func (f *FakeConn) UpdateCell(ctx context.Context, table, pkCol string, pkVal []byte, col string, val []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("fake update: %w", err)
	}
	t, _, err := f.editableRef(table)
	if err != nil {
		return err
	}
	if _, err := f.colIndexOf(t, pkCol); err != nil {
		return fmt.Errorf("fake update: %w", err)
	}
	ci, err := f.colIndexOf(t, col)
	if err != nil {
		return fmt.Errorf("fake update: %w", err)
	}
	r, err := f.findRow(t, pkVal)
	if err != nil {
		return err
	}
	f.ensureOverlay()
	f.overlays[overlayKey{t.node.Name, r, ci}] = val
	return nil
}

// InsertRow appends an override for a new row, and extends the generated set by
// one so the row is actually visible in the next page.
func (f *FakeConn) InsertRow(ctx context.Context, table string, cols []string, vals [][]byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("fake insert: %w", err)
	}
	t, pkIdx, err := f.editableRef(table)
	if err != nil {
		return err
	}
	if len(cols) != len(vals) {
		return fmt.Errorf("fake insert: %d column names for %d values", len(cols), len(vals))
	}
	// The new row is the one past the end of the generated set.
	row := f.rowsPerTable
	supplied := make([]bool, len(t.cols))
	for i, name := range cols {
		ci, err := f.colIndexOf(t, name)
		if err != nil {
			return fmt.Errorf("fake insert: %w", err)
		}
		// A NULL for the primary key is not a constraint violation: on SQLite an
		// INTEGER PRIMARY KEY is a rowid alias and NULL assigns the next one, and
		// on Postgres the equivalent is letting the serial default fire. Only a
		// NOT NULL column the user has to supply blocks the insert.
		if !t.cols[ci].Nullable && !t.cols[ci].IsPK && vals[i] == nil {
			return fmt.Errorf("fake insert: %s is NOT NULL", t.cols[ci].Name)
		}
		supplied[ci] = true
	}
	// Anything not supplied keeps its generated value, so the fake behaves like a
	// table with defaults rather than one that nulls every omitted column.
	f.ensureOverlay()
	for i, name := range cols {
		ci, _ := f.colIndexOf(t, name)
		f.overlays[overlayKey{t.node.Name, row, ci}] = vals[i]
	}
	_ = pkIdx
	f.rowsPerTable++
	return nil
}

// DeleteRow records a tombstone so the row is skipped by Page, which is what a
// real delete looks like from the read path.
func (f *FakeConn) DeleteRow(ctx context.Context, table, pkCol string, pkVal []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("fake delete: %w", err)
	}
	t, _, err := f.editableRef(table)
	if err != nil {
		return err
	}
	if _, err := f.colIndexOf(t, pkCol); err != nil {
		return fmt.Errorf("fake delete: %w", err)
	}
	r, err := f.findRow(t, pkVal)
	if err != nil {
		return err
	}
	f.ensureOverlay()
	f.deleted[t.node.Name] = append(f.deleted[t.node.Name], r)
	return nil
}

// isDeleted reports whether a row index has been removed. Nil-map safe, so it
// works on a fresh fake that has never been written to.
func (f *FakeConn) isDeleted(table string, row int) bool {
	for _, r := range f.deleted[table] {
		if r == row {
			return true
		}
	}
	return false
}

var _ db.Writer = (*FakeConn)(nil)

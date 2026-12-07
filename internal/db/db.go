// Package db defines the frozen data-access contracts for FastView.
// Changes require the protocol in .docs/plans.md §6 (Contract Changelog).
package db

import "context"

type NodeKind uint8

const (
	KindTable NodeKind = iota
	KindView
	KindIndex
)

type Column struct {
	Name     string
	DBType   string // driver-native type name
	Nullable bool
	IsPK     bool
}

type TableStructure struct {
	Columns     []ColumnInfo
	Indexes     []IndexInfo
	ForeignKeys []ForeignKeyInfo
	DDL         string
}

type ColumnInfo struct {
	Name       string
	Type       string
	Nullable   bool
	PrimaryKey bool
	Default    string
}

type IndexInfo struct {
	Name       string
	Unique     bool
	Columns    []string
	Definition string
}

type ForeignKeyInfo struct {
	Column    string
	RefTable  string
	RefColumn string
	OnUpdate  string
	OnDelete  string
}

// Structurer is the optional schema-inspection side of a connection.
type Structurer interface {
	TableStructure(ctx context.Context, schema, name string) (TableStructure, error)
}

// Node is one sidebar entry in the catalog tree.
type Node struct {
	Kind    NodeKind
	Schema  string // "" for sqlite
	Name    string
	Columns []Column
	EstRows int64 // best effort; 0 = unknown
}

type SortDir uint8

const (
	SortNone SortDir = iota
	SortAsc
	SortDesc
)

type PageQuery struct {
	Table   string // "name" or "schema.name"
	Offset  int    // 0-based row offset (ignored when adapter uses keyset)
	Limit   int    // page size, e.g. 500
	SortCol string // MUST be a column from Catalog, else error
	SortDir SortDir
	Filter  string // raw WHERE fragment ("price > 10 AND ..."), "" = none

	// CursorValue carries the last-seen sort-key value for keyset
	// pagination (contract changelog 2026-08-26 #2). Empty = first page /
	// OFFSET fallback; adapters ignore it when the table has no PK or
	// SortCol is not the PK.
	CursorValue string
}

// Page is at most one page of rows. Callers page via the row cache.
type Page struct {
	Offset int
	Rows   [][][]byte // len(Rows) <= Limit; outer = row, inner = cells; nil cell = SQL NULL
}

// Conn is implemented by each backend adapter (sqlite, postgres).
// Implementations must honor ctx between pages at minimum and be safe
// for one logical reader; serialize internally where the driver requires it.
type Conn interface {
	Catalog(ctx context.Context) ([]Node, error)
	Count(ctx context.Context, table string) (int64, error) // exact; may be slow
	Page(ctx context.Context, q PageQuery) (*Page, error)
	Close() error
}

// Writer is the optional write side of a connection, added by the 2026-09-27
// changelog row. It is deliberately a separate interface rather than extra
// Conn methods: read-only adapters, the UI's dev fake, and the exporter's test
// double all satisfy Conn, and none of them should have to implement writes to
// compile. Callers assert for it and degrade to read-only when it is absent:
//
//	if w, ok := conn.(db.Writer); ok { ... }
//
// A row is addressed by its single-column primary key because Offset is a
// paging position, not a row identity — two pages can hold the same offset
// across a filter change, and a delete shifts every later row. Adapters must
// reject a table whose pkCol is not a catalog column of table, must quote
// identifiers per-dialect, and must parameterize every value. A nil val means
// SQL NULL; a non-nil zero-length val is the empty string.
type Writer interface {
	// UpdateCell sets col of the row identified by pkCol = pkVal. col and
	// pkCol are both catalog column names of table.
	UpdateCell(ctx context.Context, table, pkCol string, pkVal []byte, col string, val []byte) error
	// InsertRow appends one row. cols and vals are parallel; a nil entry in
	// vals is SQL NULL. Columns not supplied are left to the server so table
	// defaults still apply.
	InsertRow(ctx context.Context, table string, cols []string, vals [][]byte) error
	// DeleteRow removes the row identified by pkCol = pkVal.
	DeleteRow(ctx context.Context, table, pkCol string, pkVal []byte) error
}

// RowIdentity is a row's primary key: which column, and its value in that row.
// It is the only stable handle on a row — a page offset is a position, not an
// identity — so it is what every write is addressed by.
type RowIdentity struct {
	Col string
	Val []byte
}

// Identity reads the primary key out of a materialised row, given the columns
// and the single-column PK that Editable returned. ok is false when the row is
// too short to hold the key.
func Identity(pk Column, cols []Column, row [][]byte) (RowIdentity, bool) {
	for i, c := range cols {
		if c.Name != pk.Name {
			continue
		}
		if i >= len(row) {
			return RowIdentity{}, false
		}
		return RowIdentity{Col: c.Name, Val: row[i]}, true
	}
	return RowIdentity{}, false
}

// Editable reports the single-column primary key of a table node, and whether
// writes can be addressed through it.
//
// A node is not editable when it has no PK (views and indexes never do) or more
// than one: a composite key cannot be handled here, because the Postgres
// adapter drops multi-column PKs entirely (D7 is single-column) and SQLite's
// PRAGMA discards key order, so two IsPK columns are indistinguishable from a
// real composite key. Refusing is the honest answer; guessing would address the
// wrong row.
func Editable(n Node) (pk Column, ok bool) {
	if n.Kind != KindTable {
		return Column{}, false
	}
	var found Column
	count := 0
	for _, c := range n.Columns {
		if c.IsPK {
			found, count = c, count+1
		}
	}
	if count != 1 {
		return Column{}, false
	}
	return found, true
}

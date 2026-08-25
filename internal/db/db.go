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

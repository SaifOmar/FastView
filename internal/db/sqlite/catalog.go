package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"fastview/internal/db"
)

// QuoteIdent returns ident as a safely quoted SQLite identifier using
// the doubling convention ("a""b"). Centralized here per plans D6:
// quoting lives in adapters only.
func QuoteIdent(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

// Catalog lists user tables, then views, then indexes. Internal
// sqlite_* objects are excluded. EstRows is read from sqlite_stat1
// when ANALYZE has been run; 0 (= unknown) otherwise.
func (c *Conn) Catalog(ctx context.Context) ([]db.Node, error) {
	if c == nil || c.sq == nil {
		return nil, fmt.Errorf("catalog: connection closed")
	}

	type obj struct {
		name string
		typ  string // 'table' | 'view'
	}
	var objs []obj
	rows, err := c.sq.QueryContext(ctx,
		`SELECT name, type FROM sqlite_master
		 WHERE type IN ('table','view') AND name NOT LIKE 'sqlite_%'
		 ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("catalog: list tables: %w", err)
	}
	for rows.Next() {
		var o obj
		if err := rows.Scan(&o.name, &o.typ); err != nil {
			rows.Close()
			return nil, fmt.Errorf("catalog: scan table: %w", err)
		}
		objs = append(objs, o)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("catalog: iterate tables: %w", err)
	}
	rows.Close()

	rowCounts, err := c.stat1Counts(ctx)
	if err != nil {
		return nil, err
	}

	nodes := make([]db.Node, 0, len(objs))
	for _, o := range objs {
		cols, err := c.tableColumns(ctx, o.name)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, db.Node{
			Kind:    kindFor(o.typ),
			Name:    o.name,
			Columns: cols,
			EstRows: rowCounts[o.name],
		})
	}

	idxs, err := c.indexNodes(ctx)
	if err != nil {
		return nil, err
	}
	nodes = append(nodes, idxs...)
	return nodes, nil
}

func kindFor(typ string) db.NodeKind {
	if typ == "view" {
		return db.KindView
	}
	return db.KindTable
}

// tableColumns reads PRAGMA table_info; pk column order is ignored —
// any pk>0 marks IsPK (single-column PKs are the FastView paging case).
func (c *Conn) tableColumns(ctx context.Context, table string) ([]db.Column, error) {
	rows, err := c.sq.QueryContext(ctx, "PRAGMA table_info("+QuoteIdent(table)+")")
	if err != nil {
		return nil, fmt.Errorf("catalog %s: table_info: %w", table, err)
	}
	defer rows.Close()

	var cols []db.Column
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return nil, fmt.Errorf("catalog %s: scan column: %w", table, err)
		}
		cols = append(cols, db.Column{
			Name:     name,
			DBType:   ctype,
			Nullable: notnull == 0 && pk == 0, // INTEGER PRIMARY KEY is implicitly NOT NULL
			IsPK:     pk > 0,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog %s: iterate columns: %w", table, err)
	}
	return cols, nil
}

// indexNodes lists explicit user indexes (origin 'c'); internal
// auto-indexes (origin 'u'/'pk') are skipped to keep the tree clean.
func (c *Conn) indexNodes(ctx context.Context) ([]db.Node, error) {
	tables, err := c.userTables(ctx)
	if err != nil {
		return nil, err
	}
	var nodes []db.Node
	for _, t := range tables {
		rows, err := c.sq.QueryContext(ctx, "PRAGMA index_list("+QuoteIdent(t)+")")
		if err != nil {
			return nil, fmt.Errorf("catalog %s: index_list: %w", t, err)
		}
		for rows.Next() {
			var seq, unique int
			var name, origin string
			var partial int
			if err := rows.Scan(&seq, &name, &unique, &origin, &partial); err != nil {
				rows.Close()
				return nil, fmt.Errorf("catalog %s: scan index: %w", t, err)
			}
			if origin != "c" {
				continue
			}
			nodes = append(nodes, db.Node{Kind: db.KindIndex, Name: name})
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, fmt.Errorf("catalog %s: iterate indexes: %w", t, err)
		}
		rows.Close()
	}
	return nodes, nil
}

func (c *Conn) userTables(ctx context.Context) ([]string, error) {
	rows, err := c.sq.QueryContext(ctx,
		`SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("catalog: list tables for indexes: %w", err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("catalog: scan table name: %w", err)
		}
		names = append(names, n)
	}
	return names, rows.Err()
}

// stat1Counts parses sqlite_stat1 ("tbl idx? N" rows) into per-table row
// estimates. Missing table or no ANALYZE data simply yields no entries.
func (c *Conn) stat1Counts(ctx context.Context) (map[string]int64, error) {
	counts := map[string]int64{}
	rows, err := c.sq.QueryContext(ctx, `SELECT tbl, stat FROM sqlite_stat1`)
	if err != nil {
		// No ANALYZE has run / table absent: estimates stay unknown.
		return counts, nil
	}
	defer rows.Close()
	for rows.Next() {
		var tbl, stat string
		if err := rows.Scan(&tbl, &stat); err != nil {
			return counts, fmt.Errorf("catalog: scan sqlite_stat1: %w", err)
		}
		fields := strings.Fields(stat)
		if len(fields) > 0 {
			var n int64
			if _, err := fmt.Sscanf(fields[0], "%d", &n); err == nil {
				counts[tbl] = n
			}
		}
	}
	return counts, rows.Err()
}

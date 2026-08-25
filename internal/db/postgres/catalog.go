package postgres

import (
	"context"
	"fmt"

	"fastview/internal/db"
)

// systemSchemas are excluded from the sidebar catalog.
var systemSchemas = []string{"pg_catalog", "information_schema"}

// Catalog lists user tables and views with columns, PK flags, and
// reltuples-based row estimates. Index nodes are a SQLite-only sidebar
// concept (P1-B2); Postgres catalogs stop at tables/views per task scope.
func (c *Conn) Catalog(ctx context.Context) ([]db.Node, error) {
	if c == nil || c.pool == nil {
		return nil, fmt.Errorf("catalog: connection closed")
	}

	rows, err := c.pool.Query(ctx, `
		SELECT table_schema, table_name, table_type
		FROM information_schema.tables
		WHERE table_schema <> ALL($1)
		  AND table_type IN ('BASE TABLE', 'VIEW')
		ORDER BY table_schema, table_name`, systemSchemas)
	if err != nil {
		return nil, fmt.Errorf("catalog: list tables: %w", err)
	}
	type tbl struct {
		schema, name, typ string
	}
	var tables []tbl
	for rows.Next() {
		var t tbl
		if err := rows.Scan(&t.schema, &t.name, &t.typ); err != nil {
			rows.Close()
			return nil, fmt.Errorf("catalog: scan table: %w", err)
		}
		tables = append(tables, t)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("catalog: iterate tables: %w", err)
	}
	rows.Close()

	nodes := make([]db.Node, 0, len(tables))
	for _, t := range tables {
		cols, err := c.columns(ctx, t.schema, t.name)
		if err != nil {
			return nil, err
		}
		pkCols, err := c.primaryKeyCols(ctx, t.schema, t.name)
		if err != nil {
			return nil, err
		}
		for i := range cols {
			if pkCols[cols[i].Name] {
				cols[i].IsPK = true
			}
		}
		nodes = append(nodes, db.Node{
			Kind:    kindFor(t.typ),
			Schema:  t.schema,
			Name:    t.name,
			Columns: cols,
			EstRows: c.estRows(ctx, t.schema, t.name),
		})
	}
	return nodes, nil
}

func kindFor(tableType string) db.NodeKind {
	if tableType == "VIEW" {
		return db.KindView
	}
	return db.KindTable
}

func (c *Conn) columns(ctx context.Context, schema, table string) ([]db.Column, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT column_name, data_type, is_nullable
		FROM information_schema.columns
		WHERE table_schema = $1 AND table_name = $2
		ORDER BY ordinal_position`, schema, table)
	if err != nil {
		return nil, fmt.Errorf("catalog %s.%s: columns: %w", schema, table, err)
	}
	defer rows.Close()

	var cols []db.Column
	for rows.Next() {
		var name, dataType, nullable string
		if err := rows.Scan(&name, &dataType, &nullable); err != nil {
			return nil, fmt.Errorf("catalog %s.%s: scan column: %w", schema, table, err)
		}
		cols = append(cols, db.Column{
			Name:     name,
			DBType:   dataType,
			Nullable: nullable == "YES",
		})
	}
	return cols, rows.Err()
}

func (c *Conn) primaryKeyCols(ctx context.Context, schema, table string) (map[string]bool, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT kcu.column_name
		FROM information_schema.table_constraints tc
		JOIN information_schema.key_column_usage kcu
		  ON tc.constraint_name = kcu.constraint_name
		 AND tc.table_schema = kcu.table_schema
		WHERE tc.constraint_type = 'PRIMARY KEY'
		  AND tc.table_schema = $1 AND tc.table_name = $2`, schema, table)
	if err != nil {
		return nil, fmt.Errorf("catalog %s.%s: pk detection: %w", schema, table, err)
	}
	defer rows.Close()

	pks := map[string]bool{}
	for rows.Next() {
		var col string
		if err := rows.Scan(&col); err != nil {
			return nil, fmt.Errorf("catalog %s.%s: scan pk column: %w", schema, table, err)
		}
		pks[col] = true
	}
	return pks, rows.Err()
}

// estRows reads pg_class.reltuples; best effort by design — any error
// or missing row yields 0 (= unknown), never fails the catalog.
func (c *Conn) estRows(ctx context.Context, schema, table string) int64 {
	var n int64
	err := c.pool.QueryRow(ctx, `
		SELECT GREATEST(c.reltuples, 0)::bigint
		FROM pg_class cl
		JOIN pg_namespace ns ON ns.oid = cl.relnamespace
		WHERE ns.nspname = $1 AND cl.relname = $2`, schema, table).
		Scan(&n)
	if err != nil {
		return 0
	}
	return n
}

package postgres

import (
	"context"
	"fmt"
	"strings"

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

func (c *Conn) TableStructure(ctx context.Context, schema, name string) (db.TableStructure, error) {
	if c == nil || c.pool == nil {
		return db.TableStructure{}, fmt.Errorf("table structure: connection closed")
	}
	if schema == "" {
		schema = "public"
	}
	structure := db.TableStructure{}
	pkCols, err := c.primaryKeyCols(ctx, schema, name)
	if err != nil {
		return structure, fmt.Errorf("table structure %s.%s: primary key: %w", schema, name, err)
	}
	rows, err := c.pool.Query(ctx, `
		SELECT column_name, data_type, is_nullable, COALESCE(column_default, '')
		FROM information_schema.columns
		WHERE table_schema = $1 AND table_name = $2
		ORDER BY ordinal_position`, schema, name)
	if err != nil {
		return structure, fmt.Errorf("table structure %s.%s: columns: %w", schema, name, err)
	}
	for rows.Next() {
		var column db.ColumnInfo
		var nullable string
		if err := rows.Scan(&column.Name, &column.Type, &nullable, &column.Default); err != nil {
			rows.Close()
			return structure, fmt.Errorf("table structure %s.%s: scan column: %w", schema, name, err)
		}
		column.Nullable = nullable == "YES"
		column.PrimaryKey = pkCols[column.Name]
		structure.Columns = append(structure.Columns, column)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return structure, fmt.Errorf("table structure %s.%s: iterate columns: %w", schema, name, err)
	}
	rows.Close()
	if len(structure.Columns) == 0 {
		return structure, fmt.Errorf("table structure %s.%s: not found", schema, name)
	}

	rows, err = c.pool.Query(ctx, `
		SELECT kcu.column_name, ccu.table_name, ccu.column_name,
		       rc.update_rule, rc.delete_rule
		FROM information_schema.table_constraints tc
		JOIN information_schema.key_column_usage kcu
		  ON tc.constraint_catalog = kcu.constraint_catalog
		 AND tc.constraint_schema = kcu.constraint_schema
		 AND tc.constraint_name = kcu.constraint_name
		 AND tc.table_name = kcu.table_name
		JOIN information_schema.referential_constraints rc
		  ON tc.constraint_catalog = rc.constraint_catalog
		 AND tc.constraint_schema = rc.constraint_schema
		 AND tc.constraint_name = rc.constraint_name
		JOIN information_schema.constraint_column_usage ccu
		  ON tc.constraint_catalog = ccu.constraint_catalog
		 AND tc.constraint_schema = ccu.constraint_schema
		 AND tc.constraint_name = ccu.constraint_name
		JOIN information_schema.key_column_usage referenced_kcu
		  ON rc.unique_constraint_catalog = referenced_kcu.constraint_catalog
		 AND rc.unique_constraint_schema = referenced_kcu.constraint_schema
		 AND rc.unique_constraint_name = referenced_kcu.constraint_name
		 AND referenced_kcu.ordinal_position = kcu.position_in_unique_constraint
		 AND referenced_kcu.column_name = ccu.column_name
		WHERE tc.constraint_type = 'FOREIGN KEY'
		  AND tc.table_schema = $1 AND tc.table_name = $2
		ORDER BY kcu.ordinal_position`, schema, name)
	if err != nil {
		return structure, fmt.Errorf("table structure %s.%s: foreign keys: %w", schema, name, err)
	}
	for rows.Next() {
		var key db.ForeignKeyInfo
		if err := rows.Scan(&key.Column, &key.RefTable, &key.RefColumn, &key.OnUpdate, &key.OnDelete); err != nil {
			rows.Close()
			return structure, fmt.Errorf("table structure %s.%s: scan foreign key: %w", schema, name, err)
		}
		structure.ForeignKeys = append(structure.ForeignKeys, key)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return structure, fmt.Errorf("table structure %s.%s: iterate foreign keys: %w", schema, name, err)
	}
	rows.Close()

	rows, err = c.pool.Query(ctx, `
		SELECT indexname, indexdef
		FROM pg_indexes
		WHERE schemaname = $1 AND tablename = $2
		ORDER BY indexname`, schema, name)
	if err != nil {
		return structure, fmt.Errorf("table structure %s.%s: indexes: %w", schema, name, err)
	}
	for rows.Next() {
		var index db.IndexInfo
		if err := rows.Scan(&index.Name, &index.Definition); err != nil {
			rows.Close()
			return structure, fmt.Errorf("table structure %s.%s: scan index: %w", schema, name, err)
		}
		index.Unique = strings.HasPrefix(strings.ToUpper(index.Definition), "CREATE UNIQUE INDEX")
		structure.Indexes = append(structure.Indexes, index)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return structure, fmt.Errorf("table structure %s.%s: iterate indexes: %w", schema, name, err)
	}
	rows.Close()

	var objectType string
	err = c.pool.QueryRow(ctx, `
		SELECT table_type
		FROM information_schema.tables
		WHERE table_schema = $1 AND table_name = $2`, schema, name).Scan(&objectType)
	if err != nil {
		return structure, fmt.Errorf("table structure %s.%s: object type: %w", schema, name, err)
	}
	if objectType == "VIEW" {
		var definition string
		err = c.pool.QueryRow(ctx, `
			SELECT pg_get_viewdef(c.oid, true)
			FROM pg_class c
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = $1 AND c.relname = $2`, schema, name).Scan(&definition)
		if err != nil {
			return structure, fmt.Errorf("table structure %s.%s: view definition: %w", schema, name, err)
		}
		structure.DDL = "CREATE OR REPLACE VIEW " + quoteIdent(schema) + "." + quoteIdent(name) + " AS\n" + definition
		return structure, nil
	}

	lines := make([]string, 0, len(structure.Columns)+1)
	for _, column := range structure.Columns {
		line := "  " + quoteIdent(column.Name) + " " + column.Type
		if !column.Nullable {
			line += " NOT NULL"
		}
		if column.Default != "" {
			line += " DEFAULT " + column.Default
		}
		lines = append(lines, line)
	}
	if len(pkCols) > 0 {
		keys := make([]string, 0, len(pkCols))
		for _, column := range structure.Columns {
			if pkCols[column.Name] {
				keys = append(keys, quoteIdent(column.Name))
			}
		}
		lines = append(lines, "  PRIMARY KEY ("+strings.Join(keys, ", ")+")")
	}
	structure.DDL = "CREATE TABLE " + quoteIdent(schema) + "." + quoteIdent(name) + " (\n" + strings.Join(lines, ",\n") + "\n);"
	return structure, nil
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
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

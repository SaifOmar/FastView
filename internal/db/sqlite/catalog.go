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

func (c *Conn) TableStructure(ctx context.Context, schema, name string) (db.TableStructure, error) {
	if c == nil || c.sq == nil {
		return db.TableStructure{}, fmt.Errorf("table structure: connection closed")
	}
	if schema == "" {
		schema = "main"
	}
	structure := db.TableStructure{}
	rows, err := c.sq.QueryContext(ctx, "PRAGMA "+QuoteIdent(schema)+".table_info("+QuoteIdent(name)+")")
	if err != nil {
		return structure, fmt.Errorf("table structure %s.%s: table_info: %w", schema, name, err)
	}
	for rows.Next() {
		var cid, notnull, pk int
		var columnName, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &columnName, &columnType, &notnull, &defaultValue, &pk); err != nil {
			rows.Close()
			return structure, fmt.Errorf("table structure %s.%s: scan column: %w", schema, name, err)
		}
		column := db.ColumnInfo{Name: columnName, Type: columnType, Nullable: notnull == 0 && pk == 0, PrimaryKey: pk > 0}
		if defaultValue.Valid {
			column.Default = defaultValue.String
		}
		structure.Columns = append(structure.Columns, column)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return structure, fmt.Errorf("table structure %s.%s: iterate columns: %w", schema, name, err)
	}
	rows.Close()

	rows, err = c.sq.QueryContext(ctx, "PRAGMA "+QuoteIdent(schema)+".index_list("+QuoteIdent(name)+")")
	if err != nil {
		return structure, fmt.Errorf("table structure %s.%s: index_list: %w", schema, name, err)
	}
	type indexInfo struct {
		name   string
		unique bool
	}
	var indexes []indexInfo
	for rows.Next() {
		var seq, unique, partial int
		var indexName, origin string
		if err := rows.Scan(&seq, &indexName, &unique, &origin, &partial); err != nil {
			rows.Close()
			return structure, fmt.Errorf("table structure %s.%s: scan index: %w", schema, name, err)
		}
		indexes = append(indexes, indexInfo{name: indexName, unique: unique != 0})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return structure, fmt.Errorf("table structure %s.%s: iterate indexes: %w", schema, name, err)
	}
	rows.Close()
	for _, listed := range indexes {
		index := db.IndexInfo{Name: listed.name, Unique: listed.unique}
		indexRows, err := c.sq.QueryContext(ctx, "PRAGMA "+QuoteIdent(schema)+".index_info("+QuoteIdent(listed.name)+")")
		if err != nil {
			rows.Close()
			return structure, fmt.Errorf("table structure %s.%s: index_info %s: %w", schema, name, listed.name, err)
		}
		for indexRows.Next() {
			var seqno, cid int
			var columnName sql.NullString
			if err := indexRows.Scan(&seqno, &cid, &columnName); err != nil {
				indexRows.Close()
				rows.Close()
				return structure, fmt.Errorf("table structure %s.%s: scan index column: %w", schema, name, err)
			}
			if columnName.Valid {
				index.Columns = append(index.Columns, columnName.String)
			}
		}
		if err := indexRows.Err(); err != nil {
			indexRows.Close()
			rows.Close()
			return structure, fmt.Errorf("table structure %s.%s: iterate index columns: %w", schema, name, err)
		}
		indexRows.Close()
		var definition sql.NullString
		if err := c.sq.QueryRowContext(ctx, "SELECT sql FROM "+QuoteIdent(schema)+".sqlite_master WHERE type='index' AND name=?", listed.name).Scan(&definition); err != nil && err != sql.ErrNoRows {
			return structure, fmt.Errorf("table structure %s.%s: index sql %s: %w", schema, name, listed.name, err)
		}
		if definition.Valid {
			index.Definition = definition.String
		}
		structure.Indexes = append(structure.Indexes, index)
	}

	rows, err = c.sq.QueryContext(ctx, "PRAGMA "+QuoteIdent(schema)+".foreign_key_list("+QuoteIdent(name)+")")
	if err != nil {
		return structure, fmt.Errorf("table structure %s.%s: foreign_key_list: %w", schema, name, err)
	}
	for rows.Next() {
		var id, seq int
		var refTable, column, refColumn, onUpdate, onDelete, match string
		if err := rows.Scan(&id, &seq, &refTable, &column, &refColumn, &onUpdate, &onDelete, &match); err != nil {
			rows.Close()
			return structure, fmt.Errorf("table structure %s.%s: scan foreign key: %w", schema, name, err)
		}
		structure.ForeignKeys = append(structure.ForeignKeys, db.ForeignKeyInfo{
			Column: column, RefTable: refTable, RefColumn: refColumn,
			OnUpdate: onUpdate, OnDelete: onDelete,
		})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return structure, fmt.Errorf("table structure %s.%s: iterate foreign keys: %w", schema, name, err)
	}
	rows.Close()

	err = c.sq.QueryRowContext(ctx, "SELECT sql FROM "+QuoteIdent(schema)+".sqlite_master WHERE type IN ('table','view') AND name=?", name).Scan(&structure.DDL)
	if err != nil {
		return structure, fmt.Errorf("table structure %s.%s: ddl: %w", schema, name, err)
	}
	structure.DDL = formatCreateTable(structure.DDL)
	return structure, nil
}

func formatCreateTable(ddl string) string {
	if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(ddl)), "CREATE TABLE") {
		return ddl
	}
	open := strings.IndexByte(ddl, '(')
	close := strings.LastIndexByte(ddl, ')')
	if open < 0 || close <= open {
		return ddl
	}
	var parts []string
	start, depth := open+1, 0
	var quote byte
	for i := open + 1; i < close; i++ {
		ch := ddl[i]
		if quote != 0 {
			if ch == quote {
				if i+1 < close && ddl[i+1] == quote {
					i++
				} else {
					quote = 0
				}
			}
			continue
		}
		switch ch {
		case '\'', '"', '`':
			quote = ch
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(ddl[start:i]))
				start = i + 1
			}
		}
	}
	parts = append(parts, strings.TrimSpace(ddl[start:close]))
	if len(parts) == 0 {
		return ddl
	}
	for i := range parts {
		parts[i] = "  " + parts[i]
	}
	return strings.TrimSpace(ddl[:open+1]) + "\n" + strings.Join(parts, ",\n") + "\n" + ddl[close:]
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

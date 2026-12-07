package mysql

import (
	"context"
	"database/sql"
	"fastview/internal/db"
	"fmt"
)

func (c *Conn) Catalog(ctx context.Context) ([]db.Node, error) {
	if c == nil || c.sq == nil {
		return nil, fmt.Errorf("catalog: connection closed")
	}
	var schema string
	if e := c.sq.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&schema); e != nil {
		return nil, e
	}
	rows, e := c.sq.QueryContext(ctx, `SELECT TABLE_NAME, TABLE_TYPE, COALESCE(TABLE_ROWS,0) FROM information_schema.TABLES WHERE TABLE_SCHEMA=? ORDER BY TABLE_NAME`, schema)
	if e != nil {
		return nil, e
	}
	type obj struct {
		name, typ string
		rows      int64
	}
	var objs []obj
	for rows.Next() {
		var o obj
		if e = rows.Scan(&o.name, &o.typ, &o.rows); e != nil {
			rows.Close()
			return nil, e
		}
		objs = append(objs, o)
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return nil, e
	}
	rows.Close()
	nodes := make([]db.Node, 0, len(objs))
	for _, o := range objs {
		cols, _, e := c.pageSchema(ctx, schema+"."+o.name)
		if e != nil {
			return nil, e
		}
		kind := db.KindTable
		if o.typ == "VIEW" {
			kind = db.KindView
		}
		nodes = append(nodes, db.Node{Kind: kind, Schema: schema, Name: o.name, Columns: cols, EstRows: o.rows})
	}
	return nodes, nil
}
func (c *Conn) TableStructure(ctx context.Context, schema, name string) (db.TableStructure, error) {
	s := db.TableStructure{}
	if schema == "" {
		if e := c.sq.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&schema); e != nil {
			return s, e
		}
	}
	rows, e := c.sq.QueryContext(ctx, `SELECT COLUMN_NAME,COLUMN_TYPE,IS_NULLABLE,COLUMN_KEY,COALESCE(COLUMN_DEFAULT,'') FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=? AND TABLE_NAME=? ORDER BY ORDINAL_POSITION`, schema, name)
	if e != nil {
		return s, e
	}
	for rows.Next() {
		var col db.ColumnInfo
		var nullable, key string
		if e = rows.Scan(&col.Name, &col.Type, &nullable, &key, &col.Default); e != nil {
			rows.Close()
			return s, e
		}
		col.Nullable = nullable == "YES"
		col.PrimaryKey = key == "PRI"
		s.Columns = append(s.Columns, col)
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return s, e
	}
	rows.Close()
	if len(s.Columns) == 0 {
		return s, fmt.Errorf("table structure %s.%s: not found", schema, name)
	}
	rows, e = c.sq.QueryContext(ctx, `SELECT INDEX_NAME, NON_UNIQUE, COLUMN_NAME, SEQ_IN_INDEX FROM information_schema.STATISTICS WHERE TABLE_SCHEMA=? AND TABLE_NAME=? ORDER BY INDEX_NAME,SEQ_IN_INDEX`, schema, name)
	if e != nil {
		return s, e
	}
	indexes := map[string]int{}
	for rows.Next() {
		var n, col string
		var nonUnique, seq int
		if e = rows.Scan(&n, &nonUnique, &col, &seq); e != nil {
			rows.Close()
			return s, e
		}
		i, ok := indexes[n]
		if !ok {
			i = len(s.Indexes)
			indexes[n] = i
			s.Indexes = append(s.Indexes, db.IndexInfo{Name: n, Unique: nonUnique == 0})
		}
		s.Indexes[i].Columns = append(s.Indexes[i].Columns, col)
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return s, e
	}
	rows.Close()
	rows, e = c.sq.QueryContext(ctx, `SELECT k.COLUMN_NAME,k.REFERENCED_TABLE_NAME,k.REFERENCED_COLUMN_NAME,COALESCE(r.UPDATE_RULE,''),COALESCE(r.DELETE_RULE,'') FROM information_schema.KEY_COLUMN_USAGE k LEFT JOIN information_schema.REFERENTIAL_CONSTRAINTS r ON r.CONSTRAINT_SCHEMA=k.CONSTRAINT_SCHEMA AND r.CONSTRAINT_NAME=k.CONSTRAINT_NAME AND r.TABLE_NAME=k.TABLE_NAME WHERE k.TABLE_SCHEMA=? AND k.TABLE_NAME=? AND k.REFERENCED_TABLE_NAME IS NOT NULL ORDER BY k.ORDINAL_POSITION`, schema, name)
	if e != nil {
		return s, e
	}
	for rows.Next() {
		var k db.ForeignKeyInfo
		if e = rows.Scan(&k.Column, &k.RefTable, &k.RefColumn, &k.OnUpdate, &k.OnDelete); e != nil {
			rows.Close()
			return s, e
		}
		s.ForeignKeys = append(s.ForeignKeys, k)
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return s, e
	}
	rows.Close()
	var typ string
	e = c.sq.QueryRowContext(ctx, `SELECT TABLE_TYPE FROM information_schema.TABLES WHERE TABLE_SCHEMA=? AND TABLE_NAME=?`, schema, name).Scan(&typ)
	if e != nil {
		return s, e
	}
	if typ == "VIEW" {
		s.DDL, e = showCreate(ctx, c.sq, "SHOW CREATE VIEW "+QuoteIdent(schema)+"."+QuoteIdent(name))
		return s, e
	}
	s.DDL, e = showCreate(ctx, c.sq, "SHOW CREATE TABLE "+QuoteIdent(schema)+"."+QuoteIdent(name))
	return s, e
}
func showCreate(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, stmt string) (string, error) {
	rows, err := q.QueryContext(ctx, stmt)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return "", err
	}
	if len(cols) < 2 {
		return "", fmt.Errorf("unexpected SHOW CREATE result")
	}
	values := make([]sql.RawBytes, len(cols))
	ptrs := make([]any, len(cols))
	for i := range values {
		ptrs[i] = &values[i]
	}
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return "", err
		}
		return "", sql.ErrNoRows
	}
	if err := rows.Scan(ptrs...); err != nil {
		return "", err
	}
	return string(values[1]), nil
}

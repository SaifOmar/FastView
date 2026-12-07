package mysql

import (
	"context"
	"database/sql"
	"fastview/internal/db"
	"fmt"
	"strings"
	"time"
)

const StatementTimeout = 250 * time.Millisecond

func QuoteIdent(s string) string { return "`" + strings.ReplaceAll(s, "`", "``") + "`" }
func splitTable(s string) (string, string, error) {
	i := strings.LastIndex(s, ".")
	if i < 0 {
		return "", s, nil
	}
	if i == 0 || i == len(s)-1 {
		return "", "", fmt.Errorf("page: malformed table %q", s)
	}
	return s[:i], s[i+1:], nil
}

type pagePlan struct {
	SQL    string
	Args   []any
	Keyset bool
}

func buildPagePlan(q db.PageQuery, cols []db.Column, pk []string) (pagePlan, error) {
	if q.Limit <= 0 {
		return pagePlan{}, fmt.Errorf("page: limit must be > 0")
	}
	if q.Offset < 0 {
		return pagePlan{}, fmt.Errorf("page: offset must be >= 0")
	}
	schema, name, e := splitTable(q.Table)
	if e != nil {
		return pagePlan{}, e
	}
	known := map[string]bool{}
	for _, c := range cols {
		known[strings.ToLower(c.Name)] = true
	}
	sort := strings.TrimSpace(q.SortCol)
	if sort != "" && !known[strings.ToLower(sort)] {
		return pagePlan{}, fmt.Errorf("page: sort column %q is not a catalog column", sort)
	}
	if e := db.ValidateFilter(q.Filter, cols); e != nil {
		return pagePlan{}, e
	}
	dir := "ASC"
	if q.SortDir == db.SortDesc {
		dir = "DESC"
	} else if q.SortDir != db.SortNone && q.SortDir != db.SortAsc {
		return pagePlan{}, fmt.Errorf("page: invalid sort direction %d", q.SortDir)
	}
	if sort == "" && len(pk) == 1 {
		sort = pk[0]
	}
	keyset := q.CursorValue != "" && len(pk) == 1 && strings.EqualFold(sort, pk[0])
	if q.CursorValue != "" && !keyset {
		return pagePlan{}, fmt.Errorf("page: cursor requires sorting by single-column primary key")
	}
	table := QuoteIdent(name)
	if schema != "" {
		table = QuoteIdent(schema) + "." + table
	}
	sqlText := "SELECT * FROM " + table
	var conds []string
	args := []any{}
	if strings.TrimSpace(q.Filter) != "" {
		conds = append(conds, "("+q.Filter+")")
	}
	if keyset {
		op := ">"
		if dir == "DESC" {
			op = "<"
		}
		conds = append(conds, QuoteIdent(sort)+" "+op+" ?")
		args = append(args, q.CursorValue)
	}
	if len(conds) > 0 {
		sqlText += " WHERE " + strings.Join(conds, " AND ")
	}
	if sort != "" {
		sqlText += " ORDER BY " + QuoteIdent(sort) + " " + dir
	}
	sqlText += " LIMIT ?"
	args = append(args, q.Limit)
	if !keyset {
		sqlText += " OFFSET ?"
		args = append(args, q.Offset)
	}
	return pagePlan{SQL: sqlText, Args: args, Keyset: keyset}, nil
}
func (c *Conn) pageSchema(ctx context.Context, table string) ([]db.Column, []string, error) {
	schema, name, e := splitTable(table)
	if e != nil {
		return nil, nil, e
	}
	if schema == "" {
		e = c.sq.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&schema)
		if e != nil {
			return nil, nil, e
		}
	}
	rows, e := c.sq.QueryContext(ctx, `SELECT COLUMN_NAME, COLUMN_TYPE, IS_NULLABLE, COLUMN_KEY FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=? AND TABLE_NAME=? ORDER BY ORDINAL_POSITION`, schema, name)
	if e != nil {
		return nil, nil, e
	}
	defer rows.Close()
	var cols []db.Column
	var pks []string
	for rows.Next() {
		var n, t, nullable, key string
		if e = rows.Scan(&n, &t, &nullable, &key); e != nil {
			return nil, nil, e
		}
		cols = append(cols, db.Column{Name: n, DBType: t, Nullable: nullable == "YES", IsPK: key == "PRI"})
		if key == "PRI" {
			pks = append(pks, n)
		}
	}
	return cols, pks, rows.Err()
}
func (c *Conn) Page(ctx context.Context, q db.PageQuery) (*db.Page, error) {
	if c == nil || c.sq == nil {
		return nil, fmt.Errorf("page: connection closed")
	}
	ctx, cancel := context.WithTimeout(ctx, StatementTimeout)
	defer cancel()
	cols, pk, e := c.pageSchema(ctx, q.Table)
	if e != nil {
		return nil, e
	}
	p, e := buildPagePlan(q, cols, pk)
	if e != nil {
		return nil, e
	}
	rows, e := c.sq.QueryContext(ctx, p.SQL, p.Args...)
	if e != nil {
		return nil, fmt.Errorf("page %s: %w", q.Table, e)
	}
	defer rows.Close()
	names, e := rows.Columns()
	if e != nil {
		return nil, e
	}
	out := &db.Page{Offset: q.Offset}
	types, e := rows.ColumnTypes()
	if e != nil {
		return nil, e
	}
	binary := make([]bool, len(types))
	for i, t := range types {
		n := strings.ToUpper(t.DatabaseTypeName())
		binary[i] = strings.Contains(n, "BLOB") || strings.Contains(n, "BINARY")
	}
	for rows.Next() {
		vals := make([]sql.RawBytes, len(names))
		ptr := make([]any, len(names))
		for i := range vals {
			ptr[i] = &vals[i]
		}
		if e = rows.Scan(ptr...); e != nil {
			return nil, e
		}
		row := make([][]byte, len(vals))
		for i, v := range vals {
			if v != nil {
				row[i] = append([]byte(nil), v...)
				if !binary[i] {
					row[i] = []byte(string(row[i]))
				}
			}
		}
		out.Rows = append(out.Rows, row)
	}
	return out, rows.Err()
}
func (c *Conn) Count(ctx context.Context, table string) (int64, error) {
	schema, name, e := splitTable(table)
	if e != nil {
		return 0, e
	}
	tbl := QuoteIdent(name)
	if schema != "" {
		tbl = QuoteIdent(schema) + "." + tbl
	}
	var n int64
	e = c.sq.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+tbl).Scan(&n)
	return n, e
}

func binaryType(t string) bool {
	t = strings.ToUpper(t)
	return strings.Contains(t, "BLOB") || strings.Contains(t, "BINARY")
}

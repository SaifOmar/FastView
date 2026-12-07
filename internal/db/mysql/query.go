package mysql

import (
	"context"
	"database/sql"
	"fastview/internal/db"
	"fmt"
	"strings"
	"time"
)

func (c *Conn) Query(ctx context.Context, stmt string, rowCap int) ([]db.Column, [][][]byte, error) {
	if c == nil || c.sq == nil {
		return nil, nil, fmt.Errorf("query: connection closed")
	}
	if rowCap <= 0 {
		rowCap = 1
	}
	ctx, cancel := context.WithTimeout(ctx, StatementTimeout)
	defer cancel()
	tx, e := c.sq.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return nil, nil, e
	}
	defer tx.Rollback()
	rows, e := tx.QueryContext(ctx, stmt)
	if e != nil {
		return nil, nil, e
	}
	defer rows.Close()
	names, e := rows.Columns()
	if e != nil {
		return nil, nil, e
	}
	types, e := rows.ColumnTypes()
	if e != nil {
		return nil, nil, e
	}
	cols := make([]db.Column, len(names))
	binary := make([]bool, len(names))
	for i, n := range names {
		t := types[i].DatabaseTypeName()
		binary[i] = binaryType(t)
		cols[i] = db.Column{Name: n, DBType: t, Nullable: true}
	}
	out := [][][]byte{}
	for rows.Next() {
		vals := make([]sql.RawBytes, len(names))
		ptr := make([]any, len(names))
		for i := range vals {
			ptr[i] = &vals[i]
		}
		if e = rows.Scan(ptr...); e != nil {
			return nil, nil, e
		}
		row := make([][]byte, len(vals))
		for i, v := range vals {
			if v != nil {
				row[i] = append([]byte(nil), v...)
			}
		}
		out = append(out, row)
		if len(out) >= rowCap {
			break
		}
	}
	if e = rows.Err(); e != nil {
		return nil, nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, nil, e
	}
	return cols, out, nil
}
func (c *Conn) ExecSQL(ctx context.Context, stmt string) (int64, error) {
	res, e := c.sq.ExecContext(ctx, stmt)
	if e != nil {
		return 0, e
	}
	return res.RowsAffected()
}

var _ = strings.Builder{}
var _ = time.Second

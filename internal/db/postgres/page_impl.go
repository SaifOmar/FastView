package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"fastview/internal/db"
)

// pageTxOpts is the transaction shape for page queries; SET LOCAL
// statement_timeout requires an explicit transaction.
var pageTxOpts = pgx.TxOptions{}

// Count returns the exact row count. A schema-qualified name is quoted
// per part; anything else is treated as a bare table in search_path.
func (c *Conn) Count(ctx context.Context, table string) (int64, error) {
	if c == nil || c.pool == nil {
		return 0, fmt.Errorf("count: connection closed")
	}
	schema, name, err := splitQualified(table)
	if err != nil {
		return 0, fmt.Errorf("count: %w", err)
	}
	var n int64
	err = c.pool.QueryRow(ctx,
		"SELECT COUNT(*) FROM "+qualifyIdent(schema, name)).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count %s: %w", table, err)
	}
	return n, nil
}

// Page returns one page under the query's sort/filter.
//
// D7: keyset via single-column PK when the caller supplies CursorValue;
// OFFSET fallback otherwise. Every page runs inside its own transaction
// prefixed by SET LOCAL statement_timeout so a runaway query cannot pin
// the UI (plans §3.1, P1-B8). Cells come back as driver text bytes;
// SQL NULL becomes a nil cell.
func (c *Conn) Page(ctx context.Context, q db.PageQuery) (*db.Page, error) {
	if c == nil || c.pool == nil {
		return nil, fmt.Errorf("page: connection closed")
	}
	cols, pkCols, err := c.pageSchema(ctx, q.Table)
	if err != nil {
		return nil, err
	}
	plan, err := buildPagePlan(q, cols, pkCols, q.CursorValue)
	if err != nil {
		return nil, err
	}

	tx, err := c.pool.BeginTx(ctx, pageTxOpts)
	if err != nil {
		return nil, fmt.Errorf("page %s: begin tx: %w", q.Table, err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	if _, err := tx.Exec(ctx, TimeoutStatement()); err != nil {
		return nil, fmt.Errorf("page %s: set timeout: %w", q.Table, err)
	}

	args := make([]any, 0, 2)
	if plan.Keyset {
		args = append(args, plan.Cursor)
	}
	args = append(args, plan.Limit)

	rows, err := tx.Query(ctx, plan.SQL, args...)
	if err != nil {
		return nil, fmt.Errorf("page %s: %w", q.Table, err)
	}
	fields := rows.FieldDescriptions()
	page := &db.Page{Offset: q.Offset}
	for rows.Next() {
		vals := make([]any, len(fields))
		ptrs := make([]any, len(fields))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			rows.Close()
			return nil, fmt.Errorf("page %s: scan row: %w", q.Table, err)
		}
		row := make([][]byte, len(vals))
		for i, v := range vals {
			if v == nil {
				continue // NULL => nil cell
			}
			if b, ok := v.([]byte); ok {
				row[i] = b
				continue
			}
			row[i] = []byte(fmt.Sprintf("%v", v))
		}
		page.Rows = append(page.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("page %s: iterate: %w", q.Table, err)
	}
	rows.Close()

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("page %s: commit: %w", q.Table, err)
	}
	return page, nil
}

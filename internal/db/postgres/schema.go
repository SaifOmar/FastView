package postgres

import (
	"context"
	"fmt"
	"strings"

	"fastview/internal/db"
)

// pageSchema resolves columns + PK columns for a table, cached per
// table. Keyset planning needs both.
func (c *Conn) pageSchema(ctx context.Context, table string) ([]db.Column, []string, error) {
	c.colsMu.Lock()
	cached, ok := c.schemaCache[table]
	c.colsMu.Unlock()
	if ok {
		return cached.cols, cached.pk, nil
	}
	schema, name, err := splitQualified(table)
	if err != nil {
		return nil, nil, fmt.Errorf("page: %w", err)
	}

	colRows, err := c.pool.Query(ctx, `
		SELECT column_name, data_type
		FROM information_schema.columns
		WHERE table_schema = COALESCE(NULLIF($1, ''), current_schema()) AND table_name = $2
		ORDER BY ordinal_position`, schema, name)
	if err != nil {
		return nil, nil, fmt.Errorf("page %s: columns: %w", table, err)
	}
	var cols []db.Column
	for colRows.Next() {
		var cn, ct string
		if err := colRows.Scan(&cn, &ct); err != nil {
			colRows.Close()
			return nil, nil, fmt.Errorf("page %s: scan column: %w", table, err)
		}
		cols = append(cols, db.Column{Name: cn, DBType: ct})
	}
	colRows.Close()
	if len(cols) == 0 {
		return nil, nil, fmt.Errorf("page %s: table not found in catalog", table)
	}

	pkCols, err := c.primaryKeyCols(ctx, orDefault(schema, "public"), name)
	if err != nil {
		return nil, nil, fmt.Errorf("page %s: pk: %w", table, err)
	}

	entry := schemaEntry{cols: cols, pk: sortedKeys(pkCols)}
	if len(entry.pk) > 1 {
		// D7 supports single-column keyset only; multi-column PK falls
		// back to OFFSET by presenting no PK.
		entry.pk = nil
	}

	c.colsMu.Lock()
	c.schemaCache[table] = entry
	c.colsMu.Unlock()
	return entry.cols, entry.pk, nil
}

type schemaEntry struct {
	cols []db.Column
	pk   []string
}

func orDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

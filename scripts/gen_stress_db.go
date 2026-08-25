// Command gen_stress_db generates a large SQLite database for the
// P4-B1 stress benchmark (see .docs/bench.md).
//
// Usage:
//
//	go run ./scripts/gen_stress_db.go -rows 10000000 -out stress.db
//
// Schema is deliberately boring: one wide-ish table with a PK, two
// text columns, one numeric — enough to exercise cell conversion and
// paging without the generator dominating wall time.
package main

import (
	"database/sql"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	_ "modernc.org/sqlite"
)

func main() {
	rows := flag.Int64("rows", 10_000_000, "number of rows to generate")
	out := flag.String("out", "stress.db", "output database path")
	batch := flag.Int("batch", 2000, "rows per INSERT batch")
	flag.Parse()

	if err := run(*rows, *out, *batch); err != nil {
		log.Fatalf("gen_stress_db: %v", err)
	}
}

func run(rows int64, out string, batch int) error {
	_ = os.Remove(out)
	db, err := sql.Open("sqlite", out)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer db.Close()
	if _, err := db.Exec(`PRAGMA journal_mode=OFF; PRAGMA synchronous=OFF;`); err != nil {
		return fmt.Errorf("pragmas: %w", err)
	}
	if _, err := db.Exec(`CREATE TABLE big (
		id INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		category TEXT NOT NULL,
		amount REAL NOT NULL)`); err != nil {
		return fmt.Errorf("create: %w", err)
	}

	cats := []string{"alpha", "beta", "gamma", "delta"}
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	var inserted int64
	for inserted < rows {
		n := int64(batch)
		if inserted+n > rows {
			n = rows - inserted
		}
		var sb strings.Builder
		sb.WriteString(`INSERT INTO big (id, name, category, amount) VALUES `)
		args := make([]any, 0, n*4)
		for i := int64(0); i < n; i++ {
			if i > 0 {
				sb.WriteByte(',')
			}
			id := inserted + i + 1
			fmt.Fprintf(&sb, "(?,?,?,?)")
			args = append(args,
				id,
				fmt.Sprintf("item-%d", id),
				cats[id%int64(len(cats))],
				float64(id%100000)/100.0,
			)
		}
		if _, err := tx.Exec(sb.String(), args...); err != nil {
			return fmt.Errorf("insert at %d: %w", inserted, err)
		}
		inserted += n
		if inserted%(int64(batch)*50) == 0 {
			log.Printf("%d/%d rows", inserted, rows)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	log.Printf("done: %d rows -> %s", inserted, out)
	return nil
}

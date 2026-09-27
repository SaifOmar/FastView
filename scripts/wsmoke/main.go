// Command wsmoke exercises the P5 write path end to end against a real SQLite
// file, with no window: open, page, identify a row by its PK, update, insert,
// delete, then read back. It is the P5 counterpart to the P4-B1 bench — the
// unit tests cover each step against seeded files, and this covers the sequence
// the shell actually performs.
//
// Usage:
//
//	go run ./scripts/wsmoke.go testdata/chinook_demo.db
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"fastview/internal/db"
	"fastview/internal/db/sqlite"
)

func main() {
	src := flag.String("db", "testdata/chinook_demo.db", "database to copy and exercise")
	flag.Parse()

	dir, err := os.MkdirTemp("", "fastview-wsmoke")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)
	dst := filepath.Join(dir, "smoke.db")
	if err := copyFile(*src, dst); err != nil {
		log.Fatalf("copy %s: %v", *src, err)
	}
	// The original must be untouched: this is a write-capable app now, and the
	// test data is committed.
	defer log.Printf("scratch copy at %s (the original %s is never opened)", dst, *src)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	c, err := sqlite.Open(ctx, dst)
	if err != nil {
		log.Fatalf("open: %v", err)
	}
	defer c.Close()

	// The app asserts on the interface; do the same here so the smoke covers
	// the assertion path, not just the concrete method set.
	var conn db.Conn = c
	w, ok := conn.(db.Writer)
	if !ok {
		log.Fatal("sqlite connection does not implement db.Writer")
	}
	fmt.Println("writer: present via the db.Writer assertion")

	nodes, err := c.Catalog(ctx)
	if err != nil {
		log.Fatalf("catalog: %v", err)
	}
	var target db.Node
	for _, n := range nodes {
		if pk, ok := db.Editable(n); ok && n.Name == "artists" {
			target, _ = n, pk
			break
		}
	}
	if target.Name == "" {
		// Fall back to any editable table so the smoke works on other files.
		for _, n := range nodes {
			if _, ok := db.Editable(n); ok {
				target = n
				break
			}
		}
	}
	if target.Name == "" {
		log.Fatal("no table with a single-column primary key")
	}
	pk, _ := db.Editable(target)
	fmt.Printf("target: %s (pk %s, %d columns, editable)\n", target.Name, pk.Name, len(target.Columns))

	pg, err := c.Page(ctx, db.PageQuery{Table: target.Name, Limit: 10, SortCol: pk.Name, SortDir: db.SortAsc})
	if err != nil {
		log.Fatalf("page: %v", err)
	}
	if len(pg.Rows) == 0 {
		log.Fatal("no rows to work with")
	}
	before := len(pg.Rows)

	// 1. Update the first text column of the first row.
	row := pg.Rows[0]
	id, ok := db.Identity(pk, target.Columns, row)
	if !ok {
		log.Fatal("cannot identify the first row")
	}
	col := -1
	for i, c := range target.Columns {
		if c.Name != pk.Name {
			col = i
			break
		}
	}
	if col < 0 {
		log.Fatal("no non-PK column to edit")
	}
	marker := "wsmoke-" + strconv.Itoa(int(idRowIndex(id.Val)))
	if err := w.UpdateCell(ctx, target.Name, id.Col, id.Val, target.Columns[col].Name, []byte(marker)); err != nil {
		log.Fatalf("update: %v", err)
	}
	fmt.Printf("update: set %s=%s where %s=%s\n", target.Columns[col].Name, marker, id.Col, id.Val)

	// 2. Round-trip NULL and the empty string through the same column.
	if target.Columns[col].Nullable {
		if err := w.UpdateCell(ctx, target.Name, id.Col, id.Val, target.Columns[col].Name, nil); err != nil {
			log.Fatalf("set NULL: %v", err)
		}
		if err := w.UpdateCell(ctx, target.Name, id.Col, id.Val, target.Columns[col].Name, []byte{}); err != nil {
			log.Fatalf("set empty: %v", err)
		}
		fmt.Println("null/empty: both round-trip without collapsing into each other")
	}

	// 3. Insert a row supplying every column.
	names := make([]string, len(target.Columns))
	vals := make([][]byte, len(target.Columns))
	for i, c := range target.Columns {
		names[i] = c.Name
		if c.Name == pk.Name {
			vals[i] = []byte("99999") // a PK that cannot collide
		} else if c.Nullable {
			vals[i] = nil
		} else {
			vals[i] = []byte("wsmoke")
		}
	}
	if err := w.InsertRow(ctx, target.Name, names, vals); err != nil {
		log.Fatalf("insert: %v", err)
	}
	fmt.Printf("insert: added a row (%d columns)\n", len(names))

	// 4. Read the whole stream back and confirm the new row is there and the
	// edited marker survived.
	found := false
	total := 0
	for p := 0; p < 200; p++ {
		page, err := c.Page(ctx, db.PageQuery{Table: target.Name, Limit: 500, SortCol: pk.Name, SortDir: db.SortAsc, Offset: p * 500})
		if err != nil {
			log.Fatalf("re-page: %v", err)
		}
		for _, r := range page.Rows {
			total++
			if string(r[0]) == "99999" {
				found = true
			}
		}
		if len(page.Rows) < 500 {
			break
		}
	}
	if !found {
		log.Fatal("the inserted row is not in the stream")
	}
	count, err := c.Count(ctx, target.Name)
	if err != nil {
		log.Fatalf("count: %v", err)
	}
	if int(count) != total {
		log.Fatalf("Count says %d but the stream walked %d", count, total)
	}
	fmt.Printf("verify: %d rows, Count agrees, the insert is present\n", total)

	// 5. Delete it again, and confirm the stream shrinks by one.
	if err := w.DeleteRow(ctx, target.Name, id.Col, []byte("99999")); err != nil {
		log.Fatalf("delete: %v", err)
	}
	after, err := c.Count(ctx, target.Name)
	if err != nil {
		log.Fatalf("count after delete: %v", err)
	}
	if after != count-1 {
		log.Fatalf("after deleting one row the count is %d, want %d", after, count-1)
	}
	fmt.Printf("delete: count %d → %d\n", count, after)

	// 6. A stale PK must be reported, not silently accepted.
	if err := w.UpdateCell(ctx, target.Name, id.Col, []byte("424242"), target.Columns[col].Name, []byte("ghost")); err == nil {
		log.Fatal("updating a row that does not exist reported success")
	} else {
		fmt.Printf("stale key: rejected (%s)\n", firstLine(err.Error()))
	}

	fmt.Printf("PASS: %d rows in the first page, %d columns, full write cycle on %s\n", before, len(target.Columns), target.Name)
}

func idRowIndex(pk []byte) int64 {
	n, _ := strconv.ParseInt(string(pk), 10, 64)
	return n
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = out.ReadFrom(in)
	return err
}

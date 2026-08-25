package sqlite

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"fastview/internal/db"
)

// stressDBPath points at the database produced by
// `go run ./scripts/gen_stress_db.go`. Benchmarks and the report test
// skip silently when unset so normal CI is unaffected.
func stressDBPath() string { return os.Getenv("FASTVIEW_STRESS_DB") }

// benchPages caps the walked pages (sample) — a 10M-row table at page
// size 500 means 20k pages; a 500-page contiguous sample gives stable
// per-page numbers without a multi-minute run.
func benchPages(t *testing.T) int {
	t.Helper()
	if v := os.Getenv("FASTVIEW_BENCH_PAGES"); v != "" {
		n, err := strconv.Atoi(v)
		if err == nil && n > 0 {
			return n
		}
	}
	return 500
}

// TestStressBenchReport measures Page cold/warm latency through the
// RowCache and prints a summary for .docs/bench.md (P4-B1).
func TestStressBenchReport(t *testing.T) {
	path := stressDBPath()
	if path == "" {
		t.Skip("set FASTVIEW_STRESS_DB to run")
	}
	ctx := context.Background()

	c, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer c.Close()

	total, err := c.Count(ctx, "big")
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	pages := benchPages(t)

	// Cold pass: sequential paging straight through the adapter.
	var coldTotal time.Duration
	coldStart := time.Now()
	for p := 0; p < pages; p++ {
		pgStart := time.Now()
		if _, err := c.Page(ctx, db.PageQuery{
			Table: "big", Offset: p * db.PageSize, Limit: db.PageSize,
			SortCol: "id", SortDir: db.SortAsc,
		}); err != nil {
			t.Fatalf("cold page %d: %v", p, err)
		}
		coldTotal += time.Since(pgStart)
	}
	coldWall := time.Since(coldStart)

	// Cache sized to hold the whole sampled window so the warm pass
	// measures pure cache-hit latency (the G1 UI works on a bounded
	// viewport window; unbounded scroll is cold-pass territory).
	var dbHits atomic.Int64
	cache := db.NewRowCache(func(ctx context.Context, q db.PageQuery) (*db.Page, error) {
		dbHits.Add(1)
		return c.Page(ctx, q)
	}, pages+2*db.PrefetchRadius+1)
	key := db.CacheKey{ConnID: "stress", Table: "big", SortCol: "id", SortDir: db.SortAsc}

	// Fill pass (cold through cache): every Get misses exactly once.
	for p := 0; p < pages; p++ {
		if _, err := cache.Get(ctx, key, p); err != nil {
			t.Fatalf("cache fill %d: %v", p, err)
		}
	}
	fetchesAfterFill := dbHits.Load()

	// Warm pass: everything cached.
	warmStart := time.Now()
	var warmTotal time.Duration
	var maxWarm time.Duration
	for p := 0; p < pages; p++ {
		pgStart := time.Now()
		if _, err := cache.Get(ctx, key, p); err != nil {
			t.Fatalf("warm page %d: %v", p, err)
		}
		d := time.Since(pgStart)
		warmTotal += d
		if d > maxWarm {
			maxWarm = d
		}
	}
	warmWall := time.Since(warmStart)

	// Prefetch (+/-2) legitimately fetches neighbors no Get asked for,
	// so raw fetches exceed requested pages; report both honestly.
	fmt.Printf("STRESS-REPORT total_rows=%d page_size=%d sampled_pages=%d\n",
		total, db.PageSize, pages)
	fmt.Printf("STRESS-REPORT cold_wall=%s cold_avg_per_page=%s\n",
		coldWall.Round(time.Millisecond), (coldTotal / time.Duration(pages)).Round(time.Microsecond))
	fmt.Printf("STRESS-REPORT warm_wall=%s warm_avg_per_page=%s warm_max_single=%s\n",
		warmWall.Round(time.Millisecond), (warmTotal / time.Duration(pages)).Round(time.Microsecond), maxWarm.Round(time.Microsecond))
	fmt.Printf("STRESS-REPORT fill_gets=%d db_page_fetches_incl_prefetch=%d warm_pass_db_hits=%d\n",
		int64(pages), fetchesAfterFill, dbHits.Load()-fetchesAfterFill)
}

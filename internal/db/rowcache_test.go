package db

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

// countingFetcher serves deterministic pages and records every request.
type countingFetcher struct {
	mu       sync.Mutex
	calls    []int // offsets requested
	rows     int   // total rows across the fake table
	failOver int   // offsets >= this fail
}

func (f *countingFetcher) fetch(ctx context.Context, q PageQuery) (*Page, error) {
	f.mu.Lock()
	f.calls = append(f.calls, q.Offset)
	f.mu.Unlock()
	if f.failOver > 0 && q.Offset >= f.failOver {
		return nil, fmt.Errorf("fetch: simulated failure at %d", q.Offset)
	}
	if q.Offset >= f.rows {
		return &Page{Offset: q.Offset}, nil
	}
	end := q.Offset + q.Limit
	if end > f.rows {
		end = f.rows
	}
	n := (end - q.Offset) / 10
	if n == 0 {
		n = 1
	}
	rows := make([][][]byte, n)
	for i := range rows {
		rows[i] = [][]byte{{byte(q.Offset + i)}}
	}
	return &Page{Offset: q.Offset, Rows: rows}, nil
}

func (f *countingFetcher) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// settle waits until background prefetch activity stops changing the cache.
func settle(t *testing.T, c *RowCache) {
	t.Helper()
	stable := 0
	last := -1
	for i := 0; i < 200 && stable < 5; i++ {
		n := c.Len()
		if n == last {
			stable++
		} else {
			stable = 0
			last = n
		}
		time.Sleep(time.Millisecond)
	}
}

func key(table string) CacheKey {
	return CacheKey{ConnID: "c1", Table: table}
}

func TestRowCacheHitMiss(t *testing.T) {
	f := &countingFetcher{rows: 1000}
	c := NewRowCache(f.fetch, 8)
	k := key("t")

	p1, err := c.Get(context.Background(), k, 0)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if len(p1.Rows) == 0 || p1.Rows[0][0][0] != 0 {
		t.Fatalf("unexpected first page %+v", p1)
	}
	settle(t, c)
	firstFetches := f.callCount()

	// Hit: no new fetches beyond what prefetch already did.
	before := f.callCount()
	if _, err = c.Get(context.Background(), k, 0); err != nil {
		t.Fatalf("hit: %v", err)
	}
	if f.callCount() != before {
		t.Fatalf("cache hit caused refetch: %d -> %d", before, f.callCount())
	}
	// Prefetch warmed neighbors: total distinct fetches must be bounded by 1+2R.
	if firstFetches > 1+2*PrefetchRadius {
		t.Fatalf("initial fetch count %d exceeds page + radius %d", firstFetches, 1+2*PrefetchRadius)
	}
}

func TestRowCacheKeyIsolation(t *testing.T) {
	f := &countingFetcher{rows: 5000}
	c := NewRowCache(f.fetch, 16)
	kA := key("a")
	kB := CacheKey{ConnID: "c1", Table: "a", SortCol: "id", SortDir: SortDesc}

	if _, err := c.Get(context.Background(), kA, 0); err != nil {
		t.Fatalf("get A: %v", err)
	}
	if _, err := c.Get(context.Background(), kB, 0); err != nil {
		t.Fatalf("get B: %v", err)
	}
	if c.Len() < 2 {
		t.Fatalf("distinct streams must not collide; len=%d", c.Len())
	}
	c.Invalidate(kA)
	if c.Len() == 0 {
		t.Fatal("Invalidate(kA) wiped kB too")
	}
	c.InvalidateConn("c1")
	if c.Len() != 0 {
		t.Fatalf("InvalidateConn left %d entries", c.Len())
	}
}

func TestRowCacheLRUEviction(t *testing.T) {
	f := &countingFetcher{rows: 100000}
	capacity := 4
	c := NewRowCache(f.fetch, capacity)
	k := key("t")

	for i := 0; i < capacity*3; i++ {
		if _, err := c.Get(context.Background(), k, i); err != nil {
			t.Fatalf("get %d: %v", i, err)
		}
	}
	settle(t, c)
	if c.Len() > capacity {
		t.Fatalf("len=%d exceeds capacity=%d", c.Len(), capacity)
	}
	before := f.callCount()
	if _, err := c.Get(context.Background(), k, 0); err != nil {
		t.Fatalf("re-get evicted page: %v", err)
	}
	if f.callCount() == before {
		t.Fatal("page 0 should have been evicted and re-fetched")
	}
}

func TestRowCacheErrorPropagates(t *testing.T) {
	f := &countingFetcher{rows: 10, failOver: 500}
	c := NewRowCache(f.fetch, 4)
	if _, err := c.Get(context.Background(), key("t"), 5); err == nil {
		t.Fatal("expected error from failing page")
	}
	if _, err := c.Get(context.Background(), key("t"), -1); err == nil {
		t.Fatal("negative index must fail")
	}
}

func TestRowCacheSingleWriter(t *testing.T) {
	f := &countingFetcher{rows: 100000}
	c := NewRowCache(f.fetch, 32)
	k := key("t")

	var wg sync.WaitGroup
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _ = c.Get(context.Background(), k, i%8)
		}(i)
	}
	wg.Wait()
	if m := c.maxSeen.Load(); m > 1 {
		t.Fatalf("peak concurrent fetches = %d; single-writer rule violated", m)
	}
}

func TestRowCacheQueryShape(t *testing.T) {
	var mu sync.Mutex
	seen := map[int]PageQuery{} // offset -> query
	fetch := func(ctx context.Context, q PageQuery) (*Page, error) {
		mu.Lock()
		seen[q.Offset] = q
		mu.Unlock()
		return &Page{Offset: q.Offset}, nil
	}
	c := NewRowCache(fetch, 4)
	if _, err := c.Get(context.Background(), CacheKey{
		ConnID: "c9", Table: "items", SortCol: "price", SortDir: SortDesc, Filter: "price > 1",
	}, 3); err != nil {
		t.Fatalf("get: %v", err)
	}
	settle(t, c)
	mu.Lock()
	defer mu.Unlock()
	want := PageQuery{Table: "items", Offset: 3 * PageSize, Limit: PageSize,
		SortCol: "price", SortDir: SortDesc, Filter: "price > 1"}
	got, ok := seen[3*PageSize]
	if !ok {
		t.Fatalf("page 3 never fetched; saw offsets %v", keys(seen))
	}
	if got != want {
		t.Fatalf("query = %+v, want %+v", got, want)
	}
}

func keys(m map[int]PageQuery) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

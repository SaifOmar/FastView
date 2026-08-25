package db

import (
	"container/list"
	"context"
	"fmt"
	"sync"
	"sync/atomic"
)

// PageSize is the canonical page size shared by the RowCache and the
// CSV exporter (plans P1-B4).
const PageSize = 500

// PrefetchRadius is how many pages on each side of a requested page the
// cache warms in the background (plans P1-B4: ±2).
const PrefetchRadius = 2

// FetchFunc retrieves one page. Implementations must be safe for the
// serialized use RowCache makes of them (plans §3.4 single logical reader).
type FetchFunc func(ctx context.Context, q PageQuery) (*Page, error)

// CacheKey identifies a logical row stream: one connection's view of
// one table under one sort/filter. ConnID lets app-level connection
// switches invalidate wholesale.
type CacheKey struct {
	ConnID  string
	Table   string
	SortCol string
	SortDir SortDir
	Filter  string
}

type entryKey struct {
	k   CacheKey
	idx int
}

// RowCache is an LRU of pages with background neighbor prefetch.
//
// Concurrency follows plans §3.4: safe for ONE logical reader. All
// fetches — foreground or prefetch — serialize through an internal
// writer mutex, so the underlying Conn never sees parallel Page calls.
// A page fetch that misses runs under fetchMu while the LRU map runs
// under mu; Get callers block only on their own page, never on
// unrelated prefetches finishing first (prefetch re-checks the LRU
// after acquiring fetchMu and skips already-cached neighbors).
type RowCache struct {
	fetch    FetchFunc
	capacity int

	mu      sync.Mutex
	lru     *list.List // front = most recent; value = *entry
	entries map[entryKey]*list.Element

	fetchMu sync.Mutex // serializes all Page calls (single writer)

	inflight atomic.Int64 // diagnostic: currently running fetches
	maxSeen  atomic.Int64 // diagnostic: peak concurrent fetches (tests)
}

type entry struct {
	key entryKey
	pg  *Page
}

// NewRowCache builds a cache holding up to capacityPages pages (LRU
// evicted). capacity <= 0 falls back to 64.
func NewRowCache(fetch FetchFunc, capacityPages int) *RowCache {
	if capacityPages <= 0 {
		capacityPages = 64
	}
	return &RowCache{
		fetch:    fetch,
		capacity: capacityPages,
		lru:      list.New(),
		entries:  make(map[entryKey]*list.Element),
	}
}

// Get returns page idx of the stream identified by k. The returned
// *Page is shared and must be treated as read-only.
func (c *RowCache) Get(ctx context.Context, k CacheKey, idx int) (*Page, error) {
	if idx < 0 {
		return nil, fmt.Errorf("rowcache: negative page index %d", idx)
	}
	ek := entryKey{k, idx}
	c.mu.Lock()
	if el, ok := c.entries[ek]; ok {
		c.lru.MoveToFront(el)
		pg := el.Value.(*entry).pg
		c.mu.Unlock()
		go c.prefetch(k, idx)
		return pg, nil
	}
	c.mu.Unlock()

	pg, err := c.fetchSerialized(ctx, k, idx)
	if err != nil {
		return nil, err
	}
	c.store(ek, pg)
	go c.prefetch(k, idx)
	return pg, nil
}

func (c *RowCache) store(ek entryKey, pg *Page) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.entries[ek]; ok {
		c.lru.MoveToFront(el)
		el.Value.(*entry).pg = pg
		return
	}
	c.entries[ek] = c.lru.PushFront(&entry{key: ek, pg: pg})
	for c.lru.Len() > c.capacity {
		oldest := c.lru.Back()
		if oldest == nil {
			break
		}
		delete(c.entries, oldest.Value.(*entry).key)
		c.lru.Remove(oldest)
	}
}

func (c *RowCache) fetchSerialized(ctx context.Context, k CacheKey, idx int) (*Page, error) {
	c.fetchMu.Lock()
	defer c.fetchMu.Unlock()
	c.bumpConcurrency()
	q := PageQuery{
		Table:   k.Table,
		Offset:  idx * PageSize,
		Limit:   PageSize,
		SortCol: k.SortCol,
		SortDir: k.SortDir,
		Filter:  k.Filter,
	}
	return c.fetch(ctx, q)
}

func (c *RowCache) bumpConcurrency() {
	n := c.inflight.Add(1)
	for {
		max := c.maxSeen.Load()
		if n <= max || c.maxSeen.CompareAndSwap(max, n) {
			break
		}
	}
	defer c.inflight.Add(-1)
}

// prefetch warms ±PrefetchRadius neighbors best-effort. It skips pages
// already cached (re-checked under fetchMu to avoid duplicate work) and
// swallows errors — a failed warm is invisible until a real Get needs it.
func (c *RowCache) prefetch(k CacheKey, around int) {
	for d := -PrefetchRadius; d <= PrefetchRadius; d++ {
		if d == 0 {
			continue
		}
		idx := around + d
		if idx < 0 {
			continue
		}
		ek := entryKey{k, idx}
		c.mu.Lock()
		_, ok := c.entries[ek]
		c.mu.Unlock()
		if ok {
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		pg, err := c.fetchSerialized(ctx, k, idx)
		cancel()
		if err != nil {
			return // stop warming on failure; serialized writer keeps order
		}
		c.store(ek, pg)
	}
}

// Invalidate drops every cached page for one stream key.
func (c *RowCache) Invalidate(k CacheKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for ek, el := range c.entries {
		if sameStream(ek.k, k) {
			c.lru.Remove(el)
			delete(c.entries, ek)
		}
	}
}

// InvalidateConn drops every cached page belonging to connID — used when
// a connection closes or the user switches tables away en masse.
func (c *RowCache) InvalidateConn(connID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for ek, el := range c.entries {
		if ek.k.ConnID == connID {
			c.lru.Remove(el)
			delete(c.entries, ek)
		}
	}
}

func sameStream(a, b CacheKey) bool {
	return a.ConnID == b.ConnID && a.Table == b.Table &&
		a.SortDir == b.SortDir && a.SortCol == b.SortCol && a.Filter == b.Filter
}

// Len reports the number of cached pages (test/diagnostic aid).
func (c *RowCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lru.Len()
}

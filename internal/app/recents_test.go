package app

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestRecentsMissingFileIsEmpty(t *testing.T) {
	r, err := loadRecentsFrom(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if n := len(r.List()); n != 0 {
		t.Fatalf("want empty, got %d", n)
	}
}

func TestRecentsCorruptFileStartsFresh(t *testing.T) {
	p := filepath.Join(t.TempDir(), "recents.json")
	os.WriteFile(p, []byte("{not json"), 0o600)
	r, err := loadRecentsFrom(p)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(r.List()) != 0 {
		t.Fatal("corrupt store should start fresh")
	}
}

func TestRecentsDedupeMovesToFront(t *testing.T) {
	r := &Recents{}
	r.Add("sqlite", "/a.db", "a")
	r.Add("sqlite", "/b.db", "b")
	r.Add("postgres", "host=db1", "db1")
	r.Add("sqlite", "/a.db", "a-renamed")

	got := r.List()
	if len(got) != 3 {
		t.Fatalf("want 3 entries after dedupe, got %d", len(got))
	}
	first := got[0]
	if first.Path != "/a.db" || first.Label != "a-renamed" {
		t.Fatalf("dedupe should move /a.db to front with new label, got %+v", first)
	}
}

func TestRecentsCapAtTen(t *testing.T) {
	r := &Recents{}
	for i := 0; i < 25; i++ {
		r.Add("sqlite", string(rune('a'+i%26))+string(rune('0'+i/26)), "")
	}
	if got := len(r.List()); got != maxRecents {
		t.Fatalf("cap: want %d, got %d", maxRecents, got)
	}
}

func TestRecentsSaveLoadRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "recents.json")
	r := &Recents{}
	r.Add("postgres", "host=/tmp/pg port=5432", "local")
	r.Add("sqlite", "/data/chinook.db", "chinook")
	if err := r.saveTo(p); err != nil {
		t.Fatalf("save: %v", err)
	}

	loaded, err := loadRecentsFrom(p)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	want := loaded.List()
	got := r.List()
	if len(got) != len(want) {
		t.Fatalf("round trip size mismatch: %d vs %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("entry %d mismatch: %+v vs %+v", i, got[i], want[i])
		}
	}
}

func TestRecentsConcurrentUse(t *testing.T) {
	r := &Recents{}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				r.Add("sqlite", "db", "")
				r.List()
			}
		}(i)
	}
	wg.Wait()
	if len(r.List()) != 1 {
		t.Fatal("concurrent adds of same entry should dedupe to one")
	}
}

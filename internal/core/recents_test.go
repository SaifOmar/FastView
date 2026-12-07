package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStructuredPostgresRecentsWithPipes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recents.json")
	r, err := loadRecentsFrom(path)
	if err != nil {
		t.Fatalf("loadRecentsFrom: %v", err)
	}

	r.Add(RecentEntry{
		Kind:     "postgres",
		Label:    "db|prod/app|main",
		Host:     "db|prod",
		Port:     5433,
		Database: "app|main",
		User:     "user|admin",
		SSLMode:  "require",
	})
	r.Add(RecentEntry{
		Kind:  "sqlite",
		Path:  "/tmp/test.db",
		Label: "test.db",
	})
	r.Add(RecentEntry{
		Kind:     "postgres",
		Label:    "db|prod/app|main",
		Host:     "db|prod",
		Port:     5433,
		Database: "app|main",
		User:     "user|admin",
		SSLMode:  "require",
	})

	if err := r.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if strings.Contains(string(raw), "password") {
		t.Fatalf("recents.json must never store password: %s", string(raw))
	}

	reloaded, err := loadRecentsFrom(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	items := reloaded.List()
	if len(items) != 2 {
		t.Fatalf("got %d entries, want 2: %+v", len(items), items)
	}
	pg := items[0]
	if pg.Kind != "postgres" || pg.Host != "db|prod" || pg.Port != 5433 || pg.Database != "app|main" || pg.User != "user|admin" || pg.SSLMode != "require" {
		t.Fatalf("unexpected postgres recent: %+v", pg)
	}
	if items[1].Kind != "sqlite" || items[1].Path != "/tmp/test.db" {
		t.Fatalf("unexpected sqlite recent: %+v", items[1])
	}
}

func TestLegacyPipeDelimitedPostgresMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recents.json")
	legacy := `[{"kind":"postgres","path":"localhost|5432|mydb|alice","label":"localhost/mydb"}]`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	r, err := loadRecentsFrom(path)
	if err != nil {
		t.Fatalf("loadRecentsFrom: %v", err)
	}
	items := r.List()
	if len(items) != 1 {
		t.Fatalf("got %d items, want 1", len(items))
	}
	pg := items[0]
	if pg.Host != "localhost" || pg.Port != 5432 || pg.Database != "mydb" || pg.User != "alice" || pg.SSLMode != "prefer" || pg.Path != "" {
		t.Fatalf("unexpected migrated entry: %+v", pg)
	}
}

func TestMySQLRecentPersistsWithoutPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recents.json")
	r, err := loadRecentsFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	r.Add(RecentEntry{Kind: "mysql", Label: "alice@db/app", MySQL: &MySQLParams{Host: "db", Port: 3307, Database: "app", User: "alice", Password: "secret", TLS: "skip-verify"}})
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "secret") {
		t.Fatal("password persisted")
	}
	loaded, err := loadRecentsFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	got := loaded.List()[0].MySQL
	if got.Host != "db" || got.Port != 3307 || got.TLS != "skip-verify" || got.Password != "" {
		t.Fatalf("recent = %+v", got)
	}
}

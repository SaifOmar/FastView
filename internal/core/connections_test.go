package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSavedConnectionsSaveReloadUpdateDeleteWithoutPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "connections.json")
	connections, err := loadConnectionsFrom(path)
	if err != nil {
		t.Fatalf("loadConnectionsFrom: %v", err)
	}

	items, err := connections.Save(SavedConnection{
		Name:   "  Production  ",
		Driver: "postgres",
		Postgres: &PostgresParams{
			Host: "db.example.test", Port: 5433, Database: "app", User: "alice", Password: "plaintext-secret", SSLMode: "require",
		},
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if len(items) != 1 || items[0].Name != "Production" || items[0].ID == "" {
		t.Fatalf("unexpected saved connections: %+v", items)
	}
	id := items[0].ID

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if strings.Contains(string(raw), "plaintext-secret") || strings.Contains(string(raw), `"password"`) {
		t.Fatalf("connections.json contains a password: %s", raw)
	}

	reloaded, err := loadConnectionsFrom(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	items = reloaded.List()
	if len(items) != 1 || items[0].Postgres == nil || items[0].Postgres.Host != "db.example.test" || items[0].Postgres.Port != 5433 || items[0].Postgres.Database != "app" || items[0].Postgres.User != "alice" || items[0].Postgres.SSLMode != "require" || items[0].Postgres.Password != "" {
		t.Fatalf("unexpected reloaded connection: %+v", items)
	}

	items, err = reloaded.Save(SavedConnection{
		ID: id, Name: "Production DB", Driver: "postgres",
		Postgres: &PostgresParams{Host: "db2.example.test", Port: 5432, Database: "app2", User: "bob", Password: "updated-secret"},
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if len(items) != 1 || items[0].ID != id || items[0].Name != "Production DB" || items[0].Postgres.Host != "db2.example.test" {
		t.Fatalf("connection was not updated: %+v", items)
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile after update: %v", err)
	}
	if strings.Contains(string(raw), "updated-secret") || strings.Contains(string(raw), `"password"`) {
		t.Fatalf("updated connections.json contains a password: %s", raw)
	}

	items, err = reloaded.Delete(id)
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("got %d connections after delete, want 0", len(items))
	}
}

func TestSavedSQLiteConnection(t *testing.T) {
	connections, err := loadConnectionsFrom(filepath.Join(t.TempDir(), "connections.json"))
	if err != nil {
		t.Fatal(err)
	}
	items, err := connections.Save(SavedConnection{Name: "Demo", Driver: "sqlite", Path: "/tmp/demo.db"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Driver != "sqlite" || items[0].Path != "/tmp/demo.db" || items[0].Postgres != nil {
		t.Fatalf("unexpected SQLite connection: %+v", items)
	}
}

func TestMySQLConnectionPasswordNeverSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "connections.json")
	c := &Connections{path: path}
	items, err := c.Save(SavedConnection{Name: "Local", Driver: "mysql", MySQL: &MySQLParams{Host: "localhost", Port: 3306, Database: "app", User: "alice", Password: "secret", TLS: "preferred"}})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "secret") {
		t.Fatal("password persisted")
	}
	if len(items) != 1 || items[0].MySQL == nil || items[0].MySQL.Password != "" {
		t.Fatalf("items = %+v", items)
	}
	loaded, err := loadConnectionsFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	got := loaded.List()[0].MySQL
	if got == nil || got.Host != "localhost" || got.TLS != "preferred" || got.Password != "" {
		t.Fatalf("loaded MySQL params = %+v", got)
	}
}

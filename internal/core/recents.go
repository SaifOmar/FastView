package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

type PostgresParams struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Database string `json:"database"`
	User     string `json:"user"`
	Password string `json:"-"`
	SSLMode  string `json:"sslMode,omitempty"`
}

type MySQLParams struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Database string `json:"database"`
	User     string `json:"user"`
	Password string `json:"-"`
	TLS      string `json:"tls,omitempty"`
}

type RecentEntry struct {
	Kind     string       `json:"kind"` // "sqlite" | "postgres" | "mysql"
	Path     string       `json:"path,omitempty"`
	Label    string       `json:"label,omitempty"`
	Host     string       `json:"host,omitempty"`
	Port     int          `json:"port,omitempty"`
	Database string       `json:"database,omitempty"`
	User     string       `json:"user,omitempty"`
	SSLMode  string       `json:"sslMode,omitempty"`
	MySQL    *MySQLParams `json:"mysql,omitempty"`
}

const maxRecents = 10

type Recents struct {
	mu    sync.Mutex
	path  string
	items []RecentEntry
}

func LoadRecents() (*Recents, error) {
	dir, err := configDir()
	if err != nil {
		return nil, err
	}
	return loadRecentsFrom(filepath.Join(dir, "recents.json"))
}

func loadRecentsFrom(path string) (*Recents, error) {
	r := &Recents{path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &r.items); err != nil {
		return r, nil
	}
	for i := range r.items {
		it := &r.items[i]
		if it.Kind == "postgres" && it.Host == "" && it.Database == "" && it.Path != "" {
			parts := strings.SplitN(it.Path, "|", 4)
			if len(parts) == 4 {
				it.Host = parts[0]
				it.Port, _ = strconv.Atoi(parts[1])
				it.Database = parts[2]
				it.User = parts[3]
				if it.SSLMode == "" {
					it.SSLMode = "prefer"
				}
				it.Path = ""
			}
		}
	}
	if len(r.items) > maxRecents {
		r.items = r.items[:maxRecents]
	}
	return r, nil
}

func (r *Recents) List() []RecentEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]RecentEntry, len(r.items))
	copy(out, r.items)
	return out
}

func (r *Recents) Add(entry RecentEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if entry.Kind == "postgres" || entry.Kind == "mysql" {
		entry.Path = ""
		if entry.MySQL != nil {
			p := *entry.MySQL
			p.Password = ""
			entry.MySQL = &p
		}
	}
	filtered := r.items[:0]
	for _, it := range r.items {
		if !sameRecent(it, entry) {
			filtered = append(filtered, it)
		}
	}
	r.items = append([]RecentEntry{entry}, filtered...)
	if len(r.items) > maxRecents {
		r.items = r.items[:maxRecents]
	}
}

func sameRecent(a, b RecentEntry) bool {
	if a.Kind != b.Kind {
		return false
	}
	if a.Kind == "postgres" {
		return a.Host == b.Host && a.Port == b.Port && a.Database == b.Database && a.User == b.User && a.SSLMode == b.SSLMode
	}
	if a.Kind == "mysql" {
		if a.MySQL == nil || b.MySQL == nil {
			return a.MySQL == nil && b.MySQL == nil
		}
		return *a.MySQL == *b.MySQL
	}
	return a.Path == b.Path
}

func (r *Recents) Save() error {
	target := r.path
	if target == "" {
		dir, err := configDir()
		if err != nil {
			return err
		}
		target = filepath.Join(dir, "recents.json")
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	r.mu.Lock()
	data, err := json.MarshalIndent(r.items, "", "  ")
	r.mu.Unlock()
	if err != nil {
		return err
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

func configDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "fastview"), nil
}

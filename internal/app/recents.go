package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// Recent is one entry in the open-recents list.
type Recent struct {
	Kind  string `json:"kind"` // "sqlite" | "postgres"
	Path  string `json:"path"` // file path or conn identifier
	Label string `json:"label,omitempty"`
}

const maxRecents = 10

// Recents is a thread-safe, persisted most-recently-used list of opened
// datasources, capped at maxRecents.
type Recents struct {
	mu    sync.Mutex
	items []Recent
}

// LoadRecents reads the store from defaultPath(); a missing file yields an
// empty list, not an error.
func LoadRecents() (*Recents, error) {
	p, err := defaultRecentsPath()
	if err != nil {
		return nil, err
	}
	return loadRecentsFrom(p)
}

func loadRecentsFrom(path string) (*Recents, error) {
	r := &Recents{}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &r.items); err != nil {
		// Corrupt store: start fresh rather than failing the app.
		return r, nil
	}
	if len(r.items) > maxRecents {
		r.items = r.items[:maxRecents]
	}
	return r, nil
}

// List returns a copy of the entries, newest first.
func (r *Recents) List() []Recent {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Recent, len(r.items))
	copy(out, r.items)
	return out
}

// Add moves-to-front (or inserts) the entry identified by kind+path and
// truncates to the cap. Callers must Save to persist.
func (r *Recents) Add(kind, path, label string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry := Recent{Kind: kind, Path: path, Label: label}
	filtered := r.items[:0]
	for _, it := range r.items {
		if it.Kind != kind || it.Path != path {
			filtered = append(filtered, it)
		}
	}
	r.items = append([]Recent{entry}, filtered...)
	if len(r.items) > maxRecents {
		r.items = r.items[:maxRecents]
	}
}

// Save persists atomically (write temp + rename) so a crash never corrupts
// the store.
func (r *Recents) Save() error {
	p, err := defaultRecentsPath()
	if err != nil {
		return err
	}
	return r.saveTo(p)
}

func (r *Recents) saveTo(path string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(r.items, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func defaultRecentsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "fastview", "recents.json"), nil
}

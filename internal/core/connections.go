package core

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type SavedConnection struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Driver   string          `json:"driver"`
	Path     string          `json:"path,omitempty"`
	Postgres *PostgresParams `json:"postgres,omitempty"`
	MySQL    *MySQLParams    `json:"mysql,omitempty"`
}

type Connections struct {
	mu    sync.Mutex
	path  string
	items []SavedConnection
}

func LoadConnections() (*Connections, error) {
	dir, err := configDir()
	if err != nil {
		return nil, err
	}
	return loadConnectionsFrom(filepath.Join(dir, "connections.json"))
}

func loadConnectionsFrom(path string) (*Connections, error) {
	c := &Connections{path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &c.items); err != nil {
		return c, nil
	}
	for i := range c.items {
		if c.items[i].MySQL != nil {
			c.items[i].MySQL.Password = ""
		}
		if c.items[i].Postgres != nil {
			c.items[i].Postgres.Password = ""
		}
	}
	return c, nil
}

func (c *Connections) List() []SavedConnection {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cloneConnections(c.items)
}

func (c *Connections) Save(connection SavedConnection) ([]SavedConnection, error) {
	connection.Name = strings.TrimSpace(connection.Name)
	if connection.Name == "" {
		return nil, errors.New("connection name is required")
	}
	switch connection.Driver {
	case "sqlite":
		connection.Postgres = nil
		connection.MySQL = nil
		if strings.TrimSpace(connection.Path) == "" {
			return nil, errors.New("SQLite path is required")
		}
	case "postgres":
		connection.Path = ""
		connection.MySQL = nil
		if connection.Postgres == nil {
			return nil, errors.New("Postgres parameters are required")
		}
		params := *connection.Postgres
		params.Password = ""
		connection.Postgres = &params
	case "mysql":
		connection.Path = ""
		connection.Postgres = nil
		if connection.MySQL == nil {
			return nil, errors.New("MySQL parameters are required")
		}
		params := *connection.MySQL
		params.Password = ""
		connection.MySQL = &params
	default:
		return nil, errors.New("unsupported connection driver")
	}
	if connection.ID == "" {
		id, err := newConnectionID()
		if err != nil {
			return nil, err
		}
		connection.ID = id
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	updated := false
	for i := range c.items {
		if c.items[i].ID == connection.ID {
			c.items[i] = connection
			updated = true
			break
		}
	}
	if !updated {
		c.items = append(c.items, connection)
	}
	if err := c.writeLocked(); err != nil {
		return nil, err
	}
	return cloneConnections(c.items), nil
}

func (c *Connections) Delete(id string) ([]SavedConnection, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	items := c.items[:0]
	for _, connection := range c.items {
		if connection.ID != id {
			items = append(items, connection)
		}
	}
	c.items = items
	if err := c.writeLocked(); err != nil {
		return nil, err
	}
	return cloneConnections(c.items), nil
}

func (c *Connections) writeLocked() error {
	target := c.path
	if target == "" {
		dir, err := configDir()
		if err != nil {
			return err
		}
		target = filepath.Join(dir, "connections.json")
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c.items, "", "  ")
	if err != nil {
		return err
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

func newConnectionID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(id[:]), nil
}

func cloneConnections(items []SavedConnection) []SavedConnection {
	out := make([]SavedConnection, len(items))
	for i, item := range items {
		out[i] = item
		if item.MySQL != nil {
			params := *item.MySQL
			params.Password = ""
			out[i].MySQL = &params
		}
		if item.Postgres != nil {
			params := *item.Postgres
			params.Password = ""
			out[i].Postgres = &params
		}
	}
	return out
}

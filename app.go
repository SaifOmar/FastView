// FastView — a database viewer for SQLite and Postgres.
//
// This file is the seam between the GUI runtime and the session core: it owns
// the session registry, the native dialogs, and the translation between the
// frontend's JSON types and the byte-oriented db contract. No query logic
// lives here; it is all in internal/core and internal/db.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"fastview/internal/core"
	"fastview/internal/db"
	"fastview/internal/db/postgres"
	"fastview/internal/db/sqlite"
)

// connectTimeout bounds opening a database and reading its catalog, so a
// wrong host or a locked file cannot hang the tab forever.
const connectTimeout = 10 * time.Second

// App is the service the frontend calls into.
type App struct {
	mu       sync.Mutex
	sessions map[string]*core.Session
	seq      int

	recents *core.Recents
	config  *core.Store
	window  *mygo.Window

	// emitFn is where events go when there is no GUI runtime to deliver them,
	// which is how the tests observe a session's output.
	onEvent    func(name string, payload any)
	openDialog func() (string, error)
	saveDialog func(table string) (string, error)
}

// PGConfig is the Postgres connect form as the frontend sends it.
type PGConfig struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Database string `json:"database"`
	User     string `json:"user"`
	Password string `json:"password"`
	SSLMode  string `json:"sslMode"`
}

// RowRef addresses one row by its primary key, for a delete.
type RowRef struct {
	Col string  `json:"col"`
	Val *string `json:"val"`
}

// OpenResult is what a successful connect returns.
type OpenResult struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Label string `json:"label"`
}

// NewApp builds the service with its stores loaded.
func NewApp() *App {
	a := &App{sessions: make(map[string]*core.Session)}
	if r, err := core.LoadRecents(); err == nil {
		a.recents = r
	} else {
		a.recents = &core.Recents{}
	}
	a.config = core.NewStore(core.LoadConfig())
	return a
}

func (a *App) SetWindow(win *mygo.Window) { a.window = win }

func (a *App) SetOnEvent(fn func(name string, payload any)) { a.onEvent = fn }

func (a *App) ThemePreference() string { return a.config.Theme() }

func (a *App) SetThemePreference(theme string) { _ = a.config.SetTheme(theme) }

// emit is how the core pushes state at the frontend.
func (a *App) emit(name string, data any) {
	if a.onEvent != nil {
		a.onEvent(name, data)
	}
}

// Config returns the persisted window geometry, so the frontend can restore it.
func (a *App) windowState() core.WindowState { return a.config.Window() }

// SaveWindowState records the geometry between launches.
func (a *App) saveWindowState(w core.WindowState) {
	if w.Width < core.MinWidth || w.Height < core.MinHeight {
		return
	}
	if err := a.config.SetWindow(w); err != nil {
		return
	}
}

// LastExportDir is where the save dialog should open next time.
func (a *App) lastExportDir() string { return a.config.Window().LastDir }

// StartupArg is a database path given on the command line, if any. The frontend
// opens it as its first tab: driving that from the frontend rather than from Go
// keeps every connection event on the same side of the webview being ready.
func (a *App) StartupArg() string {
	if len(os.Args) < 2 {
		return ""
	}
	arg := os.Args[1]
	if strings.HasPrefix(arg, "-") {
		return ""
	}
	return arg
}

// Version is stamped at build time via -ldflags "-X main.version=…".
func (a *App) Version() string { return version }

// Recents is the open-recently-used list for the connect screen.
func (a *App) Recents() []core.WireRecent {
	items := a.recents.List()
	out := make([]core.WireRecent, 0, len(items))
	for _, it := range items {
		out = append(out, core.WireRecent{Kind: it.Kind, Path: it.Path, Label: it.Label})
	}
	return out
}

// PickSQLiteFile shows the native open dialog and returns the chosen path, or ""
// when the user cancels.
func (a *App) PickSQLiteFile() (string, error) {
	if a.openDialog != nil {
		return a.openDialog()
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: a.window, Title: "Open a SQLite database",
		DefaultPath: a.config.Window().LastDir,
		Filters:     []mygo.FileFilter{{Name: "SQLite databases", Extensions: []string{"db", "sqlite", "sqlite3", "db3", "s3db"}}, {Name: "All files", Extensions: []string{"*"}}},
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

// PickExportPath asks where to write the CSV, defaulting to the table's name in
// the directory last used for an export.
func (a *App) pickExportPath(table string) (string, error) {
	if a.saveDialog != nil {
		return a.saveDialog(table)
	}
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: a.window, Title: "Export to CSV",
		DefaultPath: filepath.Join(a.config.Window().LastDir, table+".csv"),
		Filters:     []mygo.FileFilter{{Name: "CSV", Extensions: []string{"csv"}}},
		ButtonLabel: "Export",
	})
}

// OpenSQLite connects read-write and adds a tab. The file must exist: the DSN
// pins mode=rw precisely so a mistyped path fails instead of creating an empty
// database.
func (a *App) OpenSQLite(path string) (OpenResult, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return OpenResult{}, errors.New("enter a path or pick a file")
	}
	if st, err := os.Stat(path); err != nil {
		return OpenResult{}, fmt.Errorf("%s cannot be opened", path)
	} else if st.IsDir() {
		return OpenResult{}, fmt.Errorf("%s is a directory, not a database", path)
	}

	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	conn, err := sqlite.Open(ctx, path)
	if err != nil {
		return OpenResult{}, err
	}
	nodes, err := conn.Catalog(ctx)
	if err != nil {
		_ = conn.Close()
		return OpenResult{}, err
	}

	// The console gets its own read-only handle. If that fails the connection is
	// still perfectly good for browsing, so the tab opens without a queryer and
	// the console reports that it has none.
	var queryer core.Queryer
	if ro, err := sqlite.OpenReadOnly(ctx, path); err == nil {
		queryer = ro
	}

	label := filepath.Base(path)
	id := a.addSession(conn, queryer, "sqlite", label, nodes)
	a.recents.Add("sqlite", path, label)
	_ = a.recents.Save()
	return OpenResult{ID: id, Kind: "sqlite", Label: label}, nil
}

// OpenPostgres connects and adds a tab. pgx enforces read-only for the console
// with a transaction option rather than a second pool, so the same handle
// serves both.
func (a *App) OpenPostgres(cfg PGConfig) (OpenResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	conn, err := postgres.Open(ctx, postgres.Options{
		Host:     strings.TrimSpace(cfg.Host),
		Port:     cfg.Port,
		Database: strings.TrimSpace(cfg.Database),
		User:     strings.TrimSpace(cfg.User),
		Password: cfg.Password,
		SSLMode:  cfg.SSLMode,
	})
	if err != nil {
		return OpenResult{}, err
	}
	nodes, err := conn.Catalog(ctx)
	if err != nil {
		_ = conn.Close()
		return OpenResult{}, err
	}
	label := strings.TrimSpace(cfg.Database)
	if cfg.Host != "" {
		label = cfg.Host + "/" + label
	}
	id := a.addSession(conn, conn, "postgres", label, nodes)

	// A Postgres recent is the connection identity, not a path: what is stored
	// is enough to prefill the connect card, not to reopen it silently, because
	// the password is not kept.
	a.recents.Add("postgres", strings.Join([]string{cfg.Host, fmt.Sprint(cfg.Port), cfg.Database, cfg.User}, "|"), label)
	_ = a.recents.Save()
	return OpenResult{ID: id, Kind: "postgres", Label: label}, nil
}

// TestPostgres reports whether a connection would succeed, without adding a tab.
func (a *App) TestPostgres(cfg PGConfig) error {
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	conn, err := postgres.Open(ctx, postgres.Options{
		Host:     strings.TrimSpace(cfg.Host),
		Port:     cfg.Port,
		Database: strings.TrimSpace(cfg.Database),
		User:     strings.TrimSpace(cfg.User),
		Password: cfg.Password,
		SSLMode:  cfg.SSLMode,
	})
	if err != nil {
		return err
	}
	return conn.Close()
}

// CloseSession drops a tab and closes its connection.
func (a *App) CloseSession(id string) error {
	a.mu.Lock()
	s, ok := a.sessions[id]
	delete(a.sessions, id)
	a.mu.Unlock()
	if !ok {
		return fmt.Errorf("no session %q", id)
	}
	s.Close()
	return nil
}

// SelectNode makes a catalog entry the active table and starts its stream.
func (a *App) SelectNode(id, key string) error {
	s, err := a.session(id)
	if err != nil {
		return err
	}
	return s.SelectNode(key)
}

// SetSort re-issues the stream under a new sort order.
func (a *App) SetSort(id, col string, dir int) error {
	s, err := a.session(id)
	if err != nil {
		return err
	}
	return s.SetSort(col, db.SortDir(dir))
}

// SetFilter re-issues the stream under a raw WHERE fragment.
func (a *App) SetFilter(id, fragment string) error {
	s, err := a.session(id)
	if err != nil {
		return err
	}
	return s.SetFilter(fragment)
}

// Refresh reloads the active stream, keeping sort and filter.
func (a *App) Refresh(id string) {
	if s, err := a.session(id); err == nil {
		s.Refresh()
	}
}

func (a *App) EnsurePages(id string, gen int, pages []int) error {
	s, err := a.session(id)
	if err != nil {
		return err
	}
	s.EnsurePages(gen, pages)
	return nil
}

// RunQuery runs one console statement and streams the result back.
func (a *App) RunQuery(id, stmt string) error {
	s, err := a.session(id)
	if err != nil {
		return err
	}
	return s.RunQuery(stmt)
}

// UpdateCell writes one cell, addressed by the row's primary key.
func (a *App) UpdateCell(id, pkCol string, pkVal *string, col string, val *string) (*core.WriteResult, error) {
	s, err := a.session(id)
	if err != nil {
		return nil, err
	}
	return s.UpdateCell(pkCol, cellBytes(pkVal), cellBytes(val), col)
}

// InsertRow writes a row the user filled in. Columns left out keep their
// defaults.
func (a *App) InsertRow(id string, cols []string, vals []*string) error {
	s, err := a.session(id)
	if err != nil {
		return err
	}
	return s.InsertRow(cols, cellBytesAll(vals))
}

// DeleteRows removes rows by primary key, and reports how many were addressed.
func (a *App) DeleteRows(id string, refs []RowRef) (int, error) {
	s, err := a.session(id)
	if err != nil {
		return 0, err
	}
	identities := make([]db.RowIdentity, 0, len(refs))
	for _, r := range refs {
		identities = append(identities, db.RowIdentity{Col: r.Col, Val: cellBytes(r.Val)})
	}
	return s.DeleteRows(identities)
}

// ExportCSV writes the current view, or just the given rows when the user has a
// selection. The path comes from the native save dialog, so the caller passes
// the table name and gets back where it went.
func (a *App) ExportCSV(id, table string, only [][]*string) (string, error) {
	s, err := a.session(id)
	if err != nil {
		return "", err
	}
	path, err := a.pickExportPath(table)
	if err != nil || path == "" {
		return "", err
	}
	var rows [][][]byte
	if len(only) > 0 {
		cols, err := s.Columns()
		if err != nil {
			return "", err
		}
		rows, err = core.RowsFromWire(only, cols)
		if err != nil {
			return "", err
		}
	}
	if err := s.ExportCSV(path, rows); err != nil {
		return "", err
	}
	_ = a.config.SetLastDir(filepath.Dir(path))
	return path, nil
}

// BeginInsert reserves a row for the editor bar and reports where it lands.
func (a *App) BeginInsert(id string) (int, error) {
	s, err := a.session(id)
	if err != nil {
		return -1, err
	}
	row, ok := s.BeginInsert()
	if !ok {
		return -1, errors.New("finish the row you are already adding first")
	}
	return row, nil
}

// EndInsert discards an unfinished row. Nothing was written, so this is not a
// delete and does not ask.
func (a *App) EndInsert(id string) error {
	s, err := a.session(id)
	if err != nil {
		return err
	}
	s.EndInsert()
	return nil
}

// addSession registers a connection under a fresh id.
func (a *App) addSession(conn db.Conn, q core.Queryer, kind, label string, nodes []db.Node) string {
	a.mu.Lock()
	a.seq++
	id := fmt.Sprintf("s%d", a.seq)
	a.mu.Unlock()
	s := core.New(id, conn, q, kind, label, nodes, a.emit)
	a.mu.Lock()
	a.sessions[id] = s
	a.mu.Unlock()
	return id
}

// session resolves a tab id, or explains that it has gone. Nothing acts on a
// closed tab: the alternative would be writing to whatever tab took its place.
func (a *App) session(id string) (*core.Session, error) {
	a.mu.Lock()
	s := a.sessions[id]
	a.mu.Unlock()
	if s == nil {
		return nil, fmt.Errorf("that tab is closed")
	}
	return s, nil
}

// cellBytes converts a frontend cell: nil is SQL NULL, and an empty string stays
// a real, distinct empty value.
func cellBytes(s *string) []byte {
	if s == nil {
		return nil
	}
	return []byte(*s)
}

func cellBytesAll(vals []*string) [][]byte {
	out := make([][]byte, len(vals))
	for i, v := range vals {
		out[i] = cellBytes(v)
	}
	return out
}

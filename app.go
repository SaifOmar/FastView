// FastView — a database viewer for SQLite and Postgres.
//
// This file is the seam between the GUI runtime and the session core: it owns
// the session registry, the native dialogs, and the translation between the
// frontend's JSON types and the byte-oriented db contract. No query logic
// lives here; it is all in internal/core and internal/db.
package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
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
	"fastview/internal/db/mysql"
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

	recents     *core.Recents
	connections *core.Connections
	config      *core.Store
	window      *mygo.Window

	// emitFn is where events go when there is no GUI runtime to deliver them,
	// which is how the tests observe a session's output.
	onEvent    func(name string, payload any)
	openDialog func() (string, error)
	saveDialog func(defaultName string) (string, error)
}

// RowRef addresses one row by its primary key, for a delete.
type RowRef = core.RowRef

// NewApp builds the service with its stores loaded.
func NewApp() *App {
	a := &App{sessions: make(map[string]*core.Session)}
	if r, err := core.LoadRecents(); err == nil {
		a.recents = r
	} else {
		a.recents = &core.Recents{}
	}
	if connections, err := core.LoadConnections(); err == nil {
		a.connections = connections
	} else {
		a.connections = &core.Connections{}
	}
	a.config = core.NewStore(core.LoadConfig())
	return a
}

func (a *App) SetWindow(win *mygo.Window) { a.window = win }

func (a *App) SetOnEvent(fn func(name string, payload any)) { a.onEvent = fn }

func (a *App) ThemePreference() string { return a.config.Theme() }

func (a *App) SetThemePreference(theme string) {
	if err := a.config.SetTheme(theme); err != nil {
		a.emitWarning("", fmt.Sprintf("could not save theme preference: %v", err))
	}
}

// emit is how the core pushes state at the frontend.
func (a *App) emit(name string, data any) {
	if a.onEvent != nil {
		a.onEvent(name, data)
	}
}

func (a *App) emitWarning(sessionID, msg string) {
	a.emit(core.EventStatus, core.WireStatus{Session: sessionID, Text: msg, IsError: true})
}

// Config returns the persisted window geometry, so the frontend can restore it.
func (a *App) windowState() core.WindowState { return a.config.Window() }

// SaveWindowState records the geometry between launches.
func (a *App) saveWindowState(w core.WindowState) {
	if w.Width < core.MinWidth || w.Height < core.MinHeight {
		return
	}
	if err := a.config.SetWindow(w); err != nil {
		a.emitWarning("", fmt.Sprintf("could not save window state: %v", err))
	}
}

// LastExportDir is where the save dialog should open next time.
func (a *App) lastExportDir() string { return a.config.Window().LastDir }

// StartupArg is a database path given on the command line, if any. The frontend
// opens it as its first tab: driving that from the frontend rather than from Go
// keeps every connection event on the same side of the webview being ready.
func (a *App) StartupArg() string {
	for _, arg := range os.Args[1:] {
		if !strings.HasPrefix(arg, "-") {
			return arg
		}
	}
	return ""
}

// Version is stamped at build time via -ldflags "-X main.version=…".
func (a *App) Version() string { return version }

// Recents is the open-recently-used list for the connect screen.
func (a *App) Recents() []core.RecentEntry {
	return a.recents.List()
}

func (a *App) SavedConnections() []core.SavedConnection {
	return a.connections.List()
}

func (a *App) SaveConnection(connection core.SavedConnection) ([]core.SavedConnection, error) {
	return a.connections.Save(connection)
}

func (a *App) DeleteConnection(id string) ([]core.SavedConnection, error) {
	return a.connections.Delete(id)
}

// OpenFileDialog shows the native open dialog and returns the chosen path, or ""
// when the user cancels.
func (a *App) OpenFileDialog() (string, error) {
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

// SaveExportFile asks where to write an export in the directory last used.
func (a *App) SaveExportFile(defaultName string, ext string) (string, error) {
	if a.saveDialog != nil {
		return a.saveDialog(defaultName)
	}
	ext = strings.TrimPrefix(ext, ".")
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: a.window, Title: "Export to " + strings.ToUpper(ext),
		DefaultPath: filepath.Join(a.config.Window().LastDir, defaultName+"."+ext),
		Filters:     []mygo.FileFilter{{Name: strings.ToUpper(ext), Extensions: []string{ext}}},
		ButtonLabel: "Export",
	})
}

func (a *App) pickExportPath(table string) (string, error) { return a.SaveExportFile(table, "csv") }

// OpenSQLite connects read-write and adds a tab. The file must exist: the DSN
// pins mode=rw precisely so a mistyped path fails instead of creating an empty
// database.
func (a *App) OpenSQLite(path string) (core.OpenResult, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return core.OpenResult{}, errors.New("enter a path or pick a file")
	}
	if st, err := os.Stat(path); err != nil {
		return core.OpenResult{}, fmt.Errorf("%s cannot be opened", path)
	} else if st.IsDir() {
		return core.OpenResult{}, fmt.Errorf("%s is a directory, not a database", path)
	}

	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	conn, err := sqlite.Open(ctx, path)
	if err != nil {
		return core.OpenResult{}, err
	}
	nodes, err := conn.Catalog(ctx)
	if err != nil {
		_ = conn.Close()
		return core.OpenResult{}, err
	}

	var queryer core.Queryer
	var readOnlyWarning string
	if ro, err := sqlite.OpenReadOnly(ctx, path); err == nil {
		queryer = ro
	} else {
		readOnlyWarning = fmt.Sprintf("read-only query console unavailable: %v", err)
	}

	label := filepath.Base(path)
	id := a.addSession(conn, queryer, "sqlite", label, nodes)
	if readOnlyWarning != "" {
		a.emitWarning(id, readOnlyWarning)
	}
	a.recents.Add(core.RecentEntry{Kind: "sqlite", Path: path, Label: label})
	if err := a.recents.Save(); err != nil {
		a.emitWarning(id, fmt.Sprintf("could not save recents: %v", err))
	}
	return core.OpenResult{
		ID:              id,
		Kind:            "sqlite",
		Label:           label,
		ReadOnlyWarning: readOnlyWarning,
		Catalog:         core.WireNodes(nodes),
	}, nil
}

// OpenPostgres connects and adds a tab. pgx enforces read-only for the console
// with a transaction option rather than a second pool, so the same handle
// serves both.
func (a *App) OpenPostgres(cfg core.PostgresParams) (core.OpenResult, error) {
	host := strings.TrimSpace(cfg.Host)
	database := strings.TrimSpace(cfg.Database)
	user := strings.TrimSpace(cfg.User)
	sslMode := strings.TrimSpace(cfg.SSLMode)

	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	conn, err := postgres.Open(ctx, postgres.Options{
		Host:     host,
		Port:     cfg.Port,
		Database: database,
		User:     user,
		Password: cfg.Password,
		SSLMode:  sslMode,
	})
	if err != nil {
		return core.OpenResult{}, err
	}
	nodes, err := conn.Catalog(ctx)
	if err != nil {
		_ = conn.Close()
		return core.OpenResult{}, err
	}
	label := database
	if host != "" {
		label = host + "/" + label
	}
	id := a.addSession(conn, conn, "postgres", label, nodes)

	a.recents.Add(core.RecentEntry{
		Kind:     "postgres",
		Label:    label,
		Host:     host,
		Port:     cfg.Port,
		Database: database,
		User:     user,
		SSLMode:  sslMode,
	})
	if err := a.recents.Save(); err != nil {
		a.emitWarning(id, fmt.Sprintf("could not save recents: %v", err))
	}
	return core.OpenResult{
		ID:      id,
		Kind:    "postgres",
		Label:   label,
		Catalog: core.WireNodes(nodes),
	}, nil
}

// TestPostgres reports whether a connection would succeed, without adding a tab.
func (a *App) TestPostgres(cfg core.PostgresParams) error {
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	conn, err := postgres.Open(ctx, postgres.Options{
		Host:     strings.TrimSpace(cfg.Host),
		Port:     cfg.Port,
		Database: strings.TrimSpace(cfg.Database),
		User:     strings.TrimSpace(cfg.User),
		Password: cfg.Password,
		SSLMode:  strings.TrimSpace(cfg.SSLMode),
	})
	if err != nil {
		return err
	}
	return conn.Close()
}

// OpenMySQL connects and adds a tab.
func (a *App) OpenMySQL(cfg core.MySQLParams) (core.OpenResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	conn, err := mysql.Open(ctx, mysql.Params{Host: strings.TrimSpace(cfg.Host), Port: cfg.Port, Database: strings.TrimSpace(cfg.Database), User: strings.TrimSpace(cfg.User), Password: cfg.Password, TLS: strings.TrimSpace(cfg.TLS)})
	if err != nil {
		return core.OpenResult{}, err
	}
	nodes, err := conn.Catalog(ctx)
	if err != nil {
		_ = conn.Close()
		return core.OpenResult{}, err
	}
	label := strings.TrimSpace(cfg.Host) + "/" + strings.TrimSpace(cfg.Database)
	id := a.addSession(conn, conn, "mysql", label, nodes)
	cfg.Host = strings.TrimSpace(cfg.Host)
	cfg.Database = strings.TrimSpace(cfg.Database)
	cfg.User = strings.TrimSpace(cfg.User)
	cfg.Password = ""
	a.recents.Add(core.RecentEntry{Kind: "mysql", Label: label, MySQL: &cfg})
	if err := a.recents.Save(); err != nil {
		a.emitWarning(id, fmt.Sprintf("could not save recents: %v", err))
	}
	return core.OpenResult{ID: id, Kind: "mysql", Label: label, Catalog: core.WireNodes(nodes)}, nil
}
func (a *App) TestMySQL(cfg core.MySQLParams) error {
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	return mysql.Test(ctx, mysql.Params{Host: strings.TrimSpace(cfg.Host), Port: cfg.Port, Database: strings.TrimSpace(cfg.Database), User: strings.TrimSpace(cfg.User), Password: cfg.Password, TLS: strings.TrimSpace(cfg.TLS)})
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

// SelectTable makes a catalog entry the active table by its schema and name.
func (a *App) SelectTable(id, schema, name string) error {
	key := name
	if schema != "" {
		key = schema + "." + name
	}
	return a.SelectNode(id, key)
}

func (a *App) TableStructure(id, schema, name string) (core.TableStructure, error) {
	s, err := a.session(id)
	if err != nil {
		return core.TableStructure{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	return s.TableStructure(ctx, schema, name)
}

// SetSort re-issues the stream under a new sort order.
func (a *App) SetSort(id, col string, desc bool) error {
	s, err := a.session(id)
	if err != nil {
		return err
	}
	dir := db.SortAsc
	if desc {
		dir = db.SortDesc
	}
	return s.SetSort(col, dir)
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
func (a *App) Refresh(id string) error {
	s, err := a.session(id)
	if err != nil {
		return err
	}
	s.Refresh()
	return nil
}

func (a *App) EnsurePages(id string, gen int, pages []int) error {
	s, err := a.session(id)
	if err != nil {
		return err
	}
	s.EnsurePages(gen, pages)
	return nil
}

// RequestPage loads the page that holds a row offset.
func (a *App) RequestPage(id string, offset int) error {
	s, err := a.session(id)
	if err != nil {
		return err
	}
	if offset < 0 {
		offset = 0
	}
	s.EnsurePages(s.Gen(), []int{offset / db.PageSize})
	return nil
}

// RunQuery runs one console statement and streams the result back.
func (a *App) RunQuery(id, stmt string) error {
	return a.RunSQL(id, stmt, false)
}

func (a *App) RunSQL(id, stmt string, allowWrite bool) error {
	s, err := a.session(id)
	if err != nil {
		return err
	}
	return s.RunSQL(stmt, allowWrite)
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
	if err := a.config.SetLastDir(filepath.Dir(path)); err != nil {
		return "", fmt.Errorf("could not save export directory: %w", err)
	}
	if err := s.ExportCSV(path, rows); err != nil {
		return "", err
	}
	return path, nil
}

func (a *App) ExportQueryResult(defaultName, format string, cols []core.WireColumn, rows [][]*string) (string, error) {
	format = strings.ToLower(format)
	if format != "csv" && format != "json" {
		return "", fmt.Errorf("unsupported export format %q", format)
	}
	path, err := a.SaveExportFile(defaultName, format)
	if err != nil || path == "" {
		return "", err
	}
	if err := a.config.SetLastDir(filepath.Dir(path)); err != nil {
		return "", fmt.Errorf("could not save export directory: %w", err)
	}
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if format == "csv" {
		w := csv.NewWriter(f)
		header := make([]string, len(cols))
		for i := range cols {
			header[i] = cols[i].Name
		}
		if err := w.Write(header); err != nil {
			return "", err
		}
		for _, row := range rows {
			record := make([]string, len(cols))
			for i := range cols {
				if i < len(row) && row[i] != nil {
					record[i] = *row[i]
				}
			}
			if err := w.Write(record); err != nil {
				return "", err
			}
		}
		w.Flush()
		if err := w.Error(); err != nil {
			return "", err
		}
	} else {
		objects := make([]map[string]any, 0, len(rows))
		for _, row := range rows {
			obj := make(map[string]any, len(cols))
			for i, col := range cols {
				if i >= len(row) || row[i] == nil {
					obj[col.Name] = nil
				} else {
					obj[col.Name] = *row[i]
				}
			}
			objects = append(objects, obj)
		}
		enc := json.NewEncoder(f)
		enc.SetIndent("", "  ")
		if err := enc.Encode(objects); err != nil {
			return "", err
		}
	}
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

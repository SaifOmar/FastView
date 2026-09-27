# FastView

A toy database viewer for SQLite and Postgres, written in Go with
[Gio](https://gioui.org). Native immediate-mode GUI — no webview, no Electron.
Linux and Windows, from one codebase.

<!-- Screenshot placeholder (P4-A2): capture FastView browsing
     testdata/chinook_demo.db on a dark desktop and drop it at
     docs/screenshot.png, then replace this block with:
     ![FastView browsing a SQLite database](docs/screenshot.png) -->

## What it does

- Browse tables, views and indexes from a schema sidebar
- Virtualized grid: only visible rows are laid out, so a 10M-row table
  scrolls at frame rate
- Sort by any column, filter with a raw `WHERE` fragment
- Row inspector, and streaming CSV export of the current view to
  `$HOME/<table>.csv`
- Edit rows, insert new ones, delete them — with a confirmation on delete
- Opens SQLite **read-write** (see the warning below)
- Postgres pages with keyset pagination when the table has a single-column
  primary key, `OFFSET` otherwise, under a per-page statement timeout.
  SQLite pages with `LIMIT`/`OFFSET`

## Building

Requires Go 1.27+ and the usual native Linux libraries (Wayland/X11, EGL) —
Gio links them via cgo on Linux, which is normal for a native app.

```sh
make                 # vet, test, and build ./bin/fastview
make build-windows   # ./bin/FastView.exe — static, CGO_ENABLED=0
make VERSION=1.2.3   # stamp a version into the binary
```

`make build-windows` also compiles the app icon into the executable's resource
table. Regenerate the artwork and the resources with `make icon`; the
`llvm-rc` and `llvm-cvtres` LLVM tools are the only extra requirement.

## Running

```sh
./bin/fastview                          # opens the connect screen
./bin/fastview path/to/database.db      # opens a SQLite file directly
```

On the connect screen, type or paste a path and press **Open…**. Recent
databases are remembered. The Postgres card takes host, port, database, user,
password and `sslmode`, with a **Test** button that reports the result inline
before you commit to connecting.

There is a sample database in `testdata/`:

```sh
./bin/fastview testdata/chinook_demo.db   # 3 tables: artists, albums, tracks
```

### Linux desktop integration

```sh
make install-desktop
```

Installs a `.desktop` entry and the icon under `~/.local/share`. Gio only sets
the XDG toplevel `app_id` on Wayland and `WM_CLASS` on X11 — it never sets
`_NET_WM_ICON` — so on X11 some desktops may show no icon regardless of
packaging. Wayland resolves it correctly.

## Keyboard

Every action is a click or a double-click first; these are shortcuts, not the
way in. `Tab` and `Shift+Tab` cycle four zones — toolbar, sidebar, grid, filter —
with a visible focus ring. Keys act on the focused zone, so the grid's arrow keys
never type into the filter box.

| Keys | Action |
|------|--------|
| `Tab` / `Shift+Tab` | cycle toolbar → sidebar → grid → filter |
| `Ctrl+O` | connect screen |
| `Ctrl+F` | focus the filter input |
| `Esc` | in the filter: revert the edit to the last applied fragment |
| toolbar `↑` `↓` `←` `→` | move the button cursor |
| `Enter` | activate the focused button, or open the row inspector |
| sidebar `↑` `↓` | move the row cursor |
| sidebar `Home` `End` | first / last row |
| sidebar `←` `→` | collapse / expand a group |
| grid `↑` `↓` | move the row selection (click a row instead) |
| `PgUp` `PgDn` | page the viewport |
| grid `Home` `End` | first / last loaded row |
| grid `←` `→` | move the cell cursor (click a cell instead) |
| `F2` | focus the field on the selected cell |
| `Enter` | save the field, or open the row inspector when not editing |
| `Esc` | revert the field |
| `Ctrl+C` | copy the focused cell |
| `Shift+Ctrl+C` | copy the selected row as TSV |
| `Ctrl+E` | export the current view to CSV |
| `Ctrl+I` | insert a row |
| `Delete` | delete the selected row, after confirmation |
| `F5` / `Ctrl+R` | refresh the catalog and current page |

Column widths are dragged on the header's column edges, with a 6px hit area and
a 48px minimum. Widths are remembered per table for the session, never written
to disk.

`Delete` also deletes characters inside an open cell editor, the way
`Backspace` does. The two never collide: while an edit is open, the grid's
delete-row binding is not reached.

## Editing rows

Everything is reachable with the mouse:

- **Click a cell** to select its row and column. The column highlights down its
  whole height, and the field at the bottom loads the cell's value.
- **Double-click a cell** to select and start typing straight into the field.
- **The field at the bottom of the grid** shows the selected cell, with
  **Save**, **Revert** and **Delete** for the selected row. Save and Revert are
  greyed until you change something, so a no-op save cannot happen by accident.
- **Right-click a cell** for a menu: edit cell, copy cell, copy row, row info,
  insert row, delete row. Clicking away dismisses it.
- **Toolbar buttons** — *Row info*, *Insert row*, *Delete row* — sit at the
  right end. They grey out when the table cannot be written, and clicking a
  greyed one tells you why.

Type `NULL` in a nullable column to store SQL NULL, the way the `sqlite3` and
DBeaver editors do. Every other value is stored as you typed it; the column's own
affinity applies the conversion. `Enter` saves, `Esc` reverts.

Deleting a row cannot be undone, so it always asks first.

> **FastView opens your database read-write.** That is a change from earlier
> versions, which were strictly read-only. There is no undo, and no read-only
> toggle — copy your file first if it matters.

## Notes and limits

This is a toy, and it is deliberately incomplete:

- **The connection is writable and there is no undo.** FastView opens SQLite
  read-write, so an edit is a real write to your file. Deleting a row asks
  first, but there is no transaction history — a mistake means restoring from
  your own backup.
- **Edits need a primary key.** A row is addressed by its single-column primary
  key, because a row's position in the grid is not a stable handle. Tables with
  no PK, with a composite PK, plus views and indexes, are browse-only. Binary
  columns are read-only too — there is no text editor for a BLOB.
- **No DDL, no transactions.** There is no schema editor, and each write is its
  own implicit transaction.
- **No native file dialog.** Paths are typed or picked from recents, and CSV
  export always writes to `$HOME`. A real picker is planned, not built.
- **The filter is a raw `WHERE` fragment.** That is the power-user escape
  hatch, and it is validated against the catalog's column names before it is
  interpolated, but it is still a raw SQL fragment — treat it as such.
- **100k rows per table** is the current streaming cap.
- **Postgres is unverified end-to-end.** The adapter, catalog, keyset paging and
  connect UX are written and unit-tested, but the live integration gate (G5 on
  the task board) has not been run: this machine has no reachable Postgres.

## Performance

Measured on a 10,000,000-row SQLite table (350 MB), 500-row pages:

| Metric | Value |
|---|---|
| Cold fetch, average per page | 4.18 ms |
| Warm cache hit, average | 1 µs |
| Warm cache hit, worst of 500 | 83 µs |
| Warm pass database hits | 0 of 500 |

Cold paging stays well inside a 60 Hz frame budget, and the row cache prefetches
±2 pages around the viewport, so linear scrolling rarely pays the cold cost at
all. Reproduce with `go run ./scripts/gen_stress_db.go -rows 10000000`.

## Layout

```
cmd/fastview/     window, event loop, wiring
internal/app/     app state, navigation, recents, clipboard, shell
internal/db/      frozen contracts + SQLite and Postgres adapters, row cache
internal/ui/      all visual code, and the design tokens
internal/export/  streaming CSV writer
scripts/          stress-DB generator, icon generator
```

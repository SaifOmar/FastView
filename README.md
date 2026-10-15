# FastView

A fast database viewer for SQLite and Postgres, written in Go and TypeScript
with [Wails v3](https://v3.wails.io): a native window, a real webview inside
it, and no Electron. Linux and Windows, from one codebase.

<!-- Screenshot: launch FastView on testdata/chinook_demo.db, pick a table,
     and drop the capture at docs/screenshot.png, then replace this block with:
     ![FastView browsing a SQLite database](docs/screenshot.png) -->

## What it does

- Browse tables, views and indexes from a schema sidebar
- Virtualized grid: only the visible rows are in the DOM, so a 10M-row table
  scrolls at frame rate
- Sort by any column, filter with a raw `WHERE` fragment
- Row inspector, and streaming CSV export of the current view — or just the
  selected rows — to wherever a save dialog says
- Edit rows, insert new ones, delete them (one or many), behind a confirmation
- **Open several databases at once**, one per tab
- **A read-only query console** per tab
- **A cell viewer** that shows a whole value: hex for binary columns, formatted
  JSON for text that is JSON
- **Dark and light themes**, or follow the system
- Remembers the window's size and position between launches
- Native file dialogs for opening a database and choosing an export path
- Opens SQLite **read-write** (see the warning below)
- Postgres pages with keyset pagination when the table has a single-column
  primary key, `OFFSET` otherwise, under a per-page statement timeout.
  SQLite pages with `LIMIT`/`OFFSET`

## Building

Requires Go 1.25+, Node 18+, the [go-task](https://taskfile.dev) runner
(`go install github.com/go-task/task/v3/cmd/task@latest`), and on Linux the
GTK and WebKitGTK development packages — `webkit2gtk-4.1`, which is what the
v3 toolchain targets.

```sh
make                 # vet, test, and build ./bin/fastview
make build-windows   # ./bin/fastview.exe — static, CGO_ENABLED=0
make dev             # hot reload: rebuilds the binary, serves the frontend
make VERSION=1.2.3   # stamp a version into the binary
```

`make build-windows` compiles the icon into the executable's resource table, so
the Windows binary carries the artwork without a mingw toolchain. Regenerate the
artwork and the resources with `make icons`; the drawing itself comes from
`scripts/gen_icon`.

The frontend is TypeScript and React, compiled by Vite and embedded into the
binary. `frontend/bindings/` is generated from the Go service — run
`wails3 generate bindings` if you change a method.

## Running

```sh
./bin/fastview                          # opens the connect screen
./bin/fastview path/to/database.db      # opens a SQLite file directly
```

On the connect screen, type or paste a path and press **Open**, or use
**Browse…** for the native file picker. Recent databases are remembered. The
Postgres card takes host, port, database, user, password and `sslmode`, with a
**Test** button that reports the result inline before you commit to connecting.

There is a sample database in `testdata/`:

```sh
./bin/fastview testdata/chinook_demo.db   # 3 tables, 1 view, 1 index
```

### Linux desktop integration

```sh
make install-desktop
```

Installs a `.desktop` entry and the icon under `~/.local/share`. The entry is
generated from `build/appicon.png` by `make icons`.

## Keyboard

Every action is a click or a double-click first; these are shortcuts, not the
way in. `Tab` cycles four zones — toolbar, sidebar, grid, filter — with a
visible focus ring. Keys act on the focused zone, so the grid's arrow keys never
type into the filter box.

| Keys | Action |
|------|--------|
| `Tab` / `Shift+Tab` | cycle toolbar → sidebar → grid → filter |
| `Ctrl+O` | open a new tab |
| `Ctrl+F` | focus the filter input |
| `Esc` | in the filter: revert the edit to the last applied fragment |
| `Enter` | in the filter: apply it |
| toolbar `↑` `↓` `←` `→` | move the button cursor |
| `Enter` | activate the focused button |
| sidebar `↑` `↓` | move the row cursor |
| `Home` `End` | first / last row |
| `Enter` | load the table under the cursor |
| grid `↑` `↓` | move the row selection |
| `PgUp` `PgDn` | page the viewport |
| grid `Home` `End` | first / last loaded row |
| grid `←` `→` | move the cell cursor |
| `F2` | focus the editor on the selected cell |
| `Enter` | save the cell and step down, or open the row inspector |
| `Esc` | in the editor: revert the field |
| `Ctrl+C` | copy the focused cell |
| `Shift+Ctrl+C` | copy the selected row, or rows, as TSV |
| `Ctrl+E` | export the current view to CSV |
| `Ctrl+I` | insert a row |
| `Delete` | delete the selected row or rows, after confirmation |
| `F5` / `Ctrl+R` | refresh the catalog and current page |
| `Ctrl+Enter` | in the console: run the statement |

Column widths are dragged on the header's column edges, with a 6px hit area
and a 48px minimum. Widths are remembered per table for the session, never
written to disk.

`Delete` also deletes characters inside an open cell editor, the way
`Backspace` does. The two never collide: while an edit is open, the grid's
delete-row binding is not reached.

## Editing rows

Edits happen in the cell itself:

- **Click a cell** to select its row and column. The column highlights down its
  whole height.
- **Double-click a cell** to open an editor on it, prefilled with its value.
  `F2` does the same for the cell under the cursor.
- `Enter` commits and steps down, `Shift+Enter` commits and steps up, `Tab`
  commits and steps sideways. `Esc` discards the edit; anything already typed
  stays in the field, where **Save** and **Revert** can still act on it.
- **Shift-click** to extend the selection across rows, **Ctrl-click** to add or
  remove one. A multi-row selection copies and exports together, and deletes
  together behind one confirmation.
- **Right-click a cell** for a menu: edit cell, copy cell, copy row, view cell,
  row info, insert row, delete row. Clicking away dismisses it.
- **Toolbar** — the write actions are at the trailing edge: **Save** and
  **Revert** arm only once a cell has been changed, **Delete** next to them,
  greyed when the table cannot be written. A greyed button still takes a click
  so it can say why.

Type `NULL` in a nullable column to store SQL NULL, the way the `sqlite3` and
DBeaver editors do. Every other value is stored as you typed it; the column's own
affinity applies the conversion.

Deleting rows cannot be undone, so it always asks first.

> **FastView opens your database read-write.** There is no undo, and no
> read-only toggle — copy your file first if it matters.

## The query console

Each tab has a **Query** view next to **Data**: one statement at a time,
`SELECT`/`WITH`/`VALUES`/`EXPLAIN`, capped at 5000 rows.

Read-only is enforced by the database, not by parsing: SQLite runs the console
on its own `mode=ro` handle with `query_only` set, Postgres inside a
read-only transaction. The front door (one statement, reads only) exists to give
you a sentence instead of a stack trace.

## Notes and limits

This is a toy, and it is deliberately incomplete:

- **The connection is writable and there is no undo.**
- **Edits need a primary key.** A row is addressed by its single-column primary
  key, because a row's position in the grid is not a stable handle. Tables with
  no PK, with a composite PK, plus views and indexes, are browse-only. Binary
  columns are not editable as text, though the cell viewer will show their bytes
  as hex.
- **No DDL, no transactions.** There is no schema editor, and each write is its
  own implicit transaction.
- **The filter is a raw `WHERE` fragment.** That is the power-user escape
  hatch, and it is validated against the catalog's column names before it is
  interpolated, but it is still a raw SQL fragment — treat it as such.
- **100k rows per table** is the current streaming cap.
- **Postgres is unverified end-to-end.** The adapter, catalog, keyset paging and
  connect UX are written and unit-tested, but the live integration gate has not
  been run: this machine has no reachable Postgres.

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
main.go            window, geometry restore, wiring
app.go             the bound service: session registry, native dialogs
internal/core/     one session = one connection, its stream, its pending row
internal/db/       frozen contracts + SQLite and Postgres adapters, row cache
internal/export/   streaming CSV writer
frontend/src/
  state/           the session reducer: rows, cursors, selection, editor
  lib/             key map, cell formatting, selection arithmetic, bindings
  components/      toolbar, sidebar, grid, filter, editor bar, console, overlays
scripts/           stress-DB generator, icon generator
```

Go owns what cannot be recomputed from what the frontend already has: the
connection, the stream's parameters, the fetch loop, and the row being filled
in. The frontend owns the rows themselves and appends them as page events land,
so a 100k-row view costs one array copy per 500 rows rather than a round trip.

## Tests

```sh
make test                        # Go: contracts, adapters, sessions, bindings
cd frontend && npm test          # TypeScript: key map, reducer, formatting
```

The Go side covers the frozen contracts, both adapters, the session state
machine and the binding layer end to end against the sample database. The
frontend tests cover the parts that are pure decisions — the keyboard map, the
selection arithmetic after a write, cell rendering — which is where the old
shell's bugs lived.

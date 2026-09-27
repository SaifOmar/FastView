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
- Read-only by design — connections open with `mode=ro` and `query_only(1)`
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

`Tab` and `Shift+Tab` cycle four zones — toolbar, sidebar, grid, filter — with
a visible focus ring. Keys act on the focused zone, so the grid's arrow keys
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
| grid `↑` `↓` | move the row selection (scroll follows) |
| grid `←` `→` | move the cell cursor (scroll follows) |
| `PgUp` `PgDn` | page the viewport |
| grid `Home` `End` | first / last loaded row |
| `Ctrl+C` | copy the focused cell |
| `Shift+Ctrl+C` | copy the selected row as TSV |
| `Ctrl+E` | export the current view to CSV |
| `F5` / `Ctrl+R` | refresh the catalog and current page |

Column widths are dragged on the header's column edges, with a 6px hit area and
a 48px minimum. Widths are remembered per table for the session, never written
to disk.

## Notes and limits

This is a toy, and it is deliberately incomplete:

- **Read-only.** There is no DDL, no INSERT/UPDATE/DELETE, no transactions.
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

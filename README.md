# FastView

A fast, native desktop database viewer for **SQLite**, **PostgreSQL**, and **MySQL / MariaDB** written in pure Go with [MyGo](https://github.com/egoist/mygo).

No Electron, no WebView, no Node.js, and no CGO (`CGO_ENABLED=0`) — single static binaries for Linux, macOS, and Windows.

## Features

- **Multi-database support**: SQLite, PostgreSQL, and MySQL / MariaDB in one tabbed workspace
- **Fast virtualized data grid**: Frozen row numbers, full-row striping, resizable/reorderable columns, column hide/show, sorting, and `WHERE` filtering (`Esc` to revert)
- **Foreign key navigation**: `PK` / `FK` column badges and one-click jump to referenced rows
- **Table Structure view**: Inspect columns, primary keys, defaults, indexes, foreign keys, and formatted syntax-highlighted DDL with **Copy DDL**
- **Inline editing & data inspection**: Edit cells inline (`F2` / double-click), insert rows (`Cmd+I`), confirmed delete with backend reconciliation, Row Inspector side panel, and Cell Viewer with pretty JSON & BLOB hex dump
- **SQL Query Console**: Syntax-highlighted SQL editor, table/column/keyword autocomplete, per-tab query history, **Run Selection** (`Cmd+Enter`), opt-in Read-Write toggle (defaults safely to Read-only), and CSV/JSON result export
- **Copy & Export**: Streaming CSV export of the current view or selected rows (`Cmd+E`), plus Copy Cell, Copy TSV, Copy as JSON, and Copy as SQL `INSERT`
- **Quick Switcher (`Cmd+K` / `Cmd+P`)**: Jump directly to tables, views, modes, saved connections, and actions
- **Saved Connections & URL Paste**: Named saved connections (passwords are never stored), recents, and `postgres://` / `mysql://` / `mariadb://` URL auto-parsing on paste
- **Theming**: System, Light, and Dark themes — plus live automatic [Omarchy](https://omarchy.org/) theming when running on Omarchy Linux

## Installation

### Pre-built Binaries

Download the latest release for Linux, macOS, or Windows from [GitHub Releases](https://github.com/SaifOmar/FastView/releases).

### Linux / Omarchy (from source)

Requires Go 1.27.3+ (runtime dependencies on Linux: GTK 3 and `libepoxy`).

```sh
./scripts/install.sh
```

This builds `CGO_ENABLED=0` and installs:
- `~/.local/bin/fastview`
- `~/.local/share/applications/fastview.desktop`
- `~/.local/share/icons/hicolor/256x256/apps/fastview.png`

### Running from Terminal

```sh
fastview                           # detaches from terminal (like `code`)
fastview path/to/database.db       # opens a SQLite file directly
fastview --foreground              # stays attached to the terminal
fastview --version                 # prints version
```

## Building & Testing

```sh
make                 # vet, test, and build ./bin/fastview
make build           # build Linux binary (CGO_ENABLED=0)
make build-windows   # cross-compile Windows binary (CGO_ENABLED=0)
make build-darwin    # cross-compile macOS arm64 binary (CGO_ENABLED=0)
make install         # build and install binary + desktop entry
make dev             # run from source in foreground
make test            # run all unit and headless UI tests
make vet             # run go vet
```

## Contributing

Contributions are welcome! See [CONTRIBUTING.md](CONTRIBUTING.md) and open [GitHub Issues](https://github.com/SaifOmar/FastView/issues) for planned adapters and enhancements.

## License

FastView is licensed under the [MIT License](LICENSE).

# FastView

FastView is a pure-Go desktop database viewer for SQLite and Postgres. Its
native interface is built with [MyGo](https://github.com/egoist/mygo); it does
not use Node, npm, Wails, or a web view.

## Features

- Browse tables, views, and indexes in a virtualized grid
- Sort and filter with a `WHERE` fragment
- Inspect rows and view complete JSON or binary cell values
- Edit, insert, and delete SQLite rows with a primary key
- Run read-only SQL queries
- Export the current view or selected rows to CSV
- Open several databases in tabs and remember recent connections
- Use dark, light, or system themes

## Build

Requires Go 1.27.3 or later. The application is built with `CGO_ENABLED=0`.
Linux runtime dependencies are GTK 3 and libepoxy. Windows can be cross-compiled
as a pure-Go executable without MinGW or a Windows SDK.

```sh
make                 # go vet, go test, and build ./bin/fastview
make build           # build ./bin/fastview
make build-windows   # cross-compile ./bin/fastview.exe
make dev             # run from source
make run             # build and run
make test
make vet
```

The equivalent Taskfile commands are `task build`, `task build-windows`,
`task dev`, `task test`, and `task vet`.

## Run

```sh
./bin/fastview
./bin/fastview path/to/database.db
./bin/fastview testdata/chinook_demo.db
```

The connect screen accepts a SQLite path or Postgres connection details. SQLite
opens read-write; copy important databases before editing. The query console is
read-only and supports `SELECT`, `WITH`, `VALUES`, and `EXPLAIN` statements.

## Test

```sh
go test ./...
go test -count=1 ./...
```

The suite includes a headless end-to-end UI test that opens a temporary SQLite
database, browses and edits rows, runs a query, and exports CSV.

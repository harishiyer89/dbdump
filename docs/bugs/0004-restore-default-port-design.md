# 0004 — `restore` defaults to port 9000 for every engine (design)

See the [research note](0004-restore-default-port-research.md).

## Fix

1. Export one source of truth from `internal/config`:

   ```go
   // DefaultPort returns the conventional port for t, or 0 if unknown.
   func DefaultPort(t DatabaseType) int
   ```

   `applyDefaultsAndValidate` uses it in place of the map it reads
   today.
2. `parseRestoreArgs`: register `--port-number` with default `0`. After
   parsing, if neither `-pn` nor `--port-number` was given, use
   `config.DefaultPort(engine)`. The help text changes from "default
   9000" to "default depends on --engine", the same wording the dump
   command uses.
3. `list_databases.go`: delete `listDatabasesDefaultPorts` and call
   `config.DefaultPort`.

An explicit `-pn` always wins. `--http-port` keeps its default of 8123,
because only ClickHouse uses it.

## Tests

- `config_test.go`: `DefaultPort` for all three engines, and `0` for an
  unknown engine.
- `restore_test.go`, table-driven `parseRestoreArgs` cases:
  - `-e=postgres` gives 5432
  - no `-e` gives 9000
  - `-e=postgres -pn=6543` gives 6543
  - `--port-number=7000` gives 7000
- **Integration** (manual): run a Postgres restore with no `-pn`
  against a server on 5432.

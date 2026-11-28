# 0004 — `restore` defaults to port 9000 for every engine (research)

## Symptom

```
$ dbdr restore -e=postgres -un=postgres -s=schema.sql -d=data.zip
connecting to postgres at localhost:9000 as "postgres"...
```

A Postgres restore without `-pn` connects to the ClickHouse port. The
dump command and `list-databases` both choose the port by engine
(Postgres 5432, MySQL 3306). `restore` doesn't.

## Root cause

`parseRestoreArgs` registers `--port-number` with a fixed default:
`fs.IntVar(&port, "port-number", 9000, ...)` (`cmd/dbdr/restore.go:345`).
It never consults the engine. Each command also keeps its own copy of
the defaults: `config.defaultPorts` is unexported (`config.go`), and
`list_databases.go` repeats the same map as
`listDatabasesDefaultPorts`.

## Affected

- Every `dbdr restore -e=postgres` (and, later, `-e=mysql`) that omits
  `-pn`.
- The README's own Postgres restore examples, which leave out `-pn`
  (`README.md:102`, `README.md:599`). They fail as written.

## Severity

**Medium-low.** It fails at once and loudly, and the workaround is
obvious. But it breaks the documented examples and makes one of three
commands behave differently from the other two.

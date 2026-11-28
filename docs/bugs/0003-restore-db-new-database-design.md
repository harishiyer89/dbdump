# 0003 — `restore -db=<new database>` fails (design)

See the [research note](0003-restore-db-new-database-research.md).

## Fix

The restore's `Connect` only needs to prove that the server is
reachable and the credentials work. It shouldn't depend on the target
database already existing. So `runRestore` connects with the
`Database` field cleared, and keeps the target database name for every
call after that:

```go
connectCfg := *connCfg
connectCfg.Database = "" // the target may not exist yet; ApplyPortableSchema creates it
if err := d.Connect(ctx, &connectCfg); err != nil { ... }
```

With an empty name, each backend already falls back to a database every
server has: ClickHouse uses `default` and Postgres uses `postgres`. No
later call depends on the database that `Connect` chose:

- ClickHouse fully qualifies every statement. `ApplyPortableSchema`
  and `LoadPortableData` both use `<db>.<table>`, `RestoreNative`
  passes the database on every HTTP request, and `Exec` replays schema
  files whose names are already qualified.
- Postgres opens a connection per database on first use (`ensureDB`),
  keyed by `cfg.Database`, and `Exec` follows `CREATE DATABASE`.

Considered and rejected: changing each backend's `Connect` so that it
tolerates a missing database. That would weaken the check for the
dump command, where a wrong `-db` should fail at once with a clear
error.

## Tests

- `cmd/dbdr/restore_fake_test.go`: register a fake `Dumper` engine that
  records the `cfg.Database` passed to `Connect` and to
  `ApplyPortableSchema`. Run `runRestore` with `-db=newname` and a small
  `.dbschema`. Check that `Connect` got `""` and that
  `ApplyPortableSchema` got `newname`.
- **Integration** (manual): restore a portable dump into a database
  that doesn't exist yet, `-db=shop_copy`, on ClickHouse and on
  Postgres. Check the row counts.

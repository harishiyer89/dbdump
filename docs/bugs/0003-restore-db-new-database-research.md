# 0003 — `restore -db=<new database>` fails (research)

## Symptom

Restoring a portable dump under a new database name fails on both
engines when that database doesn't exist yet:

```
$ dbdr restore -e=postgres -un=postgres -pn=5432 -db=shop_from_ch -s=shop.dbschema -d=shop.dbdata
dbdr: postgres: connect to database "shop_from_ch": ... FATAL: database "shop_from_ch" does not exist (SQLSTATE 3D000)

$ dbdr restore -un=default -db=shop_from_pg -s=pg.dbschema -d=pg.dbdata
dbdr: clickhouse: ping localhost:9000: code: 81, message: Database shop_from_pg does not exist
```

The same restore without `-db`, which uses the name stored in the
schema, works. So does creating the database by hand first.

## Root cause

`runRestore` builds one connection config with
`Database: rargs.Database` (`cmd/dbdr/restore.go:59`) and passes it to
`Connect` (`restore.go:66`) before anything else happens. Both
backends then connect *to that database*:

- ClickHouse puts it in the handshake as `Auth.Database`
  (`clickhouse/clickhouse.go:35`) and pings (`clickhouse.go:55`). The
  server rejects a database that doesn't exist.
- Postgres dials it as `initialDB` (`postgres/postgres.go:72`), which
  fails the same way.

`ApplyPortableSchema`, which would run `CREATE DATABASE`, comes later
and never runs. Without `-db`, `connCfg.Database` is empty when
`Connect` runs. ClickHouse then uses `default`, Postgres uses the
`postgres` maintenance database, and the name is only filled in after
the schema file is read (`restore.go`, `connCfg.Database = db.Name`).
That's why that path works.

## Affected

`dbdr restore -db=<name>` with a `.dbschema`, whenever `<name>` doesn't
exist on the destination, on every engine. This is the main reason to
pass `-db` with a schema: restoring a copy under a new name.

## Severity

**Medium.** There is a workaround (create the database first), but the
override that commit "Fix ApplyPortableSchema ignoring the -db restore
override" set out to support doesn't work in its most common case.

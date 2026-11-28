# 0001 — Chunked dumps fail on a `Date`-leading sort key (research)

## Symptom

On a ClickHouse table whose sorting key starts with a `Date` column,
and which is larger than `--fetch-batch-size`:

```
$ dbdr -db=shop -un=default --only=data -fmt=native -o=data.zip
  shop.orders: computing 1 range boundaries on order_date... done in 7ms
  shop.orders: range 1/2...
dbdr: database "shop": shop.orders: fetch range (attempt 1/6): clickhouse http 400:
Code: 53. DB::Exception: Cannot convert string '2026-05-05 00:00:00' to type Date:
while executing function lessOrEquals on arguments __table1.order_date Date ...
(TYPE_MISMATCH)
```

`--format=portable --only=data` fails the same way for any such table
over the batch size. To reproduce, use `shop.orders` with
`ORDER BY (order_date, id)`.

There is a second problem in the same run. The failed dump leaves its
output behind:

```
$ unzip -l data.zip
        0  shop/orders.native          # one empty entry, products missing
$ dbdr restore ... -d=data.zip
loading shop.orders... done in 54ms     # "succeeds", loads 0 rows
```

The portable path leaves 0-byte `shop.dbdata` and `shop_orders.dbdata`
files in the same way. `dbdr` does exit with status 1, but the artifact
looks complete, and `restore` accepts it without complaint.

## Root cause

**Boundary formatting.** `computeRangeBoundaries`
(`internal/dumper/clickhouse/native.go:188`) scans the `quantiles()`
result through the driver. For a `Date` column, clickhouse-go returns
each value as a `time.Time`, and the code turns it into SQL text with
the general-purpose `formatValue` (`native.go:225`). That calls
`formatTime` (`format.go:142`), which always writes
`'YYYY-MM-DD HH:MM:SS'`. `buildRangePredicates` (`native.go:239`)
inserts the literal into `order_date <= '2026-05-05 00:00:00'`.
ClickHouse rejects comparing a `Date` with a string that includes a
time part.

The same `computeRangeBoundaries` serves the portable chunked path
(`xportable.go`, `streamTableRowsChunked`), so both formats fail.

The SQL path is not affected. Its cursor passes key values as bound
parameters (`data.go`, `buildChunkQuery`), not as text. In a test, a
replayed SQL dump of the same table restored all 250,000 rows.

**Leftover artifacts.** On error, `DumpNative`
(`clickhouse/native.go:92,97` and `postgres/native.go:114,119`) closes
the zip writer, which writes a valid central directory, and returns
the error. The file is never removed. `DumpPortableData` (both
backends) returns on error with files already created. The base file
is never closed, and the per-table file is closed but not removed. The
SQL and portable-schema paths in `cmd/dbdr/main.go` (`dumpCombined`,
`dumpSplit`, `dumpPortableSchema`) also keep a partial output on
purpose.

## Affected

- ClickHouse `--format=native` and `--format=portable --only=data`,
  for any table larger than `--fetch-batch-size` whose leading key
  expression has type `Date` or `Date32`. This includes `Nullable` and
  `LowCardinality` wrappers. A leading `DateTime` works, because its
  values do have a time part.
- Every dump format, when a dump fails for any reason.
- Postgres range boundaries are not affected. They are written in
  Postgres's own text form (`postgres/native.go`,
  `buildRangePredicates`, using `quoteLiteral`), which Postgres casts
  correctly.

## Severity

**High.** Time-partitioned tables, `ORDER BY (event_date, ...)`, are
among the most common ClickHouse designs, so the fastest dump path
fails on exactly the tables large enough to need it. The leftover
artifact makes things worse: a script that checks for the file rather
than the exit status would restore an empty or partial database and
report success.

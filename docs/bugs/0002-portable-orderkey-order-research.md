# 0002 — Portable schema loses ClickHouse sort-key order (research)

## Symptom

For a table declared `ORDER BY (product_id, order_date, id)`:

```
$ dbdr -db=shop -un=default --only=schema -fmt=portable -o=shop.dbschema
$ jq -c '.Tables[] | select(.Name=="orders") | .OrderKey' shop.dbschema
["id","order_date","product_id"]
```

The key columns are there, but in column order, not key order.
Restoring into ClickHouse produces `ORDER BY (id, order_date,
product_id)`, which is a different physical sort order with different
query performance. Restoring into Postgres produces an index with the
columns in the wrong order.

## Root cause

`introspectColumnsPortable` (`internal/dumper/clickhouse/xportable.go:51-54`)
reads `is_in_primary_key` from `system.columns` with `ORDER BY table,
position`. That's the order of the columns in the table. Then
`toSchemaTables` (`xportable.go:130`) appends each column whose flag is
set, in that order. `system.columns` has no column that gives a
column's position within the key, so the key's order is never read.

The key's order is available. Each entity already carries
`SortingKey`, the text of `system.tables.sorting_key`, for example
`product_id, order_date, id`, and `splitTopLevelExpressions` already
splits it correctly.

Using `is_in_primary_key` also misses columns that are in the sorting
key but not in the primary key. That happens when a table declares a
`PRIMARY KEY` that is a prefix of its `ORDER BY`.

## Affected

- Every ClickHouse table dumped with `--format=portable --only=schema`
  whose key has more than one column, in an order other than column
  order.
- Postgres sources are not affected: `introspectPrimaryKeys` aggregates
  with `ORDER BY k.ord` (`postgres/introspect.go`), so key order is
  kept.

## Severity

**Medium.** No data is lost and every row is restored. But a schema
"restored" through the portable format is not the schema that was
dumped. On ClickHouse the sort order is a central design decision, and
a large table restored this way can be much slower to query.

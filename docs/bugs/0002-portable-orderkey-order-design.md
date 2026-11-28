# 0002 — Portable schema loses ClickHouse sort-key order (design)

See the [research note](0002-portable-orderkey-order-research.md).

## Fix

Build `OrderKey` from the entity's `SortingKey`, in key order. A new
pure function does this:

```go
// orderKeyColumns returns the table's sort-key columns in key order.
// keyExprs is the split sorting key; columns are the table's column
// names, in declaration order.
func orderKeyColumns(keyExprs []string, columns []string) []string
```

For each key expression, in order:

1. If the expression, with backticks removed, is a column name, use
   that column.
2. Otherwise (for example `toStartOfMonth(created_at)`), use each
   column the expression mentions as a whole identifier, in the order
   they appear in the expression.
3. Skip a column that is already in the result.

`toSchemaTables` uses `orderKeyColumns(splitTopLevelExpressions(e.SortingKey), names)`.
If that comes back empty, for example for a key such as `tuple()` or one
that mentions no column, it falls back to today's `is_in_primary_key`
flags, so no table ends up with less key information than it has now.

`IsOrderKey` and the `is_in_primary_key` query stay, but only as that
fallback.

Destinations need no change. `renderCreateTable` already uses
`OrderKey` in the order it is given.

## Tests

- `xportable_test.go`, table-driven `orderKeyColumns` cases:
  - `product_id, order_date, id` gives that order, not column order
  - backticked names
  - `toStartOfMonth(created_at), id` gives `created_at, id`
  - a column named in two expressions appears once
  - an identifier that is only part of a longer name doesn't match (a
    column `id` against `product_id`)
  - an empty key gives an empty result
- **Integration** (manual): dump the `shop` fixture as portable. Check
  that `OrderKey` is `["product_id","order_date","id"]`. Restore into a
  second ClickHouse server and check that `SHOW CREATE TABLE` shows
  `ORDER BY (product_id, order_date, id)`.

# 0001 — Chunked dumps fail on a `Date`-leading sort key (design)

See the [research note](0001-date-sort-key-ranges-research.md).

## Fix, part 1: format boundaries by the key's type

`computeRangeBoundaries` already has the result's ClickHouse type from
`rows.ColumnTypes()[0].DatabaseTypeName()`, for example `Array(Date)`
or `Array(Nullable(Date))`. Pass it to a new pure function:

```go
// formatRangeBoundary renders one quantiles() value as a literal that
// compares correctly against a key of element type chType.
func formatRangeBoundary(v any, chType string) string
```

- `chType` is the array's element type, with `Nullable(...)` and
  `LowCardinality(...)` removed (`quantileElemType`).
- For `Date` and `Date32`, a `time.Time` is written as `'YYYY-MM-DD'`.
- Every other type keeps the current `formatValue` output, so behaviour
  is unchanged for numeric, `DateTime` and `DateTime64` keys.

Considered and rejected: wrapping every literal in `CAST(... AS <type>)`.
That would touch every key type to fix one, and it changes the SQL text
for cases that already work.

## Fix, part 2: a failed dump leaves no artifact

A failed dump removes every file it created. A partial artifact is
worse than none, because nothing marks it as partial.

- **New helper**, `compress.Created`, which records the paths a dump
  creates. On failure, `RemoveAll()` deletes them. It is unit-tested.
- **`DumpNative`** (both backends): when the function returns an
  error, close the file and remove `zipPath`.
- **`DumpPortableData`** (both backends): record each path as it is
  created. On error, close any open writer and remove every recorded
  path.
- **`cmd/dbdr`** (`dumpCombined`, `dumpSplit`, `dumpPortableSchema`):
  if the dump, flush or close fails, remove that run's output file.

Progress lines on standard error still show how far a failed dump got,
so nothing is lost for diagnosing the failure. Chapter 2 of the book,
which currently describes keeping the partial file, is updated to
match.

## Tests

- `native_test.go`: table-driven tests for `quantileElemType`
  (`Array(Date)`, `Array(Nullable(Date))`, `Array(LowCardinality(Date32))`,
  `Array(DateTime)`, `Array(UInt32)`) and for `formatRangeBoundary`
  (a `Date` gives `'2026-05-05'`, a `DateTime` keeps its time, and a
  `uint32` is unchanged).
- `compress` tests for `Created`: removes every recorded path, ignores
  paths that are already gone, and does nothing when empty.
- `cmd/dbdr`: a fake `Dumper` whose `Dump` writes bytes and then fails.
  The test checks that the output file no longer exists afterwards.
- **Integration** (manual, against real ClickHouse): give `shop.orders`
  the key `ORDER BY (order_date, id)`, then dump native and portable,
  restore, and compare the totals with the source (250,000 orders,
  1,749,985 units). Then force a failure, for example a wrong
  `--http-port` for native, and check that no artifact remains. The
  backend cleanup can only be checked against a server, because the
  failures it handles happen in the middle of server I/O.

# Chapter 5 — Moving Rows

Schema is small. Rows are what take time and what go wrong. This
chapter covers the three ways `dbdr` reads rows out of a server, and
the one problem they all solve differently: a big table can't be read
with one query.

## Why not one query

The first version of the SQL path did the obvious thing,
`SELECT * FROM t`, and wrote rows as they arrived. On a table of 198
million rows, that query died partway through with `i/o timeout`. The
server was busy merging and stopped sending for longer than the
driver's read timeout, and the whole dump was lost with no way to
resume it.

The fix, used in some form on every path, is to read a large table in
bounded pieces, so that any single failure costs one piece and not the
table. The three paths differ in how they cut the pieces.

## The SQL path: a cursor on the key

`writeData` in `internal/dumper/clickhouse/data.go` chooses between two
functions:

```go
keyExprs := splitTopLevelExpressions(e.SortingKey)
if len(keyExprs) == 0 {
    return writeDataUnchunked(ctx, d.conn, w, e, cfg)
}
return writeDataChunked(ctx, d, w, e, cfg, keyExprs)
```

`splitTopLevelExpressions` splits the sorting key on commas that are
not inside brackets, so `toStartOfMonth(ts), id` gives two expressions,
not three. A table with no key at all (a Log engine, or
`ORDER BY tuple()`) is read in one query, because there is nothing to
page by.

For `shop.orders`, each piece is a query like this:

```sql
SELECT *, (product_id) AS __dbdump_key0,
          (order_date) AS __dbdump_key1,
          (id)         AS __dbdump_key2
FROM `shop`.`orders`
WHERE (product_id, order_date, id) > ($1, $2, $3)
ORDER BY product_id, order_date, id
LIMIT 100000
```

The key expressions are selected again as extra columns. This lets the
cursor work even when the key is an expression over a column, not a
plain column. The `WHERE` compares tuples, which ClickHouse evaluates
in dictionary order, the same order `ORDER BY` produces. The values for
`$1..$3` are the extra columns from the last row of the previous piece.
`buildChunkQuery` builds this text, and `data_test.go` tests it without
a server.

The loop around it holds three decisions, each made because something
once went wrong:

```go
for {
    for attempt := 1; attempt <= maxAttempts; attempt++ {
        buf.Reset()
        rowsInChunk, newLastKeyValues, chunkErr = fetchChunk(...)
        if chunkErr == nil {
            break
        }
        if attempt == maxAttempts || !isRetryableErr(chunkErr) {
            break
        }
        time.Sleep(backoff)              // 1s, 2s, 4s, ... at most 30s
        d.reconnect(ctx, cfg)
    }
    ...
    w.Write(buf.Bytes())
    lastKeyValues = newLastKeyValues
    if rowsInChunk == 0 {
        break
    }
}
```

1. **A piece is buffered in full before any of it is written.** A
   retry therefore can't write half a piece twice. The cursor moves
   only after a successful write.
2. **Only network errors are retried.** `isRetryableErr` accepts a
   `net.Error`, an EOF, the driver's closed-connection errors, and, as a
   last resort, messages containing `i/o timeout`, `connection reset`,
   `broken pipe` or `connection refused`. A bad query fails the same
   way every time, so retrying it only wastes time.
3. **Only an empty piece ends the loop.** A short piece doesn't. A
   dropped connection can cut a result stream short without the driver
   reporting any error, and a short piece then looks exactly like the
   last page of the table. Stopping there once lost rows silently. The
   cost of the fix is one extra, empty query per table. Don't
   "optimise" it away.

Formatting a value as a SQL literal is the job of `formatValue` in
`format.go`. Its table-driven tests are the place to add a case for
any new type.

## The native path: ranges fixed in advance

`--format=native` asks ClickHouse for `FORMAT Native` over HTTP and
copies the bytes into the zip without decoding them. This is fast
because nothing is parsed. But since nothing is parsed, there is no
"last row" to page from, and the cursor method can't be used.

So the native path cuts the table before reading any of it:

```mermaid
graph TD
    C["SELECT count()"] --> N["ranges = count / --fetch-batch-size<br/>(at least 1, at most 256)"]
    N --> Q["one quantiles() query on the<br/>leading key column"]
    Q --> B["boundaries b1 < b2 < ... "]
    B --> R1["key <= b1"]
    B --> R2["b1 < key <= b2"]
    B --> R3["key > bn"]
    R1 --> Z["appended, in order, to<br/>shop/orders.native"]
    R2 --> Z
    R3 --> Z
```
*The boundaries come from one aggregate query before any data is read.
Each range is then an independent query.*

In Chapter 1, `orders` had 250,000 rows and the batch size was 100,000,
so `dbdr` asked for two ranges, which needs one boundary:

```
  shop.orders: computing 1 range boundaries on product_id... done in 3ms
  shop.orders: range 1/2... done in 18ms
  shop.orders: range 2/2... done in 16ms
```

Ranges have useful properties that cursor pieces don't. No range
depends on the result of another. Each response is buffered in full
before it is appended (`fetchRangeNative`), so a failed range can be
retried with exactly the same query and leaves no partial bytes behind, and the ranges could even be fetched in
parallel. (They aren't yet. See the exercises.) Native blocks can be
concatenated, so the ranges can simply be appended to one zip entry.

Two details matter if you change this code. `quantiles()` doesn't
accept every type. For a `String` key it fails with
`ILLEGAL_TYPE_OF_ARGUMENT`, and `isUnsupportedQuantileType` recognises
that error and falls back to a single unchunked fetch. That is always
correct, just not chunked. And the boundaries come back as Go values that
have to be written into the predicate text, so `formatRangeBoundary`
formats them according to the key's ClickHouse type, which it reads
from the result's column type. The driver hands back a `Date` as a
`time.Time`, and written with a time part it would no longer compare
with a `Date` column, so dates are written as dates.

Data goes over HTTPS on `--http-port` (8443 by default, or HTTP on 8123
with `--tls=disable`). The same TLS settings apply as for the native
connection, so the Basic-auth credentials sent with every range request
travel inside TLS (`newHTTPClient`, `httpBaseURL`). Introspection still
uses the native TCP port, so a native dump needs both ports open.

## The Postgres native path: splicing COPY streams

The Postgres version of `--format=native` uses
`COPY (SELECT ...) TO STDOUT (FORMAT binary)`. The ranges are found the
same way in spirit, but more cheaply. `computeRangeBoundaries` first
reads `pg_stats.histogram_bounds`, which `ANALYZE` already maintains,
so this is a catalog read and not a scan. Only if there is no
histogram does it fall back to one `percentile_disc` query.

There is a complication. Each binary `COPY` stream begins with a
19-byte header (`PGCOPY\n\377\r\n\0` plus flags and an extension
length) and ends with a two-byte trailer, `0xFFFF`. Postgres rejects a
stream with a header or trailer in the middle, so the ranges can't
simply be appended. Instead `dbdr`:

1. writes `pgCopyHeader` once, at the start of the entry,
2. strips the header and trailer from each range's stream as it
   copies it, and
3. writes `pgCopyTrailer` once, at the end.

The result is one valid stream per table, which `pgx`'s `CopyFrom`
loads in a single call at restore time.

## The portable path

`--format=portable` decodes every row, because it must turn each value
into its neutral form. For tables larger than `--fetch-batch-size` it
uses the same quantile ranges as the native path, buffering each range
before writing it so that a retry stays clean. Each such table also
gets a file of its own:

```
  shop.orders: 250000 row(s) -> shop_orders.dbdata
```

Two reasons are given in the source. A very large table shouldn't force
one enormous file that has to be moved whole. And a failure partway
through costs that table's progress, not the whole database's. Small
tables are grouped together in the base file.

One performance note from the code is worth repeating:
`portable.Writer` makes many small writes per row, one per field, and
on an unbuffered file each of them is a system call. A 1 MiB
`bufio.Writer` made that path about 65 times faster. Whenever you hand
a writer to code that writes byte by byte, buffer it.

## Exercises

**Exercise 5-1.** Fetch native ranges concurrently. Add a
`--parallel=N` flag, limit the number of goroutines, and keep each
table's zip entry in key order. (Either buffer the finished ranges or
write each one to its own entry.) Measure the speed-up on the 250,000
row `orders` table, then on something a hundred times larger.

**Exercise 5-2.** Build a small TCP proxy that closes the connection
after N bytes. Put it between `dbdr` and ClickHouse, and show that a
SQL dump with retries enabled produces exactly the same rows as one
without the proxy.

**Exercise 5-3.** Make `shop.orders` sort by `(order_date, id)`, with
a `Date` column first, and dump it with `--format=native`. Find in
`formatRangeBoundary` why a `Date` boundary is written as
`'2026-05-05'` and not with a time part, then remove that case and see
the error ClickHouse gives. Now try a `Date32` key: why does that one
fall back to a single unchunked read instead?

**Exercise 5-4.** The Postgres SQL data path isn't written yet: `Dump`
refuses to run without `--only=schema`. Write it, following the shape
of `writeDataChunked`, with a `(pk) > ($1)` cursor on the primary key.
What should happen for a table with no primary key?

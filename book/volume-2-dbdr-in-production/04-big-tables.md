# Chapter 4 — Big Tables

Small databases need no tuning. On big ones, three settings matter:
`--fetch-batch-size`, `--fetch-retries` and `--split-insert-size`. A
fourth thing, the table's sort key, isn't a setting at all, but it
decides how well the other three work.

## How a big table is read

`dbdr` never reads a large table in a single query. A query held open
for hours is exactly what a busy server stalls, and one stall would
cost the whole table. Instead:

| Format | How a table is cut | Cut on |
|---|---|---|
| `sql` (ClickHouse) | pages of `--fetch-batch-size` rows, each continuing after the last row of the one before | the whole sort key |
| `native` | about `rows / --fetch-batch-size` ranges, at most 256, worked out before reading | the first sort-key column |
| `portable` | the same ranges, for tables over `--fetch-batch-size` rows | the first sort-key column |
| Postgres `native` / `portable` | the same ranges | the first primary-key column, using `pg_stats` where it can |

A table with no sort key (`ORDER BY tuple()`, or a Log engine) is read
in one query. So is one whose first key column has a type ClickHouse's
`quantiles()` can't handle, such as `String` or `Date32`:

```
  shop_dates.events32: computing 1 range boundaries on d... unsupported key type, falling back to a single unchunked fetch
```

That is always correct, but it gives up the protection. If a very large
table shows this line, it is worth knowing why. See "Choosing a sort
key" below.

## --fetch-batch-size

The default is 100,000 rows. Each piece or range is held **in memory in
full** before it is written, which is what makes a retry clean. So the
batch size controls two things:

- **Memory.** Roughly the batch size times your average row size, for
  each table being dumped. A table with wide rows (large JSON or text
  columns) at 100,000 rows can need hundreds of megabytes.
- **What a failure costs.** A failed piece is fetched again. Smaller
  pieces mean less repeated work, but more queries.

Reasonable starting points:

| Situation | Try |
|---|---|
| Narrow rows, a healthy network | the default, 100000 |
| Wide rows, or a small machine running `dbdr` | 10000 to 20000 |
| A flaky link, where failures are expected | smaller, plus more retries |

For native and portable dumps the batch size also decides the number of
ranges, `rows / batch`, capped at 256. On a table of a billion rows,
the cap is what applies, and each range is about four million rows.

## --fetch-retries

The default is 5. Each retry waits longer, 1 s, 2 s, 4 s and so on up
to 30 s, and reconnects first. Only network errors are retried:
timeouts, resets, refused or closed connections, and unexpected EOF.
A permission error or a bad query fails at once, because it would only
fail the same way again. `--fetch-retries=0` turns retries off, which
is useful when you would rather see the first failure than wait.

## --split-insert-size

This applies to SQL dumps only. It sets how many rows go into each
`INSERT`. Leave it unset and every row is its own statement. That's
fine for reading, but terrible to replay into ClickHouse. Use thousands
or tens of thousands.

## Choosing a sort key

You rarely choose a sort key for `dbdr`'s sake. But when a table falls
back to a single query, it helps to know why:

- **Date first.** Sort keys such as `(event_date, id)` split well and
  are the most common ClickHouse design. (Versions before the fix for
  issue #1 failed on them. Make sure yours has it.)
- **Numbers first.** These split well. A column with only a few
  distinct values, such as a status with four values, gives only a few
  distinct ranges, so splitting is coarse but still correct.
- **`String` or `Date32` first.** These fall back to one query, as
  above.

## Restore speed

On restore, a native ClickHouse archive is posted to the server as it
is, a Postgres native archive is streamed through `COPY`, and portable
data is loaded in batches of 100,000 rows into ClickHouse or streamed
through `COPY` into Postgres. The server's own write speed is usually
the limit, not `dbdr`. A few things that help:

- Restore into a fresh database with nothing else writing to it.
- On ClickHouse, check that the destination has enough free disk for
  the merges a large insert triggers.
- On Postgres, a database restored with `COPY` is worth an `ANALYZE`
  before it takes traffic. `dbdr` doesn't run one.

## Exercises

**Exercise 4-1.** Dump your largest table with `--fetch-batch-size`
set to 10,000, then 100,000, then 1,000,000. Record the time taken and
the peak memory (`/usr/bin/time -l` on macOS, `-v` on Linux).

**Exercise 4-2.** Find every table in one of your ClickHouse databases
whose first sort-key column has a type `quantiles()` can't handle.
(Hint: `system.tables.sorting_key` and `system.columns.type`.)

**Exercise 4-3.** Run a native dump while restarting the ClickHouse
server partway through. With the default retries, does the dump
survive? With `--fetch-retries=0`?

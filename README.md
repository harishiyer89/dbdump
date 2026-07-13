# dbdump

A dependency-ordered database dump utility. Connects to a database, introspects
its schema, and writes a single `.sql` file containing `CREATE` statements
(and, unless `-so`/`--schema-only` is set, `INSERT` statements) ordered so
that every table is created before any view or materialized view that
depends on it. Every dump (other than `--data-only`, which assumes the
destination already has one) opens with `CREATE DATABASE IF NOT EXISTS`,
so replaying it works against a destination that doesn't have the
database at all yet, not just one that's merely missing tables.

Currently implemented: **ClickHouse** (native TCP protocol). Postgres and
MySQL are wired into the CLI and backend registry but not yet implemented.

## Usage

```
dbdump -db=<database> -un=<username> -pw=<password> [options]
```

Long-form flags take two dashes (`--database`); short aliases take one
(`-db`). Both `-flag` and `--flag` work for any flag in Go's `flag`
package -- the single/double distinction here is just the documented style,
matching the convention most CLIs use to visually separate long names from
short aliases.

## Flags

| Flag | Alias | Description |
|---|---|---|
| `--database` | `-db` | Name of the database to dump; comma-separated for multiple (`-db=a,b,c`), or `all` to dump every database on the server (required unless `--list-databases` is set) |
| `--username` | `-un` | Username to connect with (required) |
| `--password` | `-pw` | Password to connect with |
| `--hostname` | `-hn` | Host/IP of the database server (default `localhost`) |
| `--port-number` | `-pn` | Port to connect on (default `9000` for ClickHouse, `5432` for Postgres, `3306` for MySQL) |
| `--http-port` | `-hport` | HTTP port for `--format=native`'s raw data streaming (default `8123`) |
| `--database-type` | `-dt` | `clickhouse` \| `postgres` \| `mysql` (default `clickhouse`) |
| `--list-databases` | `-ld` | List databases available on the server and exit; no dump is taken, `--database` isn't required |
| `--schema-only` | `-so` | Dump only `CREATE` statements, no data |
| `--data-only` | `-do` | Dump only `INSERT` statements, no `CREATE`/`DROP` (assumes schema already exists at the destination) -- mutually exclusive with `--schema-only` |
| `--format` | `-fmt` | `sql` (portable `INSERT` statements, default) \| `native` (ClickHouse's own wire format, fastest but ClickHouse-only; requires `--data-only` -- see below) |
| `--add-drop-statement` | `-ads` | Precede each `CREATE` with `DROP ... IF EXISTS` (default `false` -- see below) |
| `--split-insert` | `-si` | Group row data into multi-row `INSERT` statements |
| `--split-insert-size` | `-sis` | Rows per multi-row `INSERT` (default 100; passing this implies `--split-insert`) |
| `--data-compact` | `-dc` | `true` = compact/machine-friendly single-line INSERTs, `false` = pretty/human-readable, one row per line (default `true`) |
| `--dump-mv-data` | `-dmvd` | Dump an explicit data snapshot for materialized views (default `false` -- see below) |
| `--split-dump-per-database` | `-sdpd` | With multiple `--database` values, one output file per database (default `true`); `false` combines them into one file |
| `--fetch-batch-size` | `-fbs` | Rows fetched per query for tables with a usable sorting key (default 100000) -- see below |
| `--fetch-retries` | `-fr` | Retry attempts per chunk on a transient network/connection error before giving up (default 5) |
| `--compress` | `-c` | Compress the output as it's written: `none`, `gzip`, `zip` (default `none`) |
| `--output` | `-o` | Output file path (default `<database>_<timestamp>.sql`, with `.gz`/`.zip` appended automatically when `--compress` is set, and `_<database>` inserted per file when splitting a multi-database dump) |

Two more flags exist outside the table above because they short-circuit
before any of the flags above are even parsed:

| Flag | Alias | Description |
|---|---|---|
| `--help` | `-h` | Print full usage (grouped flags, the raw flag list, and examples) and exit. Also shown for a bare `dbdump` with no arguments. |
| `--version` | `-v` | Print the build's version, commit, and build date, and exit |

## Examples

```sh
# List databases on a server before deciding what to dump
dbdump -ld -un=default -pw=secret -hn=10.0.0.5

# Single database, split-insert batches of 200, pretty-printed, gzip-compressed
dbdump -db=analytics -un=default -pw=secret -hn=10.0.0.5 -pn=9000 \
  -si -sis=200 -dc=false -c=gzip -o=analytics_dump.sql

# Multiple databases -> one file per database (default split behavior)
dbdump -db=analytics,billing,logs -un=default -pw=secret

# Multiple databases -> combined into a single file
dbdump -db=analytics,billing -un=default -pw=secret -sdpd=false -o=combined.sql

# Fastest possible dump (ClickHouse-only): structure as SQL, data as one Native-format zip
dbdump -db=analytics -un=default -pw=secret -so -o=schema.sql
dbdump -db=analytics -un=default -pw=secret -do -fmt=native -o=native_dump.zip

# ...and restoring that pair into another ClickHouse server
dbdump restore -un=default -pw=secret -hn=10.0.0.6 \
  --schema=schema.sql --data=native_dump.zip
```

Run `dbdump` with no arguments for the full flag reference and more examples.

## Multiple databases: `--database`/`-db` and `--split-dump-per-database`/`-sdpd`

`-db` accepts a comma-separated list (`-db=a,b,c`). Each database is
introspected and dumped independently -- dependency ordering, the
materialized-view handling below, and everything else in this document
applies per database; nothing is shared or ordered *across* databases.

By default (`-sdpd` / `--split-dump-per-database=true`), each database gets
its own output file, named by inserting `_<database>` before the
extension of `--output` (or the computed default). With `-sdpd=false`,
every database is written into a single combined file, one after another,
separated by a comment divider.

`-db=all` dumps every database on the server, resolved the same way as
`--list-databases` (so `system`/`information_schema`/`default` are
excluded there too). Since the list isn't known until after connecting,
`dbdump` prints what it resolved to before dumping anything. `all` can't
be combined with other database names (`-db=all,analytics` is rejected).

## `--list-databases`/`-ld`

Connects and prints every database on the server (one per line to stdout),
then exits without dumping anything. `--database` is not required with
this flag. Useful for discovering what's available before deciding what to
pass to `-db`.

ClickHouse-managed databases that are never a meaningful dump target are
always omitted: `system`, `information_schema`/`INFORMATION_SCHEMA`, and
`default` (ClickHouse's own scratch database, created on every install).
There's no flag to include them -- if you keep real tables in `default`,
pass `-db=default` directly; it works fine as a dump target even though it
doesn't show up in the `-ld` listing.

## `--add-drop-statement`/`-ads`

Off by default. With it off, every `CREATE` statement in the dump has no
`DROP` before it -- if the destination already has an object with that
name, the `CREATE` fails loudly (`Table already exists`) and the replay
stops right there, instead of silently dropping and replacing whatever
was already in that table. That's the safer default for a tool whose
whole job is generating a file full of schema-mutating statements: it
means running the dump against the wrong (e.g. production) database by
mistake fails fast instead of quietly wiping it out.

Turn it on (`-ads`) when you actually want drop-and-replace semantics --
recreating a database from scratch, refreshing a staging environment from
a snapshot, etc. Every object gets `DROP ... IF EXISTS` right before its
`CREATE`, with one exception: Views and MaterializedViews are dropped
once, up front, by the same preamble described in `--dump-mv-data` above
(not repeated again right before each one's own `CREATE` -- earlier
builds did this and printed the same `DROP TABLE IF EXISTS` for a view
twice).

## How dependency ordering works (ClickHouse)

ClickHouse's `system.tables.dependencies_table` column only tracks one
relationship (a materialized view's read dependency on its source table),
and even then only in the reverse direction of what's needed for ordering.
It does **not** track a materialized view's `TO`-target or a plain view's
source tables at all. `dbdump` builds a complete dependency graph by
combining that column (reversed) with best-effort parsing of each object's
DDL (`FROM`/`JOIN` clauses, `TO` targets, `Distributed` engine arguments,
and `Dictionary` `SOURCE(CLICKHOUSE(...))` clauses), then topologically
sorts the result. Any dependency cycle falls back to alphabetical order for
the affected objects, with a warning comment in the output file.

## Materialized view data: `--dump-mv-data`

This is the setting most likely to bite you, so it gets its own section.

A materialized view's "data" is really just the table it writes into --
either an explicit `TO <table>` target, or (if no `TO` clause) an internal
table ClickHouse manages for it. Either way, that data can be reproduced
two different ways on replay, and they are **not both safe at once**:

1. **Dump it explicitly** (`-dmvd` / `--dump-mv-data`): the target table's
   own data is written out as `INSERT` statements, same as any other
   table, giving an exact point-in-time snapshot.
2. **Let the trigger repopulate it**: create the materialized view first,
   then insert the source table's data -- ClickHouse's own MV trigger
   fires on each insert and writes the transformed rows into the target,
   live, during replay.

If both happen for the same rows, you get duplicates: the explicit
snapshot plus whatever the trigger re-adds on top of it. Which one
actually happens depends on how the destination is loaded relative to when
the materialized view exists there -- and that is DBA/tooling practice we
don't control. Most DBA workflows (and most schema-migration tools) create
structure first and load data second, splitting a dump into two phases by
statement type; a fair number just run the file top to bottom. Both are
common, and dumping MV data unconditionally breaks one of them.

**`--dump-mv-data=false` (default):** no materialized view's own data is
dumped, and neither is the data of any table that's an explicit
`TO`-target of one. To make that safe, `dbdump` also restructures the file
itself: every `CREATE`/`DROP` statement for every object comes first,
*then* every `INSERT` statement follows. That way even a plain top-to-bottom
replay has every materialized view already in place before any source
table's data loads, so the trigger does the repopulating -- correctly,
exactly once, matching how the majority of DBAs load a dump in practice
(structure, then data).

**`--dump-mv-data=true`:** the file keeps the original interleaved
structure (each entity's schema immediately followed by its own data, in
dependency order -- source tables before the views/MVs that read from
them), and every materialized view's target gets an explicit, deduplicated
data dump. This is the one to reach for if:
- the materialized view's query joins multiple source tables (a live
  trigger only fires on inserts to the table named in `FROM`; any `JOIN`ed
  table is looked up at *whatever state it's in* at trigger time, which can
  silently diverge from the original snapshot depending on load order), or
- the materialized view's query uses non-deterministic expressions
  (`now()`, `rand()`, etc.), which would compute different values on
  replay than what's actually stored today, or
- you know your replay process runs the file top to bottom, unmodified,
  and you want an exact snapshot rather than a live recomputation.

Regardless of this setting, every View and MaterializedView in the
database is always dropped in an upfront preamble before any table is
touched, so a destination that already has these objects defined (e.g.
re-running a dump against a previously-loaded database) can't leave an old
trigger running during the reload.

## Splitting structure and data: `--schema-only`/`-so` and `--data-only`/`-do`

Mutually exclusive. `--schema-only` writes every `CREATE` (and `DROP`, if
`--add-drop-statement` is set) with no `INSERT` statements at all.
`--data-only` is the mirror image: every `INSERT`, no `CREATE`/`DROP`,
on the assumption that the schema (including any materialized views)
already exists at the destination.

This pairs naturally with the default `--dump-mv-data=false` behavior
above: load a `--schema-only` dump first (creating every materialized
view), then a `--data-only` dump of the same database second -- as the
source tables' rows are inserted, the materialized views that already
exist trigger and populate their targets live, exactly as if you'd run
a single combined dump. Verified live: a `--schema-only` dump loaded into
an empty database, followed by a `--data-only` dump of the same source,
reproduced the source's materialized view output exactly.

`--data-only` uses the same rules as every other mode for which
entities' data gets written (see `--dump-mv-data` above) -- with the
default `--dump-mv-data=false`, a materialized view's own data is still
never dumped explicitly, since the point of this pairing is to let the
already-loaded MV's trigger do that work.

## Fastest dumps: `--format=native` and `dbdump restore`

`--format=native` (with `-do`) writes each table's data in ClickHouse's
own `Native` wire format instead of `INSERT` statements. Measured
speedups: **~3x faster / ~4x smaller** in local testing on a 2M-row
table, and **~10x faster on a real production dump** (a database that
took the SQL path 26 minutes finished in 2m41s over `--format=native`;
`done in 2m41.573s (10 table(s) total)`). The gap widens with table size,
because the SQL path's per-row cost is roughly constant per row while the
`Native` path's per-row cost is close to zero -- see the design section
below for why. That speed has real costs, though: the output isn't SQL,
isn't portable to anything but ClickHouse, and isn't human-readable. Use
`--format=sql` (the default) when portability or readability matters more
than raw speed; use `native` for ClickHouse-to-ClickHouse migrations
where it doesn't.

**Restore/import performance has not yet been measured against a
production-scale dump** -- the numbers above are dump-side only. Import
speed will depend on how fast ClickHouse's own `INSERT ... FORMAT Native`
parsing is server-side, which is a different bottleneck than the dump
side's client-side work.

The output is always a single `.zip` archive per database -- one
`<database>/<table>.native` entry per table -- never a loose directory of
per-table files, so it's one thing to `scp`/`rsync`/move around regardless
of how many tables a database has. `--compress=zip` DEFLATE-compresses
the entries inside; `--compress=none` (the default) stores them raw, but
it's still one `.zip` file either way. `--compress=gzip` isn't supported
here (gzip has no notion of "many named entries in one stream" the way
zip does) and is rejected with an error explaining the alternative.

Because `Native`-format files carry no schema, `--format=native` requires
`--data-only` and is meant to be paired with a separate `--schema-only`
SQL dump, exactly like the `--schema-only`/`--data-only` pairing above --
the same live-trigger repopulation story for materialized views applies
here too.

### Design: how the dump side actually works

**No decoding, by design.** Every other data path in `dbdump` reads rows
through the ClickHouse Go driver, which decodes each row into typed Go
values via reflection and then formats each value back into SQL text.
That per-row work is most of what the SQL path spends its time on.
`--format=native` skips it entirely: `SELECT * FROM db.table FORMAT
Native` asks the server to return its own internal columnar block
format -- close to what's already sitting in memory server-side -- and
`dbdump` just copies those bytes verbatim from the HTTP response body
into the output file (`io.Copy`, no `Scan`, no reflection, no string
building). That's the entire source of the speedup.

**Two connections, two jobs.** Metadata work (introspecting tables,
resolving dependency order, running `count()` and the range-boundary
query below) still goes over the same native TCP protocol connection
used everywhere else in `dbdump`. Row *data* goes over a separate plain
HTTP connection instead, because getting `FORMAT Native` as a raw,
undecoded byte stream isn't something the native-protocol Go driver's
API supports -- it's built entirely around row-by-row `Scan`.

**Chunking without decoding.** The SQL path paginates a large table by
cursor (`WHERE key > last_seen_value`), which requires decoding each
chunk's last row to build the next chunk's query -- impossible here,
since the whole point is *not* decoding the bytes. Instead:

1. Pick the table's *leading* sorting-key column (composite keys just use
   the first column -- quantile functions take one argument, and
   splitting on it is still enough to partition every row into exactly
   one range).
2. `SELECT count()` to decide how many ranges to use
   (`rowCount / --fetch-batch-size`, capped at 256 regardless of table
   size).
3. Compute every range boundary in **one query**:
   `SELECT quantiles(0.02, 0.04, ..., 0.98)(key) FROM table` -- a single
   aggregate pass over the table, not one query per boundary.
4. Turn those boundary values into non-overlapping `WHERE` predicates
   (`key <= b1`, `b1 < key <= b2`, ..., `key > bN`) and fetch each range
   independently.

*(An earlier version sampled each boundary individually via `ORDER BY key
LIMIT 1 OFFSET n`, on the assumption that MergeTree's physical ordering
made that cheap. It doesn't: the primary index accelerates* range
*filtering, not* row-position *seeking, so `OFFSET` still streams and
discards roughly `n` rows every time. On a real ~200M-row table with the
default chunk size that meant ~2,000 boundary queries at climbing
offsets -- quadratic-ish, and it ran for 25 minutes without producing a
single byte of output before the `quantiles()` rewrite fixed it.)*
`quantiles()` doesn't support every column type -- notably not `String` --
so a key whose leading column is a type it rejects falls back to a single
unchunked fetch for that table, logged when it happens.

**Retry safety.** Each range's HTTP response is buffered in memory in
full before a single byte is written to the real output (the zip entry).
Combined with ranges being static (fixed `WHERE` bounds computed up
front, not derived from a previous chunk's result), this makes a retry
trivially safe: a failed attempt re-issues the exact same query, and
since nothing was written to the permanent output yet, there's no way to
end up with corrupt or duplicated bytes. `--fetch-batch-size` and
`--fetch-retries` apply the same way they do for the SQL path. Progress
(boundary computation, then each range) is printed as it happens,
specifically so a stuck or slow run is visible rather than a silent
black box.

### Restoring

A `--format=native` dump isn't a single-file SQL replay -- `Native` files
need `INSERT INTO table FORMAT Native`, not a generic SQL client.
`dbdump restore` handles both halves of the pair:

```sh
dbdump restore -un=default -pw=secret -hn=<host> \
  --schema=schema.sql --data=native_dump.zip
```

`--schema` and `--data` can be passed independently (schema-only or
data-only restore) or together. `--schema` is applied first, over the
native TCP protocol; `--data` must be a `.zip` archive in the layout
`--format=native` writes, and each `<database>/<table>.native` entry
inside it is loaded via an HTTP `INSERT ... FORMAT Native`. Loading is
the mirror image of dumping: `RestoreNative` takes a
`func() (io.ReadCloser, error)` rather than a fixed reader, specifically
so a retry can reopen the zip entry from scratch (`zip.File.Open` is
safely callable more than once) instead of needing a seekable stream, and
`archive/zip` transparently decompresses an entry regardless of whether
it was DEFLATE-compressed or stored raw, so this works the same way for
either `--compress` setting the dump used. Run `dbdump restore` with no
arguments for its full flag reference.

## Data dump semantics (ClickHouse)

- Plain `View`s have no storage of their own and are never dumped with data.
- `Distributed`, `Dictionary`, `Merge`, `Buffer`, streaming engines
  (Kafka/RabbitMQ/NATS/S3Queue), and similar source/passthrough engines are
  schema-only; their data lives elsewhere.
- A `MaterializedView` without a `TO` clause owns an internal
  `.inner_id.<uuid>` table that is recreated with a fresh UUID every time
  the view's `CREATE` statement runs, so that internal table is excluded
  from the dump entirely. When `--dump-mv-data=true`, its data is dumped
  through the view's own name instead (`INSERT INTO db.mv_name ...`, which
  ClickHouse routes to whatever internal storage is currently attached).

## Large tables: `--fetch-batch-size`/`-fbs` and `--fetch-retries`/`-fr`

A table with a usable sorting key (i.e. `system.tables.sorting_key` isn't
empty or `tuple()` -- true for essentially every real MergeTree-family
table) is never read with one unbounded `SELECT * FROM table`. Instead
it's paginated by key range: `dbdump` fetches `--fetch-batch-size` rows
at a time (default 100,000), ordered by the table's own sorting key, using
`WHERE (key...) > (last...)` to pick up where the previous chunk left off
(row-wise tuple comparison, so this works the same whether the key is one
column or several). Each chunk is buffered in memory and only written to
the output file once it completes in full.

This matters once a table gets big enough that reading it takes real time.
A single very long-running streaming query is exactly the kind of thing a
busy server can stall on for minutes -- background merges, resource
contention, anything -- and clickhouse-go's read timeout (5 minutes by
default) then kills the connection. Without chunking, that failure costs
the entire table's progress; you start over from row zero. With chunking,
a transient failure only costs the current chunk: `dbdump` reconnects and
retries it (up to `--fetch-retries` times, default 5, with exponential
backoff) using the exact same key range, then continues from there.
Because the previous chunk's cursor is only advanced after a chunk
succeeds, and a failed chunk's buffered output is discarded rather than
written, a retry can never produce duplicate or missing rows in the
output file.

Tables with no usable sorting key (Log-family engines, or an explicit
`ORDER BY tuple()`) fall back to the original single-query read, since
there's no key to paginate by.

## Compressed output: `--compress`

`--compress=gzip` or `--compress=zip` wraps the output file in a streaming
compressor: SQL text is compressed incrementally as `dbdump` generates it
(each `Write` call flows straight through gzip's DEFLATE stream or the
zip entry's DEFLATE stream), not buffered in full and compressed as a
separate pass afterward. Both formats produce standard, valid archives --
verifiable with `gzip -t` / `unzip -t`, and openable with `gunzip`, `unzip`,
7-Zip, WinRAR, or your OS's built-in archive tool.

If `--output` doesn't already end in the right extension, it's appended
automatically (`.gz` for gzip, `.zip` for zip). Note that the zip format's
central directory (its file index) is inherently written at `Close()` time
regardless of streaming -- that's a property of the zip container format
itself, not a sign that compression was deferred to the end; the actual
per-chunk compression work happens as data streams in.

## Known limitations

- Named `Tuple` columns are formatted from a Go map, so element order in
  the emitted literal is not guaranteed to match the tuple's declared field
  order. Unnamed tuples and arrays are unaffected.
- Cross-database dependencies (e.g. a dictionary sourced from a different
  database) are not resolved; only relationships within the dumped
  database are ordered.
- With `--dump-mv-data=false` (default), a materialized view whose query
  joins multiple source tables can produce results that diverge from the
  original snapshot, depending on the relative load order of those tables
  during replay (see the `--dump-mv-data` section above). Use
  `--dump-mv-data=true` for databases with join-based materialized views.
- `--format=native`'s range splitting uses `quantiles()`, an approximate
  aggregate, so ranges on heavily skewed data (a few key values with
  disproportionately many rows) can end up noticeably uneven in size.
  This doesn't affect correctness -- every row still lands in exactly one
  range -- only how evenly the work is split.
- `--format=native` chunking splits on the table's leading sorting-key
  column only. `quantiles()` doesn't support every type -- notably not
  `String` -- so a table whose leading key column is such a type dumps
  as a single unchunked fetch instead of being chunked, which reintroduces
  the original large-table timeout risk for that specific table.

## Development

```sh
go build ./...
go vet ./...
go test ./...
```

## Building release binaries

`scripts/build.sh` cross-compiles for macOS, Linux, and Windows on both
amd64 and arm64, embedding version/commit/date via `-ldflags`.

```sh
make build            # host OS/arch only, into ./dist
make build-all         # all 6 platform/arch combos, into ./dist
make build-archives    # all platforms, packaged as .tar.gz/.zip + checksums.txt
make clean              # remove ./dist
```

Or call the script directly for more control:

```sh
scripts/build.sh --local              # host only
scripts/build.sh                      # all platforms
scripts/build.sh --archive            # all platforms, packaged
scripts/build.sh --clean --archive    # wipe dist/ first
VERSION=v1.2.3 scripts/build.sh       # pin the embedded version string
```

Every run writes `dist/checksums.txt` (sha256, verifiable with `shasum -a
256 -c checksums.txt` or `sha256sum -c checksums.txt`). Check the embedded
version of any binary with `dbdump --version`.

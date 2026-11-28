# Chapter 9 — Adding a Backend

The best way to understand a program is to extend it. This chapter
plans a MySQL backend from the stub that's already registered. It
isn't a finished implementation. It's the order of work, with each
step leaving something that works and can be shipped, and the places
where MySQL will make you think.

## The plan

```mermaid
graph TD
    S1["1. Connect, Close, ListDatabases"] --> S2["2. Introspect and sort"]
    S2 --> S3["3. Dump with --only=schema"]
    S3 --> S4["4. Exec: replay schema.sql"]
    S4 --> S5["5. Portable schema, both halves"]
    S5 --> S6["6. Portable data, both halves"]
    S6 --> S7["7. Native, or a clear refusal"]
    S7 --> S8["8. Finalize, if needed"]
```
*Each step adds a command that works. After step 5, MySQL schemas can
move to and from both existing engines. After step 6, so can their
data.*

**Step 1: connect and list.** Replace the stub's `Connect`, `Close`
and `ListDatabases`. MySQL, like ClickHouse, can reach every database
from one connection, so a single `*sql.DB` is enough, with no cache
like the one Postgres needs. Filter out `mysql`,
`information_schema`, `performance_schema` and `sys`, just as the other
backends filter their own system databases. After this step,
`dbdr list-databases -e=mysql` works.

**Step 2: introspect and sort.** Postgres is the closer model, since
MySQL has real foreign keys and an `information_schema`. Copy its shape:
a `introspectRelations` pass over `information_schema.tables`, then
small passes for columns, keys and view definitions. For view
dependencies, `information_schema.view_table_usage` exists only in
MySQL 8.0.13 and later. On older servers you need a fallback, and the
ClickHouse `FROM`/`JOIN` regular expression is one. Copy `order.go`
exactly, and test it with hand-built entities.

**Step 3: schema dump.** MySQL will give you each object's DDL with
`SHOW CREATE TABLE` and `SHOW CREATE VIEW`, which is the same shortcut
ClickHouse's `create_table_query` gives. Use it. A view's `DEFINER`
clause names a user who may not exist at the destination, so decide
whether to strip it, and document the decision.

**Step 4: replay.** `Exec` runs one statement. `CREATE DATABASE IF NOT
EXISTS` exists in MySQL, so there's nothing like the Postgres
`CREATE DATABASE` handling, but a `USE` after it is needed, or the
schema writer must qualify every name. Qualifying names is the better
choice, because then statements don't depend on session state.

**Step 5: portable schema.** Add `ParseMySQLType` and
`Type.RenderMySQL` to `internal/schema`, next to the other two pairs.
This is where MySQL needs the most thought:

| MySQL | Kind | Note |
|---|---|---|
| `tinyint(1)` | `bool` | by convention only; a real `tinyint(1)` holding 2 would be wrong |
| `int unsigned`, `bigint unsigned` | `uint` 32, 64 | MySQL has the unsigned types Postgres lacks |
| `decimal(p,s)` | `decimal` | |
| `datetime`, `timestamp` | `datetime` | `timestamp` is stored in UTC, `datetime` isn't |
| `json` | `json` | |
| `enum(...)`, `set(...)` | `string` | the same compromise as ClickHouse `Enum` |
| `binary(16)` | `bytes` | often a UUID, which there is no way to tell |

Write the table as test cases before writing the functions.

**Step 6: portable data.** On the dump side, scan into the canonical
Go types of Chapter 6. On the load side, use the fastest bulk path the
driver offers. `LOAD DATA LOCAL INFILE` from an `io.Reader` is fastest.
Multi-row `INSERT`s of a few thousand rows are the portable fallback.
Reuse the chunking idea from Chapter 5 for large tables. MySQL has no
`quantiles()`, but a cursor on the primary key works just as it does in
the SQL path.

**Step 7: native.** MySQL has no binary bulk format that is both
documented and stable enough to copy as bytes. Return a clear error
from `DumpNative` and `RestoreNative` that points to
`--format=portable`, as the Postgres SQL `Dump` points to native.

**Step 8: finalize.** Probably nothing, unless you decide to turn off
foreign key checks during the load (`SET FOREIGN_KEY_CHECKS = 0`), in
which case `Finalize` is where you turn them back on.

## What not to change

A new backend should need changes in exactly three places: its own
package, `internal/schema` (for one more `Parse`/`Render` pair), and
the blank import in `main.go`. If you find yourself editing
`restore.go`, `dumper.go`, or another backend, stop and ask whether the
interface is missing something. If it is, change the interface on
purpose, in its own commit. Don't add a special case for one engine.

## Before you send it

- Add the engine to the README's flag table and its "Known
  limitations" list. Say exactly which formats work.
- Add a MySQL half to `shop-database.sql` that holds the same data, so
  that the totals in Chapter 8 hold for three engines.
- Run every portable direction that involves the new engine, and
  compare the totals.

## Exercises

**Exercise 9-1.** Do steps 1 to 4. Confirm that `dbdr restore -e=mysql
-s=schema.sql` reproduces the `shop` schema on a fresh MySQL server.

**Exercise 9-2.** Write `ParseMySQLType` and `RenderMySQL`, with the
table above as tests. Then dump `shop` from ClickHouse as portable,
restore it into MySQL, and check that `orders.id` is
`bigint unsigned`, not a decimal. Why does MySQL need no origin marker
for that column, when Postgres does?

**Exercise 9-3.** Finish steps 5 and 6, and add the MySQL rows to the
integration harness from Exercise 8-1.

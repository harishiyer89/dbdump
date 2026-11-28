# Chapter 3 — The Dumper Interface

`internal/dumper/dumper.go` is the most important file in the
repository, and one of the shortest. It declares one interface and a
map. Everything engine-specific lives behind the interface. Everything
else is written against it.

## The interface

These are the methods, grouped by what calls them:

```go
type Dumper interface {
    // lifecycle
    Connect(ctx context.Context, cfg *config.Config) error
    Close() error

    // discovery
    ListDatabases(ctx context.Context) ([]string, error)

    // --format=sql
    Dump(ctx context.Context, w io.Writer, cfg *config.Config) error

    // --format=native
    DumpNative(ctx context.Context, zipPath string, cfg *config.Config) ([]string, error)
    RestoreNative(ctx context.Context, cfg *config.Config, database, table string,
        open func() (io.ReadCloser, error)) error

    // --format=portable
    DumpPortableSchema(ctx context.Context, w io.Writer, cfg *config.Config) error
    DumpPortableData(ctx context.Context, outputBase string, cfg *config.Config) ([]string, error)
    ApplyPortableSchema(ctx context.Context, cfg *config.Config, db *schema.Database) error
    LoadPortableData(ctx context.Context, cfg *config.Config, r io.Reader) error

    // restore plumbing
    Exec(ctx context.Context, statement string) error
    Finalize(ctx context.Context, cfg *config.Config) error
}
```

Read the portable group twice, because it holds the central idea of
the design. Its methods come in two halves:

- **`DumpPortableSchema` and `DumpPortableData` are about the source.**
  They know how to read *their own* engine and turn what they find into
  the neutral form. They never ask where the data is going.
- **`ApplyPortableSchema` and `LoadPortableData` are about the
  destination.** They know how to turn the neutral form into *their
  own* DDL and bulk-load calls. They never ask where the data came
  from.

```mermaid
graph LR
    CH1["ClickHouse<br/>DumpPortable*"] --> N["neutral form<br/>.dbschema + .dbdata"]
    PG1["Postgres<br/>DumpPortable*"] --> N
    MY1["MySQL<br/>DumpPortable*"] -.-> N
    N --> CH2["ClickHouse<br/>Apply/Load"]
    N --> PG2["Postgres<br/>Apply/Load"]
    N -.-> MY2["MySQL<br/>Apply/Load"]
```
*N engines need 2N methods, not N² converters. A new engine that
implements both halves can exchange data with every existing engine,
in both directions, and none of them has to change.*

## The registry

```go
type Factory func() Dumper

var registry = map[config.DatabaseType]Factory{}

func Register(dbType config.DatabaseType, factory Factory) {
    registry[dbType] = factory
}

func New(dbType config.DatabaseType) (Dumper, error) {
    factory, ok := registry[dbType]
    if !ok {
        return nil, fmt.Errorf("database type %q is not implemented yet", dbType)
    }
    return factory(), nil
}
```

Each backend registers itself in `init`:

```go
func init() {
    dumper.Register(config.Postgres, New)
}
```

The map is written only during initialization, before `main` runs, so
it needs no lock.

## Two ways to hold a connection

The interface hides a real difference between the engines, and the way
it does so is worth copying.

A **ClickHouse** connection can reach every database on the server.
Tables are named `database.table`. So the ClickHouse `Dumper` holds a
single `driver.Conn` and reads `cfg.Database` on each call.

A **Postgres** connection belongs to one database for its whole life,
and there is no cross-database query. So the Postgres `Dumper` keeps a
small cache:

```go
type Dumper struct {
    hostname string
    port     int
    username string
    password string

    conns map[string]*pgx.Conn // database name -> live connection

    currentDatabase string
}
```

`ensureDB(ctx, name)` returns the cached connection for `name`, opening
it the first time. Every exported method goes through `ensureDB`, so
the command never needs to know that Postgres works differently.

`Exec` has to go one step further. It is called with nothing but a
statement, for each line of a `schema.sql`. So it watches for
`CREATE DATABASE`:

```go
if name, ok := parseCreateDatabase(statement); ok {
    maint, err := d.ensureDB(ctx, maintenanceDatabase)
    ...
    maint.Exec(ctx, fmt.Sprintf("CREATE DATABASE %s", quoteIdent(name)))
    d.currentDatabase = name
    ...
}
```

It creates the database from the `postgres` maintenance connection
(Postgres won't let you create the database you're connected to). If
the database already exists, that's fine. Then it routes every later
statement to the new database, much as `\c` does in `psql`. Because of
this, `dbdr restore` can replay a Postgres schema file without
`CREATE DATABASE IF NOT EXISTS`, which Postgres doesn't have.

When your engine differs from the others, hide the difference the same
way. The interface should look the same from outside.

## Contracts the signatures don't show

A few rules aren't visible in the method signatures, and the command
relies on them:

1. **`Dump` writes to `w` and nothing else.** No files and no standard
   output. Progress goes to standard error.
2. **`DumpNative` and `DumpPortableData` return every path or entry
   they wrote, and on failure they remove everything they created.**
   The command counts the paths in its summary line. A failed dump
   must leave nothing behind that a later `restore` could mistake for
   a complete artifact.
3. **`RestoreNative` takes an opener, not a reader.** `open` is called
   again for every retry, so each attempt starts from the first byte.
   A zip entry can't be rewound, but it can be reopened.
4. **`Finalize` runs once, at the end, and only if data was loaded in
   this run.** [Chapter 7](07-restore.md) explains why "only if" is
   there.
5. **Every method uses `cfg.Database`, never the first element of
   `cfg.Databases`.** The command sets it before each call.

## The stub

`internal/dumper/mysql/mysql.go` registers a `Dumper` whose every method
returns the same error:

```go
func (d *Dumper) Connect(ctx context.Context, cfg *config.Config) error {
    return fmt.Errorf("database type %q is not implemented yet", config.MySQL)
}
```

It exists so that `-e=mysql` gets a clear answer instead of "unknown
engine", and so that adding MySQL means filling in methods rather than
wiring anything up. [Chapter 9](09-adding-a-backend.md) does exactly
that.

## Exercises

**Exercise 3-1.** Write a `dumper.Dumper` that records every call made
to it in a slice and returns canned results. Use it to test
`dumpSplit` without a database. What does the test show about the
order in which `cfg.Database` changes?

**Exercise 3-2.** `RestoreNative` takes `func() (io.ReadCloser,
error)`. Rewrite it in your head to take an `io.Reader` instead, and
list everything in `restore.go` that would have to change to keep
retries correct.

**Exercise 3-3.** The interface has twelve methods, and a backend that
only wants to support `--format=sql` must still write all of them.
Sketch how it could be split into smaller interfaces (`SchemaDumper`,
`NativeDumper`, ...), with the command checking support through a type
assertion. What would the error messages look like?

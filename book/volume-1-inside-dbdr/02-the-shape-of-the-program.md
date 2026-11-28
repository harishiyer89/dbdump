# Chapter 2 — The Shape of the Program

Before reading any function closely, it helps to know where things are
and which way the dependencies point. This chapter is a map. After
that it follows one run from `os.Args` to the first byte written, and
ends with the configuration every other part of the program reads.

## The source tree

```
cmd/dbdr/                 the command: dispatch, output files, restore
  main.go                 dump entry point; chooses a format path
  restore.go              dbdr restore
  list_databases.go       dbdr list-databases
  output.go               thin wrappers over internal/compress
  version.go              version, commit, date (set by -ldflags)

internal/config/          flags, validation, defaults
  config.go               Config and Parse
  password.go             DBDR_PASSWORD, terminal prompt, stdin

internal/dumper/          the engine-neutral contract
  dumper.go               the Dumper interface and its registry
  clickhouse/             the ClickHouse backend
  postgres/               the Postgres backend
  mysql/                  a stub that refuses every call

internal/schema/          the engine-neutral schema (portable format)
internal/portable/        the engine-neutral row format
internal/compress/        gzip, zip and plain output; file naming

scripts/build.sh          cross-compiles release binaries
Makefile                  build, test, vet, run
```

The packages are layered, and the layers only point one way:

```mermaid
graph TD
    CMD["cmd/dbdr"] --> DUMPER["internal/dumper"]
    CMD --> CONFIG["internal/config"]
    CMD --> COMPRESS["internal/compress"]
    DUMPER --> CONFIG
    CH["dumper/clickhouse"] --> DUMPER
    PG["dumper/postgres"] --> DUMPER
    CH --> SCHEMA["internal/schema"]
    CH --> PORTABLE["internal/portable"]
    PG --> SCHEMA
    PG --> PORTABLE
    PORTABLE --> SCHEMA
    CMD -. "blank import (init only)" .-> CH
    CMD -. "blank import (init only)" .-> PG
```
*The command knows the interface, not the engines. The engines know
the neutral formats, but the neutral formats know nothing about any
engine.*

The dotted edges are the only place `cmd/dbdr` names a backend:

```go
_ "github.com/harishiyer89/dbdump/internal/dumper/clickhouse"
_ "github.com/harishiyer89/dbdump/internal/dumper/postgres"
```

A blank import runs the package's `init` function and does nothing
else, and each backend's `init` registers it with `internal/dumper`.
Delete one of these lines and that engine disappears from the program.
Nothing else breaks.

The two backends lay out their files the same way, so once you know
one you can find your way around the other:

| File | Holds |
|---|---|
| `<engine>.go` | `Connect`, `Close`, `Exec`, `ListDatabases`, the SQL `Dump` |
| `entity.go` | the in-memory model of one introspected object |
| `introspect.go` | the catalog queries that build the entities |
| `order.go` | the topological sort |
| `schema.go`, `ddl.go` | writing `CREATE` and `DROP` text |
| `native.go` | `--format=native`, both directions |
| `xportable.go` | `--format=portable`, both directions |
| `format.go` | turning values into SQL literals |

## Building and testing

```bash
make test        # go test ./...
make vet         # go vet ./...
make build       # a binary for this machine, in dist/
make build-all   # every platform listed in scripts/build.sh
make run ARGS="list-databases -un=default"
```

Everything builds with `CGO_ENABLED=0`, so there's no C toolchain to
install. `scripts/build.sh` passes `-ldflags -X` to set `main.version`,
`main.commit` and `main.date`. That is the whole mechanism behind
`dbdr --version`.

## The life of a run

Take the dump from the last chapter:

```bash
dbdr -db=shop -un=default --split-insert-size=10000 -o=shop.sql
```

`main` calls `run(os.Args[1:])`, which looks at the first argument
before anything is parsed:

```go
if len(args) > 0 && args[0] == "restore" {
    return runRestore(args[1:])
}
if len(args) > 0 && args[0] == "list-databases" {
    return runListDatabases(args[1:])
}
cfg, err := config.Parse(args)
```

Each subcommand has its own `flag.FlagSet`, so a flag that only makes
sense for dumping never shows up in `restore --help`. Anything that
isn't a subcommand is a dump and goes to `config.Parse`.

With a `Config` in hand, `run` asks the registry for a backend,
connects, and if `-db=all` was given, replaces "all" with the real list
of databases. This can only happen after connecting, because only the
server knows the list. Then it picks a path by format:

```mermaid
graph TD
    R["run"] --> P{"cfg.Format"}
    P -->|portable| DP["dumpPortable"]
    P -->|native| DN["dumpNative"]
    P -->|sql| N{"how many databases?"}
    N -->|one| DC["dumpCombined"]
    N -->|several| DS["dumpSplit"]
    DP --> M1["DumpPortableSchema or DumpPortableData"]
    DN --> M2["DumpNative, one .zip per database"]
    DC --> M3["Dump into one file"]
    DS --> M3b["Dump into one file per database"]
```
*Four ways out of `run`, and each one is a loop over `cfg.Databases`
that calls one `Dumper` method per database.*

Every one of these loops does the same thing at the top:

```go
for _, dbName := range cfg.Databases {
    cfg.Database = dbName
    ...
}
```

`Config.Databases` is the list the user asked for. `Config.Database` is
the one being dumped right now. Backends only ever read the singular
field. This is how a backend can be written as if there were only one
database in the world.

## Who opens the file

The answer depends on the format, and it explains the shape of the
interface:

- **SQL and portable schema.** The command opens the file through
  `compress.Open`, wraps it in a `bufio.Writer`, and passes the backend
  an `io.Writer`. The backend never touches the filesystem.
- **Native and portable data.** The backend gets a *path* and creates
  its own files. A native dump writes one zip entry per table. A
  portable data dump decides table by table whether to put the rows in
  the main file or give the table a file of its own.

The command's loops are careful about errors. They always flush and
close, and then, if any of the three steps failed, delete the file:

```go
dumpErr := d.Dump(ctx, bw, cfg)
flushErr := bw.Flush()
closeErr := wc.Close()
discardOnFailure(actualPath, dumpErr, flushErr, closeErr)
if dumpErr != nil {
    return fmt.Errorf("database %q: %w", dbName, dumpErr)
}
```

An error from `Close` is never thrown away. A gzip writer that fails on
close has lost its trailer, and the file is useless. And a dump that
fails never leaves its file behind. That's the important part. A
truncated SQL file whose last statement happens to be complete, or a
gzip stream closed cleanly after the failure, *looks* finished, and
replaying it would restore part of a database with no warning at all.
The progress lines on standard error still show how far the dump got,
and that is all you need to diagnose it. Backends that write their own
files follow the same rule. `DumpNative` and `DumpPortableData` record
every path they create in a `compress.Created` and remove them all on
failure. When several databases are dumped and one fails, the files of
the databases that finished before it are kept, because they are
complete.

## Output naming

When no `-o` is given, `applyDefaultsAndValidate` makes up a name with a
timestamp:

| Case | Default name |
|---|---|
| SQL, one database | `<database>_<yyyymmdd_hhmmss>.sql` |
| SQL, several databases | `dbdr_<ts>.sql`, then `_<database>` inserted per file |
| native | `dbdr_native_<ts>.zip` |
| portable schema | `dbdr_portable_<ts>.dbschema` |
| portable data | `dbdr_portable_<ts>.dbdata` |

Two small functions in `internal/compress` do the rest. `EnsureExt`
appends an extension if it is missing, so `-o=x --compress=gzip` becomes
`x.gz`. `InsertSuffix` puts `_<name>` before the extension, so
`shop.dbdata` and table `orders` give `shop_orders.dbdata`. The same
function names per-database and per-table files, so the restore side
can find them again with the same rule.

## The configuration

`internal/config/config.go` turns flags into a `Config` and refuses
combinations that make no sense. Three habits run through it. Follow
them when you add a flag.

**Every long flag has a short alias, held in a separate variable.** The
two are merged with `firstNonEmpty(short, long)`, so the short form
wins if both are given:

```go
fs.StringVar(&database, "database", "", "...")
fs.StringVar(&database2, "db", "", "Alias for --database")
...
cfg.Database = firstNonEmpty(database2, database)
```

**"Unset" and "zero" are different things when zero means something.**
Most numeric flags treat 0 as "use the default". `--fetch-retries=0`
means "don't retry", so the code asks the flag set whether the flag was
actually given:

```go
cfg.FetchRetries = 5
fs.Visit(func(f *flag.Flag) {
    if f.Name == "fetch-retries" {
        cfg.FetchRetries = fetchRetries
    }
})
```

**Cross-flag rules live here, not in the backends.** For example,
native needs `--only=data`, portable needs `--only=schema` or
`--only=data`, native output can't be gzipped (it's already a zip), and
`-db=all` can't be mixed with names. By the time a backend sees a
`Config`, it is consistent, and the backend doesn't check it again.

The password is the one value that never comes from a flag.
`ResolvePassword` tries the `DBDR_PASSWORD` environment variable, then
a prompt with echo turned off if standard input is a terminal, then one
line read from standard input. Anything on a command line is visible to
every user of the machine through `ps`, and it ends up in shell history.

Encryption is configured in the same place, and shared the same way.
`RegisterTLSFlags` (`tls.go`) adds `--tls`, `--tls-ca` and
`--tls-server-name` to whichever flag set it's given, so dump, `restore`
and `list-databases` all accept them, and it returns a function that
validates them after parsing. `TLS.ClientConfig` turns the result into a
`*tls.Config`, the one object both backends pass to their drivers. The
default port depends on it too: `DefaultPort(engine, tlsEnabled)` gives
9440 for ClickHouse with TLS and 9000 without. Keep it that way when you
add an engine. A connection setting that only one command understands is
a bug waiting to happen, as restore's old port default showed.

## Exercises

**Exercise 2-1.** Add a `--quiet` flag that suppresses the progress
lines on standard error. Where is the cleanest place to apply it,
without passing a new argument through every function that prints?

**Exercise 2-2.** `-db=all` is rejected when combined with another
name. Write the table-driven test cases for that rule in
`config_test.go`, including `-db=ALL` and `-db=" all "`.

**Exercise 2-3.** Delete the Postgres blank import from `main.go` and
run `dbdr -e=postgres ...`. Read the error, then find the line that
produces it.

**Exercise 2-4.** `dumpCombined` and `dumpSplit` are nearly the same
function. Combine them into one without changing a single byte of
output or a single file name. Run the tests to show you haven't.

package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/littlebitlabs/dbdump/internal/compress"
	"github.com/littlebitlabs/dbdump/internal/config"
	"github.com/littlebitlabs/dbdump/internal/dumper"
	"github.com/littlebitlabs/dbdump/internal/schema"
)

// restoreArgs holds the parsed flags for the `dbdump restore` subcommand.
type restoreArgs struct {
	Hostname     string
	Port         int
	HTTPPort     int
	Username     string
	Password     string
	DatabaseType config.DatabaseType

	SchemaPath string // optional path to a schema.sql or .dbschema produced by `dbdump -so`
	DataPath   string // optional path to the .zip (native) or .dbdata (portable) produced by `dbdump -do`
	Database   string // destination database name; required for a .dbdata-only restore (no --schema given)

	FetchRetries int
}

func runRestore(args []string) error {
	rargs, err := parseRestoreArgs(args)
	if err != nil {
		return err
	}

	d, err := dumper.New(rargs.DatabaseType)
	if err != nil {
		return err
	}

	connCfg := &config.Config{
		Hostname:     rargs.Hostname,
		Port:         rargs.Port,
		HTTPPort:     rargs.HTTPPort,
		Username:     rargs.Username,
		Password:     rargs.Password,
		DatabaseType: rargs.DatabaseType,
		FetchRetries: rargs.FetchRetries,
		Database:     rargs.Database,
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	fmt.Fprintf(os.Stderr, "connecting to %s at %s:%d as %q...\n", rargs.DatabaseType, rargs.Hostname, rargs.Port, rargs.Username)
	if err := d.Connect(ctx, connCfg); err != nil {
		return err
	}
	defer d.Close()

	portableSchema := strings.HasSuffix(rargs.SchemaPath, ".dbschema")
	portableData := strings.HasSuffix(rargs.DataPath, ".dbdump")
	if rargs.SchemaPath != "" && rargs.DataPath != "" && portableSchema != portableData {
		return fmt.Errorf("--schema and --data must both be portable (.dbschema/.dbdump) or both same-engine (schema.sql/.zip), not a mix")
	}

	var portableDB *schema.Database // set when --schema is a .dbschema; used to locate --data's per-table files below
	if rargs.SchemaPath != "" {
		if portableSchema {
			db, err := loadPortableSchemaFile(rargs.SchemaPath)
			if err != nil {
				return err
			}
			portableDB = db
			if connCfg.Database == "" {
				connCfg.Database = db.Name
			}
			fmt.Fprintf(os.Stderr, "applying portable schema from %s (database %q, %d table(s)) -> %s...\n", rargs.SchemaPath, db.Name, len(db.Tables), rargs.DatabaseType)
			start := time.Now()
			if err := d.ApplyPortableSchema(ctx, connCfg, db); err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "schema applied in %s\n", time.Since(start).Round(time.Millisecond))
		} else {
			if err := restoreSchema(ctx, d, rargs.SchemaPath); err != nil {
				return err
			}
		}
	}

	if rargs.DataPath != "" {
		if portableData {
			if connCfg.Database == "" {
				return fmt.Errorf("--database (or -db) is required to load %s without a paired --schema", rargs.DataPath)
			}
			var tables []schema.Table
			if portableDB != nil {
				tables = portableDB.Tables
			}
			if err := restorePortableData(ctx, d, connCfg, rargs.DataPath, tables); err != nil {
				return err
			}
		} else {
			if err := restoreData(ctx, d, connCfg, rargs.DataPath); err != nil {
				return err
			}
		}
	}

	if rargs.SchemaPath == "" && rargs.DataPath == "" {
		return fmt.Errorf("nothing to do: pass --schema and/or --data")
	}

	// Finalize only after data was actually loaded in this invocation --
	// a schema-only restore has nothing yet for it to act on (e.g.
	// Postgres's Finalize refreshes materialized views against
	// just-restored base tables; running it before any data exists would
	// "successfully" refresh them empty and leave them looking done,
	// permanently skipping the real refresh once data does load in a
	// later --data-only invocation).
	if rargs.DataPath != "" {
		if err := d.Finalize(ctx, connCfg); err != nil {
			return fmt.Errorf("finalize: %w", err)
		}
	}

	return nil
}

func restoreSchema(ctx context.Context, d dumper.Dumper, schemaPath string) error {
	stmts, err := readSQLStatements(schemaPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", schemaPath, err)
	}

	fmt.Fprintf(os.Stderr, "applying schema from %s (%d statement(s))...\n", schemaPath, len(stmts))
	start := time.Now()
	for i, stmt := range stmts {
		if err := d.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("%s: statement %d/%d: %w", schemaPath, i+1, len(stmts), err)
		}
	}
	fmt.Fprintf(os.Stderr, "schema applied in %s\n", time.Since(start).Round(time.Millisecond))
	return nil
}

func restoreData(ctx context.Context, d dumper.Dumper, cfg *config.Config, zipPath string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open %s: %w", zipPath, err)
	}
	defer zr.Close()

	entries := nativeEntriesFromZip(zr)
	if len(entries) == 0 {
		return fmt.Errorf("no <database>/<table>.native entries found in %s", zipPath)
	}

	fmt.Fprintf(os.Stderr, "loading %d table(s) from %s...\n", len(entries), zipPath)
	start := time.Now()
	for _, e := range entries {
		fmt.Fprintf(os.Stderr, "loading %s.%s...", e.Database, e.Table)
		fStart := time.Now()
		if err := d.RestoreNative(ctx, cfg, e.Database, e.Table, e.file.Open); err != nil {
			fmt.Fprintln(os.Stderr)
			return fmt.Errorf("load %s.%s: %w", e.Database, e.Table, err)
		}
		fmt.Fprintf(os.Stderr, " done in %s\n", time.Since(fStart).Round(time.Millisecond))
	}
	fmt.Fprintf(os.Stderr, "done in %s\n", time.Since(start).Round(time.Millisecond))
	return nil
}

// loadPortableSchemaFile reads a .dbschema file (the engine-neutral JSON IR
// produced by `dbdump -so -fmt=portable`) into memory.
func loadPortableSchemaFile(path string) (*schema.Database, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var db schema.Database
	if err := json.Unmarshal(raw, &db); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return &db, nil
}

// restorePortableData loads every .dbdump file belonging to dataPath
// (see discoverPortableDataFiles) via the destination backend's own
// bulk-insert API (LoadPortableData) -- not SQL text. A large table's
// data lives in its own "<base>_<table>.dbdump" alongside the grouped
// file dataPath itself names, so a single dbdump.DumpPortableData
// invocation can produce several files that all need loading here.
func restorePortableData(ctx context.Context, d dumper.Dumper, cfg *config.Config, dataPath string, tables []schema.Table) error {
	files, err := discoverPortableDataFiles(dataPath, tables)
	if err != nil {
		return fmt.Errorf("locate portable data files for %s: %w", dataPath, err)
	}
	if len(files) == 0 {
		return fmt.Errorf("no portable data file found at or named after %s", dataPath)
	}

	fmt.Fprintf(os.Stderr, "loading portable data (%d file(s)) for database %q...\n", len(files), cfg.Database)
	start := time.Now()
	for _, path := range files {
		if err := loadOnePortableDataFile(ctx, d, cfg, path); err != nil {
			return err
		}
	}
	fmt.Fprintf(os.Stderr, "done in %s\n", time.Since(start).Round(time.Millisecond))
	return nil
}

func loadOnePortableDataFile(ctx context.Context, d dumper.Dumper, cfg *config.Config, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	fmt.Fprintf(os.Stderr, "  %s...\n", path)
	if err := d.LoadPortableData(ctx, cfg, f); err != nil {
		return fmt.Errorf("load %s: %w", path, err)
	}
	return nil
}

// discoverPortableDataFiles finds every .dbdump file DumpPortableData
// may have written for one database dump: the grouped file at dataPath
// itself (small tables' rows all in one file, per DumpPortableData's
// doc) plus, for any table that was too large to fit in that group, its
// own "<base>_<table>.dbdump" alongside it. When tables (the parsed
// --schema's table list) is available, each expected per-table path is
// checked directly; otherwise (a --data-only restore with no --schema)
// the same directory is globbed by naming convention instead.
func discoverPortableDataFiles(dataPath string, tables []schema.Table) ([]string, error) {
	base := strings.TrimSuffix(dataPath, filepath.Ext(dataPath)) + ".dbdump"

	var files []string
	if _, err := os.Stat(base); err == nil {
		files = append(files, base)
	}

	if len(tables) > 0 {
		for _, t := range tables {
			p := compress.InsertSuffix(base, t.Name)
			if _, err := os.Stat(p); err == nil {
				files = append(files, p)
			}
		}
		return files, nil
	}

	matches, err := filepath.Glob(strings.TrimSuffix(base, ".dbdump") + "_*.dbdump")
	if err != nil {
		return nil, err
	}
	for _, m := range matches {
		if m != base {
			files = append(files, m)
		}
	}
	return files, nil
}

type nativeEntry struct {
	Database string
	Table    string
	file     *zip.File
}

// nativeEntriesFromZip finds every <database>/<table>.native entry in a
// zip archive produced by `dbdump -do -fmt=native` (DumpNative writes
// each dumpable table as one such entry, DEFLATE-compressed or stored
// raw depending on --compress; zip.File.Open transparently decompresses
// either way).
func nativeEntriesFromZip(zr *zip.ReadCloser) []nativeEntry {
	var entries []nativeEntry
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		database, rest, ok := strings.Cut(f.Name, "/")
		if !ok {
			continue
		}
		table, ok := strings.CutSuffix(rest, ".native")
		if !ok {
			continue
		}
		entries = append(entries, nativeEntry{Database: database, Table: table, file: f})
	}
	return entries
}

// readSQLStatements reads a schema.sql produced by dbdump and splits it
// into individual statements. dbdump always terminates a statement with
// ";\n" and never emits multi-statement lines, so a straightforward split
// on that boundary (after dropping full-line comments) is reliable for the
// files this command is meant to consume -- it isn't a general SQL parser.
func readSQLStatements(path string) ([]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var kept []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "--") {
			continue
		}
		kept = append(kept, line)
	}
	content := strings.Join(kept, "\n")

	var stmts []string
	for _, part := range strings.Split(content, ";\n") {
		part = strings.TrimSpace(part)
		if part != "" {
			stmts = append(stmts, part)
		}
	}
	return stmts, nil
}

func parseRestoreArgs(args []string) (*restoreArgs, error) {
	fs := flag.NewFlagSet("dbdump restore", flag.ContinueOnError)
	fs.Usage = func() { printRestoreUsage(fs) }

	var hostname, hostname2 string
	fs.StringVar(&hostname, "hostname", "localhost", "IP address or hostname of the database server")
	fs.StringVar(&hostname2, "hn", "", "Alias for --hostname")

	var port, port2 int
	fs.IntVar(&port, "port-number", 9000, "Native protocol port (used to apply --schema)")
	fs.IntVar(&port2, "pn", 0, "Alias for --port-number")

	var httpPort, httpPort2 int
	fs.IntVar(&httpPort, "http-port", 8123, "HTTP port (used to load --data)")
	fs.IntVar(&httpPort2, "hport", 0, "Alias for --http-port")

	var username, username2 string
	fs.StringVar(&username, "username", "", "Username to connect with (required)")
	fs.StringVar(&username2, "un", "", "Alias for --username")

	var password, password2 string
	fs.StringVar(&password, "password", "", "Password to connect with")
	fs.StringVar(&password2, "pw", "", "Alias for --password")

	var dbType, dbType2 string
	fs.StringVar(&dbType, "database-type", string(config.ClickHouse), "clickhouse | postgres | mysql")
	fs.StringVar(&dbType2, "dt", "", "Alias for --database-type")

	var schemaPath, schemaPath2 string
	fs.StringVar(&schemaPath, "schema", "", "Path to a schema.sql produced by dbdump -so, applied first")
	fs.StringVar(&schemaPath2, "s", "", "Alias for --schema")

	var dataPath, dataPath2 string
	fs.StringVar(&dataPath, "data", "", "Path to the .zip (native) or .dbdump (portable) produced by dbdump -do")
	fs.StringVar(&dataPath2, "d", "", "Alias for --data")

	var database, database2 string
	fs.StringVar(&database, "database", "", "Destination database name; required for a .dbdump-only restore (no --schema)")
	fs.StringVar(&database2, "db", "", "Alias for --database")

	var fetchRetries, fetchRetries2 int
	fs.IntVar(&fetchRetries, "fetch-retries", 5, "Retry attempts per table/statement on a transient network error")
	fs.IntVar(&fetchRetries2, "fr", 0, "Alias for --fetch-retries")

	if len(args) == 0 {
		fs.Usage()
		return nil, flag.ErrHelp
	}
	if err := fs.Parse(args); err != nil {
		return nil, err
	}

	ra := &restoreArgs{
		Hostname:     firstNonEmptyString(hostname2, hostname),
		Username:     firstNonEmptyString(username2, username),
		Password:     firstNonEmptyString(password2, password),
		DatabaseType: config.DatabaseType(strings.ToLower(firstNonEmptyString(dbType2, dbType))),
		SchemaPath:   firstNonEmptyString(schemaPath2, schemaPath),
		DataPath:     firstNonEmptyString(dataPath2, dataPath),
		Database:     firstNonEmptyString(database2, database),
	}
	ra.Port = port
	if port2 != 0 {
		ra.Port = port2
	}
	ra.HTTPPort = httpPort
	if httpPort2 != 0 {
		ra.HTTPPort = httpPort2
	}
	ra.FetchRetries = fetchRetries
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "fr" {
			ra.FetchRetries = fetchRetries2
		}
	})

	if ra.Username == "" {
		return nil, fmt.Errorf("--username (or -un) is required")
	}
	if ra.SchemaPath == "" && ra.DataPath == "" {
		return nil, fmt.Errorf("pass --schema and/or --data")
	}
	if ra.DataPath != "" && !strings.HasSuffix(ra.DataPath, ".zip") && !strings.HasSuffix(ra.DataPath, ".dbdump") {
		return nil, fmt.Errorf("--data must be a .zip (dbdump -do -fmt=native) or .dbdump (dbdump -do -fmt=portable) file, got %q", ra.DataPath)
	}

	return ra, nil
}

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func printRestoreUsage(fs *flag.FlagSet) {
	fmt.Fprintf(os.Stderr, `dbdump restore - load a schema and/or data dump back into a database.
Accepts either a same-engine dump (schema.sql + .zip, from -fmt=native) or
an engine-neutral portable dump (.dbschema + .dbdump, from -fmt=portable) --
--database-type/-dt chooses the destination for a portable restore, and
doesn't need to match whatever engine the dump was taken from.

A portable dump's --data may be more than one file: DumpPortableData groups
small tables into one file at the given path and splits any table over
--fetch-batch-size into its own "<base>_<table>.dbdump" alongside it. Point
--data at the base path (or the grouped file itself) and every matching
per-table file is discovered and loaded automatically -- nothing else to
pass.

Usage:
  dbdump restore -un=<username> -pw=<password> [--schema=<path>] [--data=<path>]

Flags:
  --hostname, -hn          Host/IP of the database server (default "localhost")
  --port-number, -pn       Native protocol port, used to apply --schema (default 9000)
  --http-port, -hport      HTTP port, used to load --data (default 8123)
  --database-type, -dt     clickhouse | postgres | mysql (default "clickhouse")
                           For a portable restore, this is the destination -- it can
                           differ from whichever engine produced the dump.
  --username, -un          Username to connect with (required)
  --password, -pw          Password to connect with
  --schema, -s             Path to a schema.sql ("dbdump -so") or .dbschema
                           ("dbdump -so -fmt=portable"), applied first
  --data, -d               Path to the .zip ("dbdump -do -fmt=native", one
                           <database>/<table>.native entry per table) or .dbdump
                           ("dbdump -do -fmt=portable"; see above for how a large
                           table's own file is found alongside it)
  --database, -db          Destination database name; required for a .dbdump --data
                           given without a --schema (the .dbschema is otherwise the
                           only place the database name comes from)
  --fetch-retries, -fr     Retry attempts per table/statement/chunk on a transient
                           network error (default 5)

At least one of --schema/--data is required; both may be given together. When
both are given, they must both be same-engine (schema.sql/.zip) or both
portable (.dbschema/.dbdump) -- not a mix.

Examples:
  # Full restore: structure, then data (same engine as the dump)
  dbdump restore -un=default -pw=secret --schema=schema.sql --data=native_dump.zip

  # Schema only
  dbdump restore -un=default -pw=secret --schema=schema.sql

  # Data only, onto a database that already has the schema
  dbdump restore -un=default -pw=secret --data=native_dump.zip

  # Portable restore onto a different engine than it was dumped from
  # (loads talk.dbdump plus any talk_<table>.dbdump split out alongside it)
  dbdump restore -dt=postgres -un=postgres -pw=secret \
    --schema=talk.dbschema --data=talk.dbdump

  # Portable data-only restore (--database required, no --schema given)
  dbdump restore -dt=postgres -un=postgres -pw=secret -db=analytics --data=talk.dbdump
`)
}

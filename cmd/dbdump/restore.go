package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/littlebitlabs/dbdump/internal/config"
	"github.com/littlebitlabs/dbdump/internal/dumper"
)

// restoreArgs holds the parsed flags for the `dbdump restore` subcommand.
type restoreArgs struct {
	Hostname     string
	Port         int
	HTTPPort     int
	Username     string
	Password     string
	DatabaseType config.DatabaseType

	SchemaPath string // optional path to a schema.sql produced by `dbdump -so`
	DataDir    string // optional path to a directory of <database>/<table>.native files, as produced by `dbdump -do -fmt=native`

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
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	fmt.Fprintf(os.Stderr, "connecting to %s at %s:%d as %q...\n", rargs.DatabaseType, rargs.Hostname, rargs.Port, rargs.Username)
	if err := d.Connect(ctx, connCfg); err != nil {
		return err
	}
	defer d.Close()

	if rargs.SchemaPath != "" {
		if err := restoreSchema(ctx, d, rargs.SchemaPath); err != nil {
			return err
		}
	}

	if rargs.DataDir != "" {
		if err := restoreData(ctx, d, connCfg, rargs.DataDir); err != nil {
			return err
		}
	}

	if rargs.SchemaPath == "" && rargs.DataDir == "" {
		return fmt.Errorf("nothing to do: pass --schema and/or --data-dir")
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

func restoreData(ctx context.Context, d dumper.Dumper, cfg *config.Config, dataDir string) error {
	files, err := findNativeFiles(dataDir)
	if err != nil {
		return fmt.Errorf("scan %s: %w", dataDir, err)
	}
	if len(files) == 0 {
		return fmt.Errorf("no .native files found under %s (expected <database>/<table>.native)", dataDir)
	}

	fmt.Fprintf(os.Stderr, "loading %d native file(s) from %s...\n", len(files), dataDir)
	start := time.Now()
	for _, f := range files {
		fmt.Fprintf(os.Stderr, "loading %s.%s <- %s...", f.Database, f.Table, f.Path)
		fStart := time.Now()
		if err := d.RestoreNative(ctx, cfg, f.Database, f.Table, f.Path); err != nil {
			fmt.Fprintln(os.Stderr)
			return fmt.Errorf("load %s: %w", f.Path, err)
		}
		fmt.Fprintf(os.Stderr, " done in %s\n", time.Since(fStart).Round(time.Millisecond))
	}
	fmt.Fprintf(os.Stderr, "done in %s\n", time.Since(start).Round(time.Millisecond))
	return nil
}

type nativeFile struct {
	Database string
	Table    string
	Path     string
}

// nativeFileSuffixes are every extension DumpNative can produce, in the
// order table-name stripping must try them (longest/most-specific first).
var nativeFileSuffixes = []string{".native.gz", ".native.zip", ".native"}

// findNativeFiles walks dataDir for <database>/<table>.native[.gz|.zip]
// files, the layout DumpNative writes.
func findNativeFiles(dataDir string) ([]nativeFile, error) {
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return nil, err
	}

	var files []nativeFile
	for _, dbEntry := range entries {
		if !dbEntry.IsDir() {
			continue
		}
		dbDir := filepath.Join(dataDir, dbEntry.Name())
		tableEntries, err := os.ReadDir(dbDir)
		if err != nil {
			return nil, err
		}
		for _, tblEntry := range tableEntries {
			if tblEntry.IsDir() {
				continue
			}
			table, ok := stripNativeSuffix(tblEntry.Name())
			if !ok {
				continue
			}
			files = append(files, nativeFile{
				Database: dbEntry.Name(),
				Table:    table,
				Path:     filepath.Join(dbDir, tblEntry.Name()),
			})
		}
	}
	return files, nil
}

// stripNativeSuffix returns name with its .native/.native.gz/.native.zip
// extension removed (the table name), and whether name had one of those
// extensions at all.
func stripNativeSuffix(name string) (table string, ok bool) {
	for _, suffix := range nativeFileSuffixes {
		if strings.HasSuffix(name, suffix) {
			return strings.TrimSuffix(name, suffix), true
		}
	}
	return "", false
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
	fs.IntVar(&httpPort, "http-port", 8123, "HTTP port (used to load --data-dir)")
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

	var dataDir, dataDir2 string
	fs.StringVar(&dataDir, "data-dir", "", "Path to a directory of <database>/<table>.native files produced by dbdump -do -fmt=native")
	fs.StringVar(&dataDir2, "dd", "", "Alias for --data-dir")

	var fetchRetries, fetchRetries2 int
	fs.IntVar(&fetchRetries, "fetch-retries", 5, "Retry attempts per file/statement on a transient network error")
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
		DataDir:      firstNonEmptyString(dataDir2, dataDir),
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
	if ra.SchemaPath == "" && ra.DataDir == "" {
		return nil, fmt.Errorf("pass --schema and/or --data-dir")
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
	fmt.Fprintf(os.Stderr, `dbdump restore - load a schema.sql and/or a directory of Native-format
data files (from dbdump -do -fmt=native) back into a database

Usage:
  dbdump restore -un=<username> -pw=<password> [--schema=schema.sql] [--data-dir=dir]

Flags:
  --hostname, -hn          Host/IP of the database server (default "localhost")
  --port-number, -pn       Native protocol port, used to apply --schema (default 9000)
  --http-port, -hport      HTTP port, used to load --data-dir (default 8123)
  --database-type, -dt     clickhouse | postgres | mysql (default "clickhouse")
  --username, -un          Username to connect with (required)
  --password, -pw          Password to connect with
  --schema, -s             Path to a schema.sql produced by "dbdump -so", applied first
  --data-dir, -dd          Path to a directory of <database>/<table>.native files
                           produced by "dbdump -do -fmt=native"
  --fetch-retries, -fr     Retry attempts per file/statement on a transient network
                           error (default 5)

At least one of --schema/--data-dir is required; both may be given together.

Examples:
  # Full restore: structure, then data
  dbdump restore -un=default -pw=secret --schema=schema.sql --data-dir=native_dump/

  # Schema only
  dbdump restore -un=default -pw=secret --schema=schema.sql

  # Data only, onto a database that already has the schema
  dbdump restore -un=default -pw=secret --data-dir=native_dump/
`)
}

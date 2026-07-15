// Package config parses and validates dbdump's command-line flags.
package config

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
)

// DatabaseType identifies which target database engine a dump run is for.
type DatabaseType string

const (
	ClickHouse DatabaseType = "clickhouse"
	Postgres   DatabaseType = "postgres"
	MySQL      DatabaseType = "mysql"
)

var defaultPorts = map[DatabaseType]int{
	ClickHouse: 9000,
	Postgres:   5432,
	MySQL:      3306,
}

// Compression identifies how (if at all) the output file is compressed.
type Compression string

const (
	CompressionNone Compression = "none"
	CompressionGzip Compression = "gzip"
	CompressionZip  Compression = "zip"
)

// Format identifies how data rows are written.
type Format string

const (
	FormatSQL    Format = "sql"    // portable INSERT statements
	FormatNative Format = "native" // ClickHouse's own wire format; fastest, ClickHouse-only
)

const defaultHTTPPort = 8123

// Config holds all settings for a single dump run.
type Config struct {
	// Database is the database currently being dumped. For a multi-database
	// run, the caller sets this to each entry of Databases in turn before
	// invoking Dumper.Dump.
	Database  string
	Databases []string // parsed from the comma-separated --database/-db value

	// AllDatabases is true when --database=all was given. Databases is
	// left empty at parse time (the server hasn't been contacted yet) --
	// the caller resolves the actual list via Dumper.ListDatabases after
	// connecting and fills in Databases before dumping.
	AllDatabases bool

	Username     string
	Password     string
	Hostname     string
	Port         int
	HTTPPort     int // used only by --format=native, for raw Native-format streaming
	DatabaseType DatabaseType

	SchemaOnly       bool
	DataOnly         bool
	SplitInsert      bool
	SplitInsertSize  int
	DataCompact      bool
	DumpMVData       bool
	AddDropStatement bool
	FetchBatchSize   int
	FetchRetries     int

	ListDatabases        bool
	SplitDumpPerDatabase bool

	Output      string
	Compression Compression
	Format      Format
}

// Parse reads args (excluding the program name) into a Config, applying
// defaults and validating required values. It returns flag.ErrHelp when
// -h/--help was requested.
func Parse(args []string) (*Config, error) {
	fs := flag.NewFlagSet("dbdump", flag.ContinueOnError)
	fs.Usage = func() { printUsage(fs) }

	cfg := &Config{}

	var database, database2 string
	fs.StringVar(&database, "database", "", "Name of the database to dump; comma-separated for multiple (e.g. -db=a,b,c), or \"all\" to dump every database on the server")
	fs.StringVar(&database2, "db", "", "Alias for --database")

	var listDatabases, listDatabases2 bool
	fs.BoolVar(&listDatabases, "list-databases", false, "List databases available on the server and exit (no dump is taken)")
	fs.BoolVar(&listDatabases2, "ld", false, "Alias for --list-databases")

	var splitDumpPerDatabase, splitDumpPerDatabase2 bool
	fs.BoolVar(&splitDumpPerDatabase, "split-dump-per-database", true, "With multiple databases, write one output file per database (default) instead of one combined file")
	fs.BoolVar(&splitDumpPerDatabase2, "sdpd", true, "Alias for --split-dump-per-database")

	var username, username2 string
	fs.StringVar(&username, "username", "", "Username used to connect to the target database")
	fs.StringVar(&username2, "un", "", "Alias for --username")

	var password, password2 string
	fs.StringVar(&password, "password", "", "Password used to connect to the target database")
	fs.StringVar(&password2, "pw", "", "Alias for --password")

	var hostname, hostname2 string
	fs.StringVar(&hostname, "hostname", "localhost", "IP address or hostname of the database server")
	fs.StringVar(&hostname2, "hn", "", "Alias for --hostname")

	var port, port2 int
	fs.IntVar(&port, "port-number", 0, "Port the database server listens on (defaults per --database-type)")
	fs.IntVar(&port2, "pn", 0, "Alias for --port-number")

	var httpPort, httpPort2 int
	fs.IntVar(&httpPort, "http-port", 0, "HTTP port for --format=native's raw data streaming (default 8123); the native TCP port above is still used for introspection")
	fs.IntVar(&httpPort2, "hport", 0, "Alias for --http-port")

	var dbType, dbType2 string
	fs.StringVar(&dbType, "database-type", string(ClickHouse), "Type of the target database: clickhouse, postgres, or mysql")
	fs.StringVar(&dbType2, "dt", "", "Alias for --database-type")

	var schemaOnly, schemaOnly2 bool
	fs.BoolVar(&schemaOnly, "schema-only", false, "Dump only CREATE statements (tables, views, materialized views, etc.), no data")
	fs.BoolVar(&schemaOnly2, "so", false, "Alias for --schema-only")

	var dataOnly, dataOnly2 bool
	fs.BoolVar(&dataOnly, "data-only", false, "Dump only INSERT statements, no CREATE/DROP (assumes schema already exists at the destination)")
	fs.BoolVar(&dataOnly2, "do", false, "Alias for --data-only")

	var format, format2 string
	fs.StringVar(&format, "format", string(FormatSQL), "Data format: sql (portable INSERT statements) or native (ClickHouse's own wire format, fastest but ClickHouse-only; requires --data-only, paired with a separate --schema-only SQL dump)")
	fs.StringVar(&format2, "fmt", "", "Alias for --format")

	var splitInsert, splitInsert2 bool
	fs.BoolVar(&splitInsert, "split-insert", false, "Group row data into multi-row INSERT statements")
	fs.BoolVar(&splitInsert2, "si", false, "Alias for --split-insert")

	var splitInsertSize, splitInsertSize2 int
	fs.IntVar(&splitInsertSize, "split-insert-size", 0, "Rows per multi-row INSERT statement when --split-insert is set (default 100)")
	fs.IntVar(&splitInsertSize2, "sis", 0, "Alias for --split-insert-size")

	var dataCompact, dataCompact2 string
	fs.StringVar(&dataCompact, "data-compact", "true", "true dumps data in compact/machine-friendly form, false in pretty/human-readable form")
	fs.StringVar(&dataCompact2, "dc", "", "Alias for --data-compact")

	var output, output2 string
	fs.StringVar(&output, "output", "", "Path to the output .sql file (default: <database>_<timestamp>.sql)")
	fs.StringVar(&output2, "o", "", "Alias for --output")

	var dumpMVData, dumpMVData2 bool
	fs.BoolVar(&dumpMVData, "dump-mv-data", false, "Dump an explicit data snapshot for materialized views (see README for the tradeoffs)")
	fs.BoolVar(&dumpMVData2, "dmvd", false, "Alias for --dump-mv-data")

	var addDropStatement, addDropStatement2 bool
	fs.BoolVar(&addDropStatement, "add-drop-statement", false, "Precede each CREATE with DROP ... IF EXISTS (default false: CREATE fails loudly on a conflict instead of silently replacing it)")
	fs.BoolVar(&addDropStatement2, "ads", false, "Alias for --add-drop-statement")

	var fetchBatchSize, fetchBatchSize2 int
	fs.IntVar(&fetchBatchSize, "fetch-batch-size", 0, "Rows fetched per query for tables with a usable sorting key (default 100000); large tables are paginated by key range instead of read in one unbounded query")
	fs.IntVar(&fetchBatchSize2, "fbs", 0, "Alias for --fetch-batch-size")

	var fetchRetries, fetchRetries2 int
	fs.IntVar(&fetchRetries, "fetch-retries", 0, "Retry attempts per chunk on a transient network/connection error before giving up (default 5)")
	fs.IntVar(&fetchRetries2, "fr", 0, "Alias for --fetch-retries")

	var compress, compress2 string
	fs.StringVar(&compress, "compress", string(CompressionNone), "Compress the output as it's written: none, gzip, or zip")
	fs.StringVar(&compress2, "c", "", "Alias for --compress")

	if len(args) == 0 {
		// Checked after every flag above is registered: fs.PrintDefaults
		// (called from printUsage) needs them registered to list anything,
		// and calling fs.Usage() before that point would silently print
		// an empty "All flags:" section.
		fs.Usage()
		return nil, flag.ErrHelp
	}

	if err := fs.Parse(args); err != nil {
		return nil, err
	}

	cfg.Database = firstNonEmpty(database2, database)
	parsedDatabases := splitDatabases(cfg.Database)
	if len(parsedDatabases) == 1 && strings.EqualFold(parsedDatabases[0], "all") {
		cfg.AllDatabases = true
		cfg.Database = ""
	} else {
		for _, name := range parsedDatabases {
			if strings.EqualFold(name, "all") {
				return nil, fmt.Errorf("--database=all must not be combined with other database names")
			}
		}
		cfg.Databases = parsedDatabases
	}
	cfg.Username = firstNonEmpty(username2, username)
	cfg.Password = firstNonEmpty(password2, password)
	cfg.Hostname = firstNonEmpty(hostname2, hostname)
	cfg.DatabaseType = DatabaseType(strings.ToLower(firstNonEmpty(dbType2, dbType)))
	cfg.SchemaOnly = schemaOnly || schemaOnly2
	cfg.DataOnly = dataOnly || dataOnly2
	cfg.SplitInsert = splitInsert || splitInsert2
	cfg.ListDatabases = listDatabases || listDatabases2
	cfg.Output = firstNonEmpty(output2, output)

	// split-dump-per-database defaults to true, so unlike the other bool
	// flags above it can't just OR the two vars together -- an explicit
	// -sdpd=false would get silently overridden back to true by the
	// untouched long-form flag's default. Only apply a flag's value if
	// the user actually passed it; the alias wins if both were passed.
	cfg.SplitDumpPerDatabase = true
	// fetch-retries defaults to 5, and 0 is a legitimate explicit choice
	// ("fail immediately, don't retry") rather than "unset" -- the same
	// problem, and the same fs.Visit fix, applies here.
	cfg.FetchRetries = 5
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "split-dump-per-database":
			cfg.SplitDumpPerDatabase = splitDumpPerDatabase
		case "sdpd":
			cfg.SplitDumpPerDatabase = splitDumpPerDatabase2
		case "fetch-retries":
			cfg.FetchRetries = fetchRetries
		case "fr":
			cfg.FetchRetries = fetchRetries2
		}
	})

	if p := firstNonZeroInt(port2, port); p != 0 {
		cfg.Port = p
	}
	cfg.HTTPPort = firstNonZeroInt(httpPort2, httpPort)
	if cfg.HTTPPort == 0 {
		cfg.HTTPPort = defaultHTTPPort
	}

	formatRaw := strings.ToLower(strings.TrimSpace(firstNonEmpty(format2, format)))
	switch formatRaw {
	case "", "sql":
		cfg.Format = FormatSQL
	case "native":
		cfg.Format = FormatNative
	default:
		return nil, fmt.Errorf("invalid --format value %q: must be sql or native", formatRaw)
	}

	dcRaw := firstNonEmpty(dataCompact2, dataCompact)
	compact, err := parseBool(dcRaw)
	if err != nil {
		return nil, fmt.Errorf("invalid --data-compact value %q: %w", dcRaw, err)
	}
	cfg.DataCompact = compact

	cfg.SplitInsertSize = firstNonZeroInt(splitInsertSize2, splitInsertSize)
	if cfg.SplitInsertSize != 0 {
		// Specifying a size implies the user wants split-insert behavior.
		cfg.SplitInsert = true
	} else {
		cfg.SplitInsertSize = 100
	}

	cfg.DumpMVData = dumpMVData || dumpMVData2
	cfg.AddDropStatement = addDropStatement || addDropStatement2

	cfg.FetchBatchSize = firstNonZeroInt(fetchBatchSize2, fetchBatchSize)
	if cfg.FetchBatchSize == 0 {
		cfg.FetchBatchSize = 100_000
	}

	compressRaw := strings.ToLower(strings.TrimSpace(firstNonEmpty(compress2, compress)))
	switch compressRaw {
	case "", "none":
		cfg.Compression = CompressionNone
	case "gzip", "gz":
		cfg.Compression = CompressionGzip
	case "zip":
		cfg.Compression = CompressionZip
	default:
		return nil, fmt.Errorf("invalid --compress value %q: must be one of none, gzip, zip", compressRaw)
	}

	if err := cfg.applyDefaultsAndValidate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

func (c *Config) applyDefaultsAndValidate() error {
	switch c.DatabaseType {
	case ClickHouse, Postgres, MySQL:
	default:
		return fmt.Errorf("unsupported --database-type %q: must be one of clickhouse, postgres, mysql", c.DatabaseType)
	}

	if c.Username == "" {
		return fmt.Errorf("--username (or -un) is required")
	}

	if !c.ListDatabases && !c.AllDatabases && len(c.Databases) == 0 {
		return fmt.Errorf("--database (or -db) is required")
	}

	if c.SchemaOnly && c.DataOnly {
		return fmt.Errorf("--schema-only and --data-only are mutually exclusive")
	}

	if c.Format == FormatNative && !c.DataOnly {
		return fmt.Errorf("--format=native requires --data-only (Native-format files carry data only, no schema; pair with a separate --schema-only SQL dump)")
	}
	if c.Format == FormatNative && c.Compression == CompressionGzip {
		return fmt.Errorf("--format=native doesn't support --compress=gzip (its output is always one .zip archive holding every table; use --compress=zip to compress the entries inside it, or none to store them uncompressed)")
	}

	if c.Port == 0 {
		c.Port = defaultPorts[c.DatabaseType]
	}

	if c.SplitInsertSize < 1 {
		return fmt.Errorf("--split-insert-size must be a positive integer, got %d", c.SplitInsertSize)
	}

	if c.FetchBatchSize < 1 {
		return fmt.Errorf("--fetch-batch-size must be a positive integer, got %d", c.FetchBatchSize)
	}
	if c.FetchRetries < 0 {
		return fmt.Errorf("--fetch-retries must not be negative, got %d", c.FetchRetries)
	}

	if c.Output == "" && !c.ListDatabases {
		ts := time.Now().Format("20060102_150405")
		switch {
		case c.Format == FormatNative:
			// One .zip archive per database, holding one <table>.native
			// entry per table; see cmd/dbdump's per-database naming for
			// the multi-database case.
			c.Output = fmt.Sprintf("dbdump_native_%s.zip", ts)
		case len(c.Databases) == 1:
			c.Output = fmt.Sprintf("%s_%s.sql", c.Databases[0], ts)
		case c.SplitDumpPerDatabase:
			// Per-database file names are derived from this base at dump
			// time (see cmd/dbdump's perDatabasePath), so it deliberately
			// doesn't bake in any one database's name.
			c.Output = fmt.Sprintf("dbdump_%s.sql", ts)
		default:
			c.Output = fmt.Sprintf("multidb_%s.sql", ts)
		}
	}

	if len(c.Databases) > 0 {
		c.Database = c.Databases[0]
	}

	return nil
}

// splitDatabases parses a comma-separated --database/-db value into
// individual, trimmed, non-empty database names.
func splitDatabases(raw string) []string {
	if raw == "" {
		return nil
	}
	var names []string
	for _, part := range strings.Split(raw, ",") {
		name := strings.TrimSpace(part)
		if name != "" {
			names = append(names, name)
		}
	}
	return names
}

func parseBool(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "1", "yes", "y", "on":
		return true, nil
	case "false", "0", "no", "n", "off":
		return false, nil
	default:
		return false, fmt.Errorf("expected true/false")
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func firstNonZeroInt(vals ...int) int {
	for _, v := range vals {
		if v != 0 {
			return v
		}
	}
	return 0
}

// printUsage prints dbdump's full help text, in three parts, in order:
// a handwritten, grouped summary of every flag; the raw alphabetical
// flag list from fs.PrintDefaults() as an exhaustive cross-check; and
// worked examples last. If a flag is added to Parse, add it to the
// grouped summary below too -- fs.PrintDefaults() alone won't show its
// grouping or the -X/--X alias relationship.
func printUsage(fs *flag.FlagSet) {
	fmt.Fprintf(os.Stderr, `dbdump - dump database schema and data to a .sql file

Usage:
  dbdump -db=<database> -un=<username> -pw=<password> [options]
  dbdump restore -un=<username> -pw=<password> [--schema=schema.sql] [--data=dump.zip]

Long-form flags take two dashes (--database); short aliases take one (-db).
Both -flag and --flag work for any flag -- this is just the documented style.

"restore" is a separate subcommand for loading a schema.sql and/or a
--format=native .zip archive (produced by this same tool) back into a
database -- see the last two Examples below, or run "dbdump restore"
with no arguments for its own full flag reference.

Connection:
  --database, -db          Name of the database to dump; comma-separated for multiple
                           (e.g. -db=a,b,c), or "all" to dump every database on the
                           server (required unless --list-databases is set)
  --username, -un          Username to connect with (required)
  --password, -pw          Password to connect with
  --hostname, -hn          Host/IP of the database server (default "localhost")
  --port-number, -pn       Port to connect on (default depends on --database-type)
  --http-port, -hport      HTTP port for --format=native's raw data streaming (default 8123)
  --database-type, -dt     clickhouse | postgres | mysql (default "clickhouse")
  --list-databases, -ld    List databases available on the server and exit (no dump is taken;
                           --database is not required with this flag; system/information_schema/
                           default are always omitted)

Dump behavior:
  --schema-only, -so       Dump only CREATE statements, no data
  --data-only, -do         Dump only INSERT statements, no CREATE/DROP (assumes schema
                           already exists at the destination)
  --format, -fmt           sql (portable INSERT statements, default; ClickHouse only for
                           now) | native (the database's own binary wire format --
                           ClickHouse's Native format or Postgres's binary COPY format --
                           fastest but tied to that engine; requires --data-only, pair
                           with a separate --schema-only dump; packs every table into one
                           .zip archive instead of one .sql file -- see README)
  --add-drop-statement, -ads  Precede each CREATE with DROP ... IF EXISTS (default false:
                           CREATE fails loudly on a conflict instead of silently replacing it)
  --split-insert, -si      Group row data into multi-row INSERT statements
  --split-insert-size, -sis  Rows per multi-row INSERT (default 100, implies --split-insert)
  --data-compact, -dc      true=compact/machine-friendly, false=pretty/human-readable (default true)
  --dump-mv-data, -dmvd    Dump an explicit data snapshot for materialized views (default false;
                           see README for why the default skips this)
  --split-dump-per-database, -sdpd  With multiple databases, write one output file per
                           database (default true); set to false for one combined file
  --fetch-batch-size, -fbs  Rows fetched per query for tables with a usable sorting key
                           (default 100000); large tables are paginated by key range
                           instead of read in one unbounded query
  --fetch-retries, -fr     Retry attempts per chunk on a transient network/connection
                           error before giving up (default 5)
  --compress, -c           Compress the output as it's written: none, gzip, zip (default "none")
  --output, -o             Output file path (default "<database>_<timestamp>.sql", with
                           .gz/.zip appended automatically when --compress is set, and
                           _<database> inserted per file when dumping multiple databases
                           with --split-dump-per-database)

All flags:
`)
	fs.PrintDefaults()
	fmt.Fprintf(os.Stderr, `
Examples:
  # List databases on a server before deciding what to dump
  dbdump -ld -un=default -pw=secret -hn=10.0.0.5

  # Dump a single ClickHouse database
  dbdump -db=analytics -un=default -pw=secret -hn=10.0.0.5 -pn=9000

  # Schema only, no data
  dbdump -db=analytics -un=default -pw=secret -so

  # Load structure first, then data separately (data-only relies on the
  # schema-only dump's materialized views already existing at the destination)
  dbdump -db=analytics -un=default -pw=secret -so -o=schema.sql
  dbdump -db=analytics -un=default -pw=secret -do -o=data.sql

  # Pretty-printed data in multi-row INSERTs of 200 rows each
  dbdump -db=analytics -un=default -pw=secret -si -sis=200 -dc=false

  # Multiple databases, one gzip-compressed file per database (default split behavior)
  dbdump -db=analytics,billing,logs -un=default -pw=secret -c=gzip

  # Every database on the server, one file each
  dbdump -db=all -un=default -pw=secret

  # Multiple databases combined into a single .sql file
  dbdump -db=analytics,billing -un=default -pw=secret -sdpd=false -o=combined.sql

  # Exact snapshot including materialized view data (see README for when this matters)
  dbdump -db=analytics -un=default -pw=secret -dmvd

  # Full recreate-from-scratch: drop-and-replace every object before its CREATE
  dbdump -db=analytics -un=default -pw=secret -ads

  # Fastest dump: structure as SQL, data as one native-format zip (see README)
  dbdump -db=analytics -un=default -pw=secret -so -o=schema.sql
  dbdump -db=analytics -un=default -pw=secret -do -fmt=native -o=native_dump.zip

  # ...and restoring that pair into another server (add -dt=postgres for Postgres)
  dbdump restore -un=default -pw=secret -hn=10.0.0.6 \
    --schema=schema.sql --data=native_dump.zip
`)
}

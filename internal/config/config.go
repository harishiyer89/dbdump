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

// Config holds all settings for a single dump run.
type Config struct {
	Database     string
	Username     string
	Password     string
	Hostname     string
	Port         int
	DatabaseType DatabaseType

	SchemaOnly      bool
	SplitInsert     bool
	SplitInsertSize int
	DataCompact     bool
	DumpMVData      bool

	Output      string
	Compression Compression
}

// Parse reads args (excluding the program name) into a Config, applying
// defaults and validating required values. It returns flag.ErrHelp when
// -h/--help was requested.
func Parse(args []string) (*Config, error) {
	fs := flag.NewFlagSet("dbdump", flag.ContinueOnError)
	fs.Usage = func() { printUsage(fs) }

	if len(args) == 0 {
		fs.Usage()
		return nil, flag.ErrHelp
	}

	cfg := &Config{}

	var database, database2 string
	fs.StringVar(&database, "database", "", "Name of the database to dump")
	fs.StringVar(&database2, "db", "", "Alias for --database")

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

	var dbType, dbType2 string
	fs.StringVar(&dbType, "database-type", string(ClickHouse), "Type of the target database: clickhouse, postgres, or mysql")
	fs.StringVar(&dbType2, "dt", "", "Alias for --database-type")

	var schemaOnly, schemaOnly2 bool
	fs.BoolVar(&schemaOnly, "schema-only", false, "Dump only CREATE statements (tables, views, materialized views, etc.), no data")
	fs.BoolVar(&schemaOnly2, "so", false, "Alias for --schema-only")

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

	var compress, compress2 string
	fs.StringVar(&compress, "compress", string(CompressionNone), "Compress the output as it's written: none, gzip, or zip")
	fs.StringVar(&compress2, "c", "", "Alias for --compress")

	if err := fs.Parse(args); err != nil {
		return nil, err
	}

	cfg.Database = firstNonEmpty(database2, database)
	cfg.Username = firstNonEmpty(username2, username)
	cfg.Password = firstNonEmpty(password2, password)
	cfg.Hostname = firstNonEmpty(hostname2, hostname)
	cfg.DatabaseType = DatabaseType(strings.ToLower(firstNonEmpty(dbType2, dbType)))
	cfg.SchemaOnly = schemaOnly || schemaOnly2
	cfg.SplitInsert = splitInsert || splitInsert2
	cfg.Output = firstNonEmpty(output2, output)

	if p := firstNonZeroInt(port2, port); p != 0 {
		cfg.Port = p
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

	if c.Database == "" {
		return fmt.Errorf("--database (or -db) is required")
	}
	if c.Username == "" {
		return fmt.Errorf("--username (or -un) is required")
	}

	if c.Port == 0 {
		c.Port = defaultPorts[c.DatabaseType]
	}

	if c.SplitInsertSize < 1 {
		return fmt.Errorf("--split-insert-size must be a positive integer, got %d", c.SplitInsertSize)
	}

	if c.Output == "" {
		c.Output = fmt.Sprintf("%s_%s.sql", c.Database, time.Now().Format("20060102_150405"))
	}

	return nil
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

func printUsage(fs *flag.FlagSet) {
	fmt.Fprintf(os.Stderr, `dbdump - dump database schema and data to a .sql file

Usage:
  dbdump -db=<database> -un=<username> -pw=<password> [options]

Long-form flags take two dashes (--database); short aliases take one (-db).
Both -flag and --flag work for any flag -- this is just the documented style.

Connection:
  --database, -db          Name of the database to dump (required)
  --username, -un          Username to connect with (required)
  --password, -pw          Password to connect with
  --hostname, -hn          Host/IP of the database server (default "localhost")
  --port-number, -pn       Port to connect on (default depends on --database-type)
  --database-type, -dt     clickhouse | postgres | mysql (default "clickhouse")

Dump behavior:
  --schema-only, -so       Dump only CREATE statements, no data
  --split-insert, -si      Group row data into multi-row INSERT statements
  --split-insert-size, -sis  Rows per multi-row INSERT (default 100, implies --split-insert)
  --data-compact, -dc      true=compact/machine-friendly, false=pretty/human-readable (default true)
  --dump-mv-data, -dmvd    Dump an explicit data snapshot for materialized views (default false;
                           see README for why the default skips this)
  --compress, -c           Compress the output as it's written: none, gzip, zip (default "none")
  --output, -o             Output file path (default "<database>_<timestamp>.sql", with
                           .gz/.zip appended automatically when --compress is set)

`)
	fs.PrintDefaults()
}

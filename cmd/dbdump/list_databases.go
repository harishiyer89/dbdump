package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/littlebitlabs/dbdump/internal/config"
	"github.com/littlebitlabs/dbdump/internal/dumper"
)

// listDatabasesDefaultPorts mirrors internal/config's per-engine default
// ports (unexported there, so duplicated here rather than making the main
// dump command's default-port table a public API just for this).
var listDatabasesDefaultPorts = map[config.DatabaseType]int{
	config.ClickHouse: 9000,
	config.Postgres:   5432,
	config.MySQL:      3306,
}

// listDatabasesArgs holds the parsed flags for the `dbdump list-databases`
// subcommand.
type listDatabasesArgs struct {
	Hostname     string
	Port         int
	Username     string
	Password     string
	DatabaseType config.DatabaseType
}

func runListDatabases(args []string) error {
	la, err := parseListDatabasesArgs(args)
	if err != nil {
		return err
	}

	d, err := dumper.New(la.DatabaseType)
	if err != nil {
		return err
	}

	connCfg := &config.Config{
		Hostname:     la.Hostname,
		Port:         la.Port,
		Username:     la.Username,
		Password:     la.Password,
		DatabaseType: la.DatabaseType,
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	fmt.Fprintf(os.Stderr, "connecting to %s at %s:%d as %q...\n", la.DatabaseType, la.Hostname, la.Port, la.Username)
	if err := d.Connect(ctx, connCfg); err != nil {
		return err
	}
	defer d.Close()

	return listDatabases(ctx, d)
}

func parseListDatabasesArgs(args []string) (*listDatabasesArgs, error) {
	fs := flag.NewFlagSet("dbdump list-databases", flag.ContinueOnError)
	fs.Usage = func() { printListDatabasesUsage(fs) }

	var hostname, hostname2 string
	fs.StringVar(&hostname, "hostname", "localhost", "IP address or hostname of the database server")
	fs.StringVar(&hostname2, "hn", "", "Alias for --hostname")

	var port, port2 int
	fs.IntVar(&port, "port-number", 0, "Port the database server listens on (defaults per --database-type)")
	fs.IntVar(&port2, "pn", 0, "Alias for --port-number")

	var username, username2 string
	fs.StringVar(&username, "username", "", "Username to connect with (required)")
	fs.StringVar(&username2, "un", "", "Alias for --username")

	var password, password2 string
	fs.StringVar(&password, "password", "", "Password to connect with")
	fs.StringVar(&password2, "pw", "", "Alias for --password")

	var dbType, dbType2 string
	fs.StringVar(&dbType, "database-type", string(config.ClickHouse), "clickhouse | postgres | mysql")
	fs.StringVar(&dbType2, "dt", "", "Alias for --database-type")

	if len(args) == 0 {
		fs.Usage()
		return nil, flag.ErrHelp
	}
	if err := fs.Parse(args); err != nil {
		return nil, err
	}

	la := &listDatabasesArgs{
		Hostname:     firstNonEmptyString(hostname2, hostname),
		Username:     firstNonEmptyString(username2, username),
		Password:     firstNonEmptyString(password2, password),
		DatabaseType: config.DatabaseType(strings.ToLower(firstNonEmptyString(dbType2, dbType))),
	}

	if la.Username == "" {
		return nil, fmt.Errorf("--username (or -un) is required")
	}

	la.Port = port
	if port2 != 0 {
		la.Port = port2
	}
	if la.Port == 0 {
		la.Port = listDatabasesDefaultPorts[la.DatabaseType]
	}

	return la, nil
}

func printListDatabasesUsage(fs *flag.FlagSet) {
	fmt.Fprintf(os.Stderr, `dbdump list-databases - list databases available on a server and exit
(no dump is taken)

Usage:
  dbdump list-databases -un=<username> -pw=<password> [options]

Flags:
  --hostname, -hn          Host/IP of the database server (default "localhost")
  --port-number, -pn       Port to connect on (default depends on --database-type)
  --database-type, -dt     clickhouse | postgres | mysql (default "clickhouse")
  --username, -un          Username to connect with (required)
  --password, -pw          Password to connect with

Prints one database name per line to stdout. ClickHouse-managed databases
that are never a meaningful dump target are omitted ("system",
"information_schema"/"INFORMATION_SCHEMA", "default"); Postgres omits
only "template0"/"template1".

Examples:
  dbdump list-databases -un=default -pw=secret -hn=10.0.0.5
  dbdump list-databases -un=postgres -pw=secret -hn=10.0.0.5 -dt=postgres
`)
}

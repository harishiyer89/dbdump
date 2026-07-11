// Command dbdump connects to a database, introspects its schema, and
// writes a dependency-ordered .sql dump (schema + optionally data).
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/littlebitlabs/dbdump/internal/config"
	"github.com/littlebitlabs/dbdump/internal/dumper"

	_ "github.com/littlebitlabs/dbdump/internal/dumper/clickhouse"
	_ "github.com/littlebitlabs/dbdump/internal/dumper/mysql"
	_ "github.com/littlebitlabs/dbdump/internal/dumper/postgres"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		fmt.Fprintf(os.Stderr, "dbdump: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) > 0 && (args[0] == "--version" || args[0] == "-version" || args[0] == "-v") {
		fmt.Println(versionString())
		return nil
	}

	cfg, err := config.Parse(args)
	if err != nil {
		return err
	}

	d, err := dumper.New(cfg.DatabaseType)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	fmt.Fprintf(os.Stderr, "connecting to %s at %s:%d as %q...\n", cfg.DatabaseType, cfg.Hostname, cfg.Port, cfg.Username)
	if err := d.Connect(ctx, cfg); err != nil {
		return err
	}
	defer d.Close()

	wc, actualPath, err := openOutput(cfg)
	if err != nil {
		return fmt.Errorf("create output file: %w", err)
	}

	bw := bufio.NewWriter(wc)

	start := time.Now()
	fmt.Fprintf(os.Stderr, "dumping database %q -> %s...\n", cfg.Database, actualPath)
	dumpErr := d.Dump(ctx, bw, cfg)
	flushErr := bw.Flush()
	closeErr := wc.Close()

	if dumpErr != nil {
		return dumpErr
	}
	if flushErr != nil {
		return fmt.Errorf("flush output file: %w", flushErr)
	}
	if closeErr != nil {
		return fmt.Errorf("finalize output file: %w", closeErr)
	}

	fmt.Fprintf(os.Stderr, "done in %s -> %s\n", time.Since(start).Round(time.Millisecond), actualPath)
	return nil
}

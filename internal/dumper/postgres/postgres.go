// Package postgres will host the Postgres implementation of dumper.Dumper.
// Not implemented yet.
package postgres

import (
	"context"
	"fmt"
	"io"

	"github.com/littlebitlabs/dbdump/internal/config"
	"github.com/littlebitlabs/dbdump/internal/dumper"
)

func init() {
	dumper.Register(config.Postgres, New)
}

type Dumper struct{}

func New() dumper.Dumper { return &Dumper{} }

func (d *Dumper) Connect(ctx context.Context, cfg *config.Config) error {
	return fmt.Errorf("database type %q is not implemented yet", config.Postgres)
}

func (d *Dumper) Dump(ctx context.Context, w io.Writer, cfg *config.Config) error {
	return fmt.Errorf("database type %q is not implemented yet", config.Postgres)
}

func (d *Dumper) ListDatabases(ctx context.Context) ([]string, error) {
	return nil, fmt.Errorf("database type %q is not implemented yet", config.Postgres)
}

func (d *Dumper) DumpNative(ctx context.Context, zipPath string, cfg *config.Config) ([]string, error) {
	return nil, fmt.Errorf("database type %q is not implemented yet", config.Postgres)
}

func (d *Dumper) Exec(ctx context.Context, statement string) error {
	return fmt.Errorf("database type %q is not implemented yet", config.Postgres)
}

func (d *Dumper) RestoreNative(ctx context.Context, cfg *config.Config, database, table string, open func() (io.ReadCloser, error)) error {
	return fmt.Errorf("database type %q is not implemented yet", config.Postgres)
}

func (d *Dumper) Close() error { return nil }

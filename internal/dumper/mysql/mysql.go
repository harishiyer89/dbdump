// Package mysql will host the MySQL implementation of dumper.Dumper.
// Not implemented yet.
package mysql

import (
	"context"
	"fmt"
	"io"

	"github.com/littlebitlabs/dbdump/internal/config"
	"github.com/littlebitlabs/dbdump/internal/dumper"
	"github.com/littlebitlabs/dbdump/internal/schema"
)

func init() {
	dumper.Register(config.MySQL, New)
}

type Dumper struct{}

func New() dumper.Dumper { return &Dumper{} }

func (d *Dumper) Connect(ctx context.Context, cfg *config.Config) error {
	return fmt.Errorf("database type %q is not implemented yet", config.MySQL)
}

func (d *Dumper) Dump(ctx context.Context, w io.Writer, cfg *config.Config) error {
	return fmt.Errorf("database type %q is not implemented yet", config.MySQL)
}

func (d *Dumper) DumpPortableSchema(ctx context.Context, w io.Writer, cfg *config.Config) error {
	return fmt.Errorf("database type %q is not implemented yet", config.MySQL)
}

func (d *Dumper) DumpPortableData(ctx context.Context, outputBase string, cfg *config.Config) ([]string, error) {
	return nil, fmt.Errorf("database type %q is not implemented yet", config.MySQL)
}

func (d *Dumper) ApplyPortableSchema(ctx context.Context, cfg *config.Config, db *schema.Database) error {
	return fmt.Errorf("database type %q is not implemented yet", config.MySQL)
}

func (d *Dumper) LoadPortableData(ctx context.Context, cfg *config.Config, r io.Reader) error {
	return fmt.Errorf("database type %q is not implemented yet", config.MySQL)
}

func (d *Dumper) ListDatabases(ctx context.Context) ([]string, error) {
	return nil, fmt.Errorf("database type %q is not implemented yet", config.MySQL)
}

func (d *Dumper) DumpNative(ctx context.Context, zipPath string, cfg *config.Config) ([]string, error) {
	return nil, fmt.Errorf("database type %q is not implemented yet", config.MySQL)
}

func (d *Dumper) Exec(ctx context.Context, statement string) error {
	return fmt.Errorf("database type %q is not implemented yet", config.MySQL)
}

func (d *Dumper) RestoreNative(ctx context.Context, cfg *config.Config, database, table string, open func() (io.ReadCloser, error)) error {
	return fmt.Errorf("database type %q is not implemented yet", config.MySQL)
}

func (d *Dumper) Finalize(ctx context.Context, cfg *config.Config) error {
	return nil
}

func (d *Dumper) Close() error { return nil }

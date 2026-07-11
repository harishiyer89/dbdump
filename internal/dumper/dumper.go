// Package dumper defines the database-agnostic contract that every
// backend (ClickHouse, Postgres, MySQL, ...) implements, plus a registry
// used to select one by name at runtime.
package dumper

import (
	"context"
	"fmt"
	"io"

	"github.com/littlebitlabs/dbdump/internal/config"
)

// Dumper connects to a target database and writes a full schema+data dump.
type Dumper interface {
	// Connect establishes a connection to the database described by cfg.
	Connect(ctx context.Context, cfg *config.Config) error

	// Dump writes the dependency-ordered schema (and, unless
	// cfg.SchemaOnly, data) for cfg.Database to w.
	Dump(ctx context.Context, w io.Writer, cfg *config.Config) error

	// ListDatabases returns the names of every database visible on the
	// connected server, for --list-databases.
	ListDatabases(ctx context.Context) ([]string, error)

	// Close releases any resources held by the connection.
	Close() error
}

// Factory constructs a new, unconnected Dumper.
type Factory func() Dumper

var registry = map[config.DatabaseType]Factory{}

// Register makes a Dumper factory available under the given database type.
// Backends call this from an init() function.
func Register(dbType config.DatabaseType, factory Factory) {
	registry[dbType] = factory
}

// New looks up the registered factory for cfg.DatabaseType and constructs a
// Dumper. It returns an error if the database type has no implementation.
func New(dbType config.DatabaseType) (Dumper, error) {
	factory, ok := registry[dbType]
	if !ok {
		return nil, fmt.Errorf("database type %q is not implemented yet", dbType)
	}
	return factory(), nil
}

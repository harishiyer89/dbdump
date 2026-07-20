// Package dumper defines the database-agnostic contract that every
// backend (ClickHouse, Postgres, MySQL, ...) implements, plus a registry
// used to select one by name at runtime.
package dumper

import (
	"context"
	"fmt"
	"io"

	"github.com/littlebitlabs/dbdump/internal/config"
	"github.com/littlebitlabs/dbdump/internal/schema"
)

// Dumper connects to a target database and writes a full schema+data dump.
type Dumper interface {
	// Connect establishes a connection to the database described by cfg.
	Connect(ctx context.Context, cfg *config.Config) error

	// Dump writes the dependency-ordered schema (and, unless
	// cfg.SchemaOnly, data) for cfg.Database to w.
	Dump(ctx context.Context, w io.Writer, cfg *config.Config) error

	// DumpPortableSchema writes cfg.Database's schema, converted to the
	// engine-neutral IR (internal/schema), as JSON to w -- for
	// --format=portable -so. No destination engine is named or needed:
	// that's chosen later, at restore time, by whichever backend's
	// ApplyPortableSchema renders this same IR into its own DDL.
	DumpPortableSchema(ctx context.Context, w io.Writer, cfg *config.Config) error

	// DumpPortableData writes cfg.Database's data (every hasData()-
	// eligible table) in the engine-neutral binary row format
	// (internal/portable), for --format=portable -do. Also
	// destination-agnostic; a decoded value doesn't need to know its
	// eventual destination to be represented losslessly.
	//
	// outputBase names the artifact (e.g. ".../dbdump_portable_<ts>.dbdata"),
	// but this isn't necessarily the only file written: tables small
	// enough to fit under --fetch-batch-size are grouped into one file at
	// outputBase, while any table that needs chunked extraction gets its
	// own "<base>_<table>.dbdata" alongside it -- both so a single huge
	// table isn't one huge file to transfer whole, and so a chunk failure
	// only costs that table's progress, not the rest of the database's.
	// Returns every path actually written, in the same shape as
	// DumpNative's zip-entry list.
	DumpPortableData(ctx context.Context, outputBase string, cfg *config.Config) ([]string, error)

	// ApplyPortableSchema renders db (deserialized from a
	// --format=portable schema file) into this backend's own DDL and
	// applies it via Exec, for `dbdump restore`. This is the
	// destination-specific half of the pair above -- whichever backend
	// -dt selects at restore time.
	ApplyPortableSchema(ctx context.Context, cfg *config.Config, db *schema.Database) error

	// LoadPortableData reads the engine-neutral binary row format from r
	// and bulk-loads it via this backend's own fast native insert API
	// (pgx.CopyFrom / clickhouse-go batch.Append -- not SQL text), for
	// `dbdump restore`. This is what keeps --format=portable close to
	// --format=native speed despite being cross-engine.
	LoadPortableData(ctx context.Context, cfg *config.Config, r io.Reader) error

	// ListDatabases returns the names of every database visible on the
	// connected server, for --list-databases.
	ListDatabases(ctx context.Context) ([]string, error)

	// DumpNative writes each dumpable entity's data (see cfg.DumpMVData)
	// for cfg.Database into a single zip archive at zipPath, as one
	// <database>/<table>.native entry per table (cfg.Compression controls
	// whether entries are DEFLATE-compressed or stored raw), for
	// --format=native. It carries no schema -- callers pair it with a
	// --schema-only SQL dump. Returns the entry names written.
	DumpNative(ctx context.Context, zipPath string, cfg *config.Config) ([]string, error)

	// Exec runs a single DDL/DML statement. Used by `dbdump restore` to
	// replay a schema.sql's CREATE statements.
	Exec(ctx context.Context, statement string) error

	// RestoreNative loads a Native-format data stream (as produced by
	// DumpNative) into database.table, for `dbdump restore`. open is
	// called fresh for each retry attempt rather than passing a single
	// io.Reader, so the caller doesn't need to provide a seekable stream
	// -- a plain file path or a zip archive entry can each be reopened
	// independently from scratch.
	RestoreNative(ctx context.Context, cfg *config.Config, database, table string, open func() (io.ReadCloser, error)) error

	// Finalize runs once, after schema and data have both been loaded, at
	// the end of `dbdump restore`. Most backends have nothing to do here.
	// Postgres uses it to REFRESH any materialized views that were
	// created WITH NO DATA, since those can't be populated via
	// RestoreNative (COPY is rejected against a materialized view) and
	// need to be recomputed against the now-loaded base tables instead.
	Finalize(ctx context.Context, cfg *config.Config) error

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

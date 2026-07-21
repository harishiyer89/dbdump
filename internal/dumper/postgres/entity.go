package postgres

// entityKind identifies what kind of catalog object an entity represents.
// Phase 1 covers ordinary/partitioned tables, views, materialized views,
// and column-owned sequences (for identity/serial defaults) -- foreign
// tables and standalone (unowned) sequences aren't handled yet.
type entityKind string

const (
	kindTable    entityKind = "table"
	kindView     entityKind = "view"
	kindMatview  entityKind = "matview"
	kindSequence entityKind = "sequence"
)

// namedDef is a named constraint or similar SQL clause pair.
type namedDef struct {
	Name string
	Def  string
}

// column is one column of a table, enough to reconstruct its DDL.
type column struct {
	Name    string
	Type    string // format_type() result, e.g. "integer", "character varying(64)"
	NotNull bool
	Default string // pg_get_expr() result; "" if the column has no default
	Comment string // col_description() result; "" if the column has no comment

	// Identity is "ALWAYS", "BY DEFAULT", or "" (not an identity column;
	// a plain nextval() default, if any, is in Default instead). Mirrors
	// pg_attribute.attidentity's 'a'/'d'/'' values.
	Identity string
}

// entity is one dumpable object in a Postgres database: a table, view,
// materialized view, or column-owned sequence.
type entity struct {
	Schema string
	Name   string
	Kind   entityKind

	Columns []column // tables only

	ViewDef string // views/matviews only: pg_get_viewdef() body

	// Constraints holds PRIMARY KEY/UNIQUE/FOREIGN KEY/CHECK constraints,
	// name plus clause (from pg_get_constraintdef()), ready to append
	// inside the CREATE TABLE's column list as "CONSTRAINT name clause".
	Constraints []namedDef

	// IndexDefs holds CREATE INDEX statements (from pg_get_indexdef()) for
	// indexes not already implied by a constraint above.
	IndexDefs []string

	// Sequence details (Kind == kindSequence only), from pg_sequences.
	SeqDataType    string
	SeqStart       int64
	SeqMin         int64
	SeqMax         int64
	SeqIncrement   int64
	SeqCycle       bool
	SeqLastValue   int64
	SeqOwnerSchema string // table that owns this sequence, for the ALTER SEQUENCE OWNED BY clause
	SeqOwnerTable  string
	SeqOwnerColumn string

	// PrimaryKey is the ordered PK column list, or the first usable unique
	// index's columns if there's no PK. Used as the chunking key for
	// --format=native; empty means "no usable key, fetch unchunked".
	PrimaryKey []string

	// dependsOn holds the qualified names (see key()) of entities that
	// must be created before this one.
	dependsOn map[string]struct{}
}

// key identifies this entity as a dependency-graph node -- schema-
// qualified since two schemas in the same database can have same-named
// tables.
func (e *entity) key() string {
	return e.Schema + "." + e.Name
}

// qualifiedName is this entity's name as it should appear in emitted SQL.
func (e *entity) qualifiedName() string {
	return quoteIdent(e.Schema) + "." + quoteIdent(e.Name)
}

func (e *entity) addDependency(key string) {
	if key == "" || key == e.key() {
		return
	}
	if e.dependsOn == nil {
		e.dependsOn = map[string]struct{}{}
	}
	e.dependsOn[key] = struct{}{}
}

// hasData reports whether this entity's data should be extracted for
// --format=native. Views have no storage; materialized views physically
// store data but reject COPY (only REFRESH MATERIALIZED VIEW can populate
// one) -- so they're dumped WITH NO DATA and repopulated by
// Dumper.Finalize after the base tables they depend on are restored,
// which is also strictly more correct than replaying a stale snapshot
// would be. Sequences have no row data of their own (their current value
// is captured as part of their DDL instead, see ddl.go).
func (e *entity) hasData() bool {
	return e.Kind == kindTable
}

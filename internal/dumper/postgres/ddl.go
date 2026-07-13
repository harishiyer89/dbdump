package postgres

import (
	"fmt"
	"strings"
)

// viewBody strips the trailing statement terminator pg_get_viewdef()
// includes in its own output, since the caller (writeSchema) adds its
// own -- left in place, it would split the CREATE statement into two
// (the second an invalid bare "WITH NO DATA"/fragment).
func viewBody(def string) string {
	return strings.TrimSuffix(strings.TrimSpace(def), ";")
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// createStatement builds the CREATE statement(s) for e. Tables and
// sequences can need more than one statement (CREATE TABLE plus separate
// CREATE INDEX statements; CREATE SEQUENCE plus a setval() to restore its
// current value and an ALTER SEQUENCE OWNED BY), so this returns them
// joined, ready to write out as-is.
func createStatement(e *entity) string {
	switch e.Kind {
	case kindTable:
		return createTableStatement(e)
	case kindView:
		return fmt.Sprintf("CREATE VIEW %s AS\n%s", e.qualifiedName(), viewBody(e.ViewDef))
	case kindMatview:
		return fmt.Sprintf("CREATE MATERIALIZED VIEW %s AS\n%s\nWITH NO DATA", e.qualifiedName(), viewBody(e.ViewDef))
	case kindSequence:
		return createSequenceStatement(e)
	default:
		return ""
	}
}

func createTableStatement(e *entity) string {
	var lines []string
	for _, c := range e.Columns {
		lines = append(lines, "    "+columnDDL(c))
	}
	for _, con := range e.Constraints {
		lines = append(lines, fmt.Sprintf("    CONSTRAINT %s %s", quoteIdent(con.Name), con.Def))
	}

	var b strings.Builder
	fmt.Fprintf(&b, "CREATE TABLE %s (\n", e.qualifiedName())
	b.WriteString(strings.Join(lines, ",\n"))
	b.WriteString("\n)")

	for _, idx := range e.IndexDefs {
		b.WriteString(";\n")
		b.WriteString(idx)
	}
	return b.String()
}

func columnDDL(c column) string {
	parts := []string{quoteIdent(c.Name), c.Type}
	switch {
	case c.Identity != "":
		parts = append(parts, "GENERATED", c.Identity, "AS IDENTITY")
	case c.Default != "":
		parts = append(parts, "DEFAULT", c.Default)
	}
	if c.NotNull {
		parts = append(parts, "NOT NULL")
	}
	return strings.Join(parts, " ")
}

// createSequenceStatement recreates a column-owned (classic SERIAL)
// sequence and restores its current counter value via setval (so
// subsequent application inserts don't collide with already-restored
// rows). Re-linking it to its owning column (ALTER SEQUENCE ... OWNED
// BY) is deliberately not done here -- that needs the owning *table* to
// already exist, which is the opposite of the DEFAULT nextval() ordering
// requirement that puts the sequence before its table. See
// ownedByStatement, emitted in its own pass after every table exists.
func createSequenceStatement(e *entity) string {
	cycle := ""
	if e.SeqCycle {
		cycle = " CYCLE"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "CREATE SEQUENCE %s AS %s START WITH %d INCREMENT BY %d MINVALUE %d MAXVALUE %d%s;\n",
		e.qualifiedName(), e.SeqDataType, e.SeqStart, e.SeqIncrement, e.SeqMin, e.SeqMax, cycle)
	fmt.Fprintf(&b, "SELECT setval(%s, %d, true)", quoteLiteral(e.qualifiedName()), e.SeqLastValue)
	return b.String()
}

// ownedByStatement returns the ALTER SEQUENCE ... OWNED BY statement for
// a column-owned sequence, meant to be emitted only after its owning
// table has already been created.
func ownedByStatement(e *entity) string {
	return fmt.Sprintf("ALTER SEQUENCE %s OWNED BY %s.%s.%s",
		e.qualifiedName(), quoteIdent(e.SeqOwnerSchema), quoteIdent(e.SeqOwnerTable), quoteIdent(e.SeqOwnerColumn))
}

func quoteLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// entityLabel is a human-readable label for an entity's comment header.
func entityLabel(e *entity) string {
	switch e.Kind {
	case kindView:
		return "View"
	case kindMatview:
		return "Materialized View"
	case kindSequence:
		return "Sequence"
	default:
		return "Table"
	}
}

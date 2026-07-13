package postgres

import (
	"fmt"
	"io"
	"sort"
)

// writeDropPreamble drops every view and materialized view in entities up
// front, before any table is touched -- same rationale as ClickHouse's
// writeDropViewsPreamble: a view/matview left over from a previous load
// shouldn't be able to interact with data being reloaded below it. Tables
// aren't included here since their own CREATE (with DROP if addDrop is
// set) handles them individually, in dependency order.
func writeDropPreamble(w io.Writer, entities []*entity) {
	var names []string
	for _, e := range entities {
		if e.Kind == kindView || e.Kind == kindMatview {
			names = append(names, e.qualifiedName())
		}
	}
	if len(names) == 0 {
		return
	}
	sort.Strings(names)

	fmt.Fprintf(w, "-- ----------------------------\n")
	fmt.Fprintf(w, "-- Drop existing views/materialized views first so none are left around\n")
	fmt.Fprintf(w, "-- to conflict with the schema being (re)created below.\n")
	fmt.Fprintf(w, "-- ----------------------------\n")
	for _, name := range names {
		fmt.Fprintf(w, "DROP VIEW IF EXISTS %s CASCADE;\n", name)
	}
	fmt.Fprintln(w)
}

// writeSchema emits the CREATE statement(s) for a single entity, preceded
// by a DROP IF EXISTS only when addDrop is set. Views/matviews are
// skipped here even when addDrop is set -- writeDropPreamble already
// dropped every one of them up front.
func writeSchema(w io.Writer, e *entity, addDrop bool) error {
	fmt.Fprintf(w, "-- ----------------------------\n")
	fmt.Fprintf(w, "-- %s: %s\n", entityLabel(e), e.qualifiedName())
	fmt.Fprintf(w, "-- ----------------------------\n")

	isViewOrMatview := e.Kind == kindView || e.Kind == kindMatview
	if addDrop && !isViewOrMatview {
		dropKind := "TABLE"
		if e.Kind == kindSequence {
			dropKind = "SEQUENCE"
		}
		fmt.Fprintf(w, "DROP %s IF EXISTS %s;\n", dropKind, e.qualifiedName())
	}

	fmt.Fprintf(w, "%s;\n\n", createStatement(e))
	return nil
}

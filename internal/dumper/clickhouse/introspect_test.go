package clickhouse

import "testing"

// TestExtraDependencies_MaterializedViewToAndFrom guards against a bug
// where system.tables' dependencies_table column was read backwards:
// it lists entities that depend on the current row (materialized views
// reading from it), not the current row's own dependencies. It also never
// tracks a materialized view's TO-target or a plain View's sources at all,
// so those must come from parsing the DDL.
func TestExtraDependencies_MaterializedViewToAndFrom(t *testing.T) {
	mv := &entity{
		Database: "shop",
		Name:     "order_totals_mv",
		Engine:   "MaterializedView",
		CreateQuery: "CREATE MATERIALIZED VIEW shop.order_totals_mv TO shop.order_totals " +
			"(`customer_id` UInt32, `total` Float64) AS SELECT customer_id, amount AS total FROM shop.orders",
	}
	mv.MVTarget = "order_totals" // normally set by introspect() before extraDependencies runs

	deps := extraDependencies(mv)
	want := map[string]bool{"order_totals": false, "orders": false}
	for _, d := range deps {
		if _, ok := want[d]; ok {
			want[d] = true
		}
	}
	for name, found := range want {
		if !found {
			t.Errorf("expected extraDependencies to include %q, got %v", name, deps)
		}
	}
}

func TestExtraDependencies_ViewJoinSources(t *testing.T) {
	v := &entity{
		Database: "shop",
		Name:     "recent_orders",
		Engine:   "View",
		CreateQuery: "CREATE VIEW shop.recent_orders (`id` UInt32) AS SELECT o.id, c.name " +
			"FROM shop.orders AS o INNER JOIN shop.customers AS c ON o.customer_id = c.id",
	}

	deps := extraDependencies(v)
	want := map[string]bool{"orders": false, "customers": false}
	for _, d := range deps {
		if _, ok := want[d]; ok {
			want[d] = true
		}
	}
	for name, found := range want {
		if !found {
			t.Errorf("expected extraDependencies to include %q, got %v", name, deps)
		}
	}
}

// TestIntrospectAndTopoSort_EndToEndOrdering reproduces the full pipeline
// (dependencies_table reversal + DDL fallback + topo sort) that a live
// smoke test caught failing before the fix.
func TestIntrospectAndTopoSort_EndToEndOrdering(t *testing.T) {
	customers := &entity{Database: "shop", Name: "customers", Engine: "MergeTree"}
	orders := &entity{Database: "shop", Name: "orders", Engine: "MergeTree"}
	orderTotals := &entity{Database: "shop", Name: "order_totals", Engine: "SummingMergeTree"}
	mv := &entity{
		Database: "shop",
		Name:     "order_totals_mv",
		Engine:   "MaterializedView",
		CreateQuery: "CREATE MATERIALIZED VIEW shop.order_totals_mv TO shop.order_totals " +
			"(`customer_id` UInt32, `total` Float64) AS SELECT customer_id, amount AS total FROM shop.orders",
	}
	mv.MVTarget = "order_totals" // normally set by introspect() before extraDependencies runs
	view := &entity{
		Database: "shop",
		Name:     "recent_orders",
		Engine:   "View",
		CreateQuery: "CREATE VIEW shop.recent_orders (`id` UInt32) AS SELECT o.id, c.name " +
			"FROM shop.orders AS o INNER JOIN shop.customers AS c ON o.customer_id = c.id",
	}

	all := []*entity{mv, view, orderTotals, orders, customers}
	byName := map[string]*entity{}
	for _, e := range all {
		byName[e.Name] = e
	}
	for _, e := range all {
		for _, dep := range extraDependencies(e) {
			if _, ok := byName[dep]; ok {
				e.addDependency(dep)
			}
		}
	}

	ordered, cyclic := topoSort(all)
	if len(cyclic) != 0 {
		t.Fatalf("unexpected cycle: %v", cyclic)
	}

	pos := map[string]int{}
	for i, e := range ordered {
		pos[e.Name] = i
	}

	if pos["orders"] > pos["order_totals_mv"] {
		t.Errorf("orders must come before order_totals_mv, got order %v", names(ordered))
	}
	if pos["order_totals"] > pos["order_totals_mv"] {
		t.Errorf("order_totals must come before order_totals_mv, got order %v", names(ordered))
	}
	if pos["orders"] > pos["recent_orders"] {
		t.Errorf("orders must come before recent_orders, got order %v", names(ordered))
	}
	if pos["customers"] > pos["recent_orders"] {
		t.Errorf("customers must come before recent_orders, got order %v", names(ordered))
	}
}

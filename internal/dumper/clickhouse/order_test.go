package clickhouse

import (
	"reflect"
	"testing"
)

func names(entities []*entity) []string {
	out := make([]string, len(entities))
	for i, e := range entities {
		out[i] = e.Name
	}
	return out
}

func TestTopoSort_ParentsBeforeDependents(t *testing.T) {
	orders := &entity{Database: "shop", Name: "orders", Engine: "MergeTree"}
	customers := &entity{Database: "shop", Name: "customers", Engine: "MergeTree"}
	orderView := &entity{Database: "shop", Name: "order_summary", Engine: "View"}
	orderView.addDependency("orders")
	orderView.addDependency("customers")

	mv := &entity{Database: "shop", Name: "orders_mv", Engine: "MaterializedView"}
	mv.addDependency("order_summary")

	entities := []*entity{mv, orderView, orders, customers}
	ordered, cyclic := topoSort(entities)

	if len(cyclic) != 0 {
		t.Fatalf("unexpected cycle: %v", cyclic)
	}

	pos := map[string]int{}
	for i, e := range ordered {
		pos[e.Name] = i
	}

	if pos["orders"] > pos["order_summary"] {
		t.Errorf("orders must come before order_summary, got order %v", names(ordered))
	}
	if pos["customers"] > pos["order_summary"] {
		t.Errorf("customers must come before order_summary, got order %v", names(ordered))
	}
	if pos["order_summary"] > pos["orders_mv"] {
		t.Errorf("order_summary must come before orders_mv, got order %v", names(ordered))
	}
}

func TestTopoSort_DeterministicTieBreak(t *testing.T) {
	a := &entity{Database: "d", Name: "b_table", Engine: "MergeTree"}
	b := &entity{Database: "d", Name: "a_table", Engine: "MergeTree"}

	ordered, _ := topoSort([]*entity{a, b})
	got := names(ordered)
	want := []string{"a_table", "b_table"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestTopoSort_CycleFallsBackAlphabetically(t *testing.T) {
	a := &entity{Database: "d", Name: "a", Engine: "MergeTree"}
	b := &entity{Database: "d", Name: "b", Engine: "MergeTree"}
	a.addDependency("b")
	b.addDependency("a")

	ordered, cyclic := topoSort([]*entity{a, b})
	if len(ordered) != 2 {
		t.Fatalf("expected all entities still emitted, got %v", names(ordered))
	}
	if len(cyclic) != 2 {
		t.Errorf("expected both entities reported as cyclic, got %v", cyclic)
	}
}

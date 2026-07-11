package clickhouse

import "testing"

// TestHasData_MaterializedViewWithExplicitTarget guards against a bug found
// via a live smoke test: a materialized view with an explicit TO-target
// shares physical storage with that target table. Dumping data for both
// double-inserts every row on replay, so the MV itself must report no data.
func TestHasData_MaterializedViewWithExplicitTarget(t *testing.T) {
	mv := &entity{Engine: "MaterializedView", MVTarget: "order_totals"}
	if mv.hasData() {
		t.Error("materialized view with an explicit TO-target must not dump its own data")
	}
}

// TestHasData_MaterializedViewImplicitTarget covers the opposite case: no
// TO clause means the MV owns its own (internal) storage, which is only
// reachable by dumping data through the MV's own name.
func TestHasData_MaterializedViewImplicitTarget(t *testing.T) {
	mv := &entity{Engine: "MaterializedView", MVTarget: ""}
	if !mv.hasData() {
		t.Error("materialized view with an implicit target must dump its own data")
	}
}

func TestIsInternal_InnerTables(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{".inner_id.5d44253d-ced2-41dd-ad79-28e293542c2f", true},
		{".inner.5d44253d-ced2-41dd-ad79-28e293542c2f", true},
		{"order_totals", false},
		{"inner_something", false},
	}
	for _, tc := range cases {
		e := &entity{Name: tc.name}
		if got := e.isInternal(); got != tc.want {
			t.Errorf("isInternal(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

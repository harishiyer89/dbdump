package clickhouse

import "testing"

func TestMVTargetSet(t *testing.T) {
	entities := []*entity{
		{Name: "orders", Engine: "MergeTree"},
		{Name: "order_totals", Engine: "SummingMergeTree"},
		{Name: "order_totals_mv", Engine: "MaterializedView", MVTarget: "order_totals"},
		{Name: "implicit_mv", Engine: "MaterializedView", MVTarget: ""},
	}

	targets := mvTargetSet(entities)
	if !targets["order_totals"] {
		t.Error("expected order_totals to be an MV target")
	}
	if len(targets) != 1 {
		t.Errorf("expected exactly one MV target, got %v", targets)
	}
}

func TestShouldDumpData_DumpMVDataFalse(t *testing.T) {
	mvTargets := map[string]bool{"order_totals": true}

	cases := []struct {
		name string
		e    *entity
		want bool
	}{
		{"plain base table", &entity{Name: "customers", Engine: "MergeTree"}, true},
		{"explicit MV target table, skipped for live repopulation", &entity{Name: "order_totals", Engine: "SummingMergeTree"}, false},
		{"materialized view itself", &entity{Name: "implicit_mv", Engine: "MaterializedView"}, false},
		{"plain view", &entity{Name: "recent_orders", Engine: "View"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldDumpData(tc.e, false, mvTargets); got != tc.want {
				t.Errorf("shouldDumpData(%q, dumpMVData=false) = %v, want %v", tc.e.Name, got, tc.want)
			}
		})
	}
}

func TestShouldDumpData_DumpMVDataTrue(t *testing.T) {
	mvTargets := map[string]bool{"order_totals": true}

	cases := []struct {
		name string
		e    *entity
		want bool
	}{
		{"plain base table", &entity{Name: "customers", Engine: "MergeTree"}, true},
		{"explicit MV target table dumps its own data as usual", &entity{Name: "order_totals", Engine: "SummingMergeTree"}, true},
		{"implicit-target MV dumps its own data", &entity{Name: "implicit_mv", Engine: "MaterializedView", MVTarget: ""}, true},
		{"explicit-target MV never dumps its own data (target already covers it)", &entity{Name: "order_totals_mv", Engine: "MaterializedView", MVTarget: "order_totals"}, false},
		{"plain view never has data", &entity{Name: "recent_orders", Engine: "View"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldDumpData(tc.e, true, mvTargets); got != tc.want {
				t.Errorf("shouldDumpData(%q, dumpMVData=true) = %v, want %v", tc.e.Name, got, tc.want)
			}
		})
	}
}

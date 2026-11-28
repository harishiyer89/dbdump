package clickhouse

import (
	"reflect"
	"testing"
)

// Bug 0002: the portable OrderKey must follow the sorting key's order,
// not the table's column order.

func TestOrderKeyColumns(t *testing.T) {
	cols := []string{"id", "order_date", "product_id", "qty", "created_at", "customer"}
	cases := []struct {
		name string
		key  string
		want []string
	}{
		{"key order, not column order", "product_id, order_date, id", []string{"product_id", "order_date", "id"}},
		{"backticked names", "`product_id`, `id`", []string{"product_id", "id"}},
		{"expression over a column", "toStartOfMonth(created_at), id", []string{"created_at", "id"}},
		{"column used twice appears once", "toDate(created_at), created_at, id", []string{"created_at", "id"}},
		{"no partial identifier match", "product_id", []string{"product_id"}},
		{"multi-column expression in appearance order", "cityHash64(qty, id)", []string{"qty", "id"}},
		{"empty key", "", nil},
		{"tuple() key", "tuple()", nil},
	}
	for _, c := range cases {
		got := orderKeyColumns(splitTopLevelExpressions(c.key), cols)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: orderKeyColumns(%q) = %#v, want %#v", c.name, c.key, got, c.want)
		}
	}
}

func TestToSchemaTables_OrderKeyFollowsSortingKey(t *testing.T) {
	e := &entity{Database: "shop", Name: "orders", SortingKey: "product_id, order_date, id"}
	cols := map[string][]chColumn{"orders": {
		{Name: "id", Type: "UInt64", IsOrderKey: true},
		{Name: "order_date", Type: "Date", IsOrderKey: true},
		{Name: "product_id", Type: "UInt32", IsOrderKey: true},
		{Name: "qty", Type: "UInt16"},
	}}
	got := toSchemaTables([]*entity{e}, cols)[0].OrderKey
	want := []string{"product_id", "order_date", "id"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("OrderKey = %#v, want %#v", got, want)
	}
}

func TestToSchemaTables_OrderKeyFallsBackToFlags(t *testing.T) {
	// A sorting key that names no column (tuple()) keeps today's
	// behaviour: whatever system.columns flagged, in column order.
	e := &entity{Database: "shop", Name: "t", SortingKey: "tuple()"}
	cols := map[string][]chColumn{"t": {
		{Name: "a", Type: "UInt8", IsOrderKey: true},
		{Name: "b", Type: "UInt8"},
	}}
	got := toSchemaTables([]*entity{e}, cols)[0].OrderKey
	if !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("OrderKey = %#v, want [a]", got)
	}
}

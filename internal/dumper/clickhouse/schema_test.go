package clickhouse

import (
	"strings"
	"testing"
)

// TestWriteDropViewsPreamble guards against a bug found by a live replay
// test: if a destination already has the same materialized view defined
// (e.g. re-running a dump against a previously-loaded database), that MV
// stays live while its source table is dropped/recreated/repopulated later
// in the file, and its trigger fires on those INSERTs -- duplicating rows
// on top of the target table's own explicitly dumped data. Dropping every
// view/MV up front, before any table is touched, closes that window.
func TestWriteDropViewsPreamble(t *testing.T) {
	entities := []*entity{
		{Database: "shop", Name: "customers", Engine: "MergeTree"},
		{Database: "shop", Name: "order_totals_mv", Engine: "MaterializedView"},
		{Database: "shop", Name: "recent_orders", Engine: "View"},
	}

	var buf strings.Builder
	writeDropViewsPreamble(&buf, "shop", entities)
	out := buf.String()

	if !strings.Contains(out, "DROP TABLE IF EXISTS `shop`.`order_totals_mv`;") {
		t.Errorf("expected drop of order_totals_mv, got:\n%s", out)
	}
	if !strings.Contains(out, "DROP TABLE IF EXISTS `shop`.`recent_orders`;") {
		t.Errorf("expected drop of recent_orders, got:\n%s", out)
	}
	if strings.Contains(out, "`customers`") {
		t.Errorf("plain table must not appear in the views/MV drop preamble, got:\n%s", out)
	}
}

func TestWriteDropViewsPreamble_NoViews(t *testing.T) {
	entities := []*entity{
		{Database: "shop", Name: "customers", Engine: "MergeTree"},
	}

	var buf strings.Builder
	writeDropViewsPreamble(&buf, "shop", entities)
	if buf.String() != "" {
		t.Errorf("expected no output when there are no views/MVs, got:\n%s", buf.String())
	}
}

func TestWriteSchema_AddDropFalse_NoDropAtAll(t *testing.T) {
	e := &entity{Database: "shop", Name: "customers", Engine: "MergeTree", CreateQuery: "CREATE TABLE shop.customers (id UInt32) ENGINE = MergeTree"}

	var buf strings.Builder
	if err := writeSchema(&buf, e, false); err != nil {
		t.Fatalf("writeSchema: %v", err)
	}
	if strings.Contains(buf.String(), "DROP") {
		t.Errorf("expected no DROP statement when addDrop is false, got:\n%s", buf.String())
	}
	if !strings.Contains(buf.String(), "CREATE TABLE") {
		t.Errorf("expected the CREATE statement to still be written, got:\n%s", buf.String())
	}
}

func TestWriteSchema_AddDropTrue_PlainTableGetsOwnDrop(t *testing.T) {
	e := &entity{Database: "shop", Name: "customers", Engine: "MergeTree", CreateQuery: "CREATE TABLE shop.customers (id UInt32) ENGINE = MergeTree"}

	var buf strings.Builder
	if err := writeSchema(&buf, e, true); err != nil {
		t.Fatalf("writeSchema: %v", err)
	}
	if !strings.Contains(buf.String(), "DROP TABLE IF EXISTS `shop`.`customers`;") {
		t.Errorf("expected a DROP statement for a plain table when addDrop is true, got:\n%s", buf.String())
	}
}

// TestWriteSchema_AddDropTrue_ViewSkipsOwnDrop guards against the
// duplication a live dump surfaced: writeDropViewsPreamble already drops
// every View/MaterializedView up front when addDrop is true, so
// writeSchema must not repeat an identical DROP right before each one's
// own CREATE.
func TestWriteSchema_AddDropTrue_ViewSkipsOwnDrop(t *testing.T) {
	cases := []*entity{
		{Database: "shop", Name: "recent_orders", Engine: "View", CreateQuery: "CREATE VIEW shop.recent_orders AS SELECT 1"},
		{Database: "shop", Name: "order_totals_mv", Engine: "MaterializedView", CreateQuery: "CREATE MATERIALIZED VIEW shop.order_totals_mv AS SELECT 1"},
	}
	for _, e := range cases {
		t.Run(e.Engine, func(t *testing.T) {
			var buf strings.Builder
			if err := writeSchema(&buf, e, true); err != nil {
				t.Fatalf("writeSchema: %v", err)
			}
			if strings.Contains(buf.String(), "DROP") {
				t.Errorf("expected no DROP statement for %s (already covered by the preamble), got:\n%s", e.Engine, buf.String())
			}
		})
	}
}

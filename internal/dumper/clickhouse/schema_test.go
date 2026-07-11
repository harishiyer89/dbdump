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

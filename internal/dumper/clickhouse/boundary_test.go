package clickhouse

import (
	"testing"
	"time"
)

// Bug 0001: range boundaries for a Date key must not carry a time part.

func TestQuantileElemType(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Array(Date)", "Date"},
		{"Array(Date32)", "Date32"},
		{"Array(Nullable(Date))", "Date"},
		{"Array(LowCardinality(Date32))", "Date32"},
		{"Array(LowCardinality(Nullable(Date)))", "Date"},
		{"Array(DateTime)", "DateTime"},
		{"Array(DateTime64(3))", "DateTime64(3)"},
		{"Array(UInt32)", "UInt32"},
		{"Array(Float64)", "Float64"},
		{"UInt32", "UInt32"}, // not an array: returned unwrapped as-is
	}
	for _, c := range cases {
		if got := quantileElemType(c.in); got != c.want {
			t.Errorf("quantileElemType(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestFormatRangeBoundary(t *testing.T) {
	day := time.Date(2026, 5, 5, 0, 0, 0, 0, time.UTC)
	ts := time.Date(2026, 5, 5, 13, 4, 5, 0, time.UTC)
	cases := []struct {
		name   string
		v      any
		chType string
		want   string
	}{
		{"date", day, "Date", "'2026-05-05'"},
		{"date32", day, "Date32", "'2026-05-05'"},
		{"datetime keeps time", ts, "DateTime", "'2026-05-05 13:04:05'"},
		{"datetime at midnight keeps time", day, "DateTime", "'2026-05-05 00:00:00'"},
		{"uint32 unchanged", uint32(42), "UInt32", "42"},
		{"float unchanged", float64(1.5), "Float64", formatValue(float64(1.5))},
	}
	for _, c := range cases {
		if got := formatRangeBoundary(c.v, c.chType); got != c.want {
			t.Errorf("%s: formatRangeBoundary(%v, %q) = %s, want %s", c.name, c.v, c.chType, got, c.want)
		}
	}
}

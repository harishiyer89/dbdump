package schema

import "testing"

func TestCHRoundTripThroughPG(t *testing.T) {
	cases := []struct {
		ch     string
		wantPG string
	}{
		{"UInt64", "numeric(20,0)"},
		{"UInt16", "integer"},
		{"UInt8", "smallint"},
		{"Float64", "double precision"},
		{"String", "text"},
		{"DateTime", "timestamp"},
		{"Bool", "boolean"},
		{"Array(String)", "text[]"},
		{"Nullable(UInt32)", "bigint"},
		{"LowCardinality(String)", "text"},
		{"Decimal(18, 4)", "numeric(18,4)"},
	}
	for _, c := range cases {
		typ, _, ok := ParseCHType(c.ch)
		if !ok {
			t.Errorf("ParseCHType(%q): ok=false", c.ch)
			continue
		}
		if got := typ.RenderPG(); got != c.wantPG {
			t.Errorf("ParseCHType(%q).RenderPG() = %q, want %q", c.ch, got, c.wantPG)
		}
	}
}

func TestPGRoundTripThroughCH(t *testing.T) {
	cases := []struct {
		pg     string
		wantCH string
	}{
		{"smallint", "Int16"},
		{"integer", "Int32"},
		{"bigint", "Int64"},
		{"text", "String"},
		{"boolean", "Bool"},
		{"timestamp with time zone", "DateTime"},
		{"integer[]", "Array(Int32)"},
		{"numeric(10,2)", "Decimal(10,2)"},
		{"character varying(100)", "String"},
	}
	for _, c := range cases {
		typ, ok := ParsePGType(c.pg)
		if !ok {
			t.Errorf("ParsePGType(%q): ok=false", c.pg)
			continue
		}
		if got := typ.RenderCH(); got != c.wantCH {
			t.Errorf("ParsePGType(%q).RenderCH() = %q, want %q", c.pg, got, c.wantCH)
		}
	}
}

func TestRenderDefault(t *testing.T) {
	if _, ok := RenderDefault(&Expr{Text: "murmurHash3_64(now())"}); ok {
		t.Error("expected an unrecognized expression to report ok=false")
	}
	text, ok := RenderDefault(&Expr{Text: "now()"})
	if !ok || text != "now()" {
		t.Errorf("RenderDefault(now()) = (%q, %v), want (\"now()\", true)", text, ok)
	}
}

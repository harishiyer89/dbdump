package clickhouse

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

func TestFormatValue(t *testing.T) {
	u := uuid.MustParse("12345678-1234-1234-1234-123456789abc")
	dt := time.Date(2024, 3, 5, 10, 30, 0, 0, time.UTC)
	dtNanos := time.Date(2024, 3, 5, 10, 30, 0, 123000000, time.UTC)

	cases := []struct {
		name string
		in   any
		want string
	}{
		{"nil", nil, "NULL"},
		{"string", "hello", "'hello'"},
		{"string with quote", "it's", `'it\'s'`},
		{"string with backslash", `a\b`, `'a\\b'`},
		{"bool true", true, "true"},
		{"bool false", false, "false"},
		{"int64", int64(-42), "-42"},
		{"uint64", uint64(42), "42"},
		{"float64", float64(3.5), "3.5"},
		{"time no nanos", dt, "'2024-03-05 10:30:00'"},
		{"time with nanos", dtNanos, "'2024-03-05 10:30:00.123000000'"},
		{"decimal", decimal.RequireFromString("12.3400"), "12.34"},
		{"uuid", u, "'12345678-1234-1234-1234-123456789abc'"},
		{"ip", net.ParseIP("192.168.1.1"), "'192.168.1.1'"},
		{"nil string ptr", (*string)(nil), "NULL"},
		{"array of strings", []string{"a", "b"}, "['a','b']"},
		{"array of ints", []int32{1, 2, 3}, "[1,2,3]"},
		{"unnamed tuple", []any{int64(1), "x"}, "(1,'x')"},
		{"map", map[string]int32{"b": 2, "a": 1}, "{'a':1,'b':2}"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := formatValue(tc.in)
			if got != tc.want {
				t.Errorf("formatValue(%#v) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}

	if got := formatValue(*new(*string)); got != "NULL" {
		t.Errorf("nil *string via zero value: got %q", got)
	}

	s := "hi"
	if got := formatValue(&s); got != "'hi'" {
		t.Errorf("non-nil *string: got %q, want 'hi'", got)
	}
}

func TestWriteInsertCompactAndPretty(t *testing.T) {
	var compact, pretty strings.Builder
	prefix := "INSERT INTO `d`.`t` (`a`, `b`)"
	rows := []string{"(1,'x')", "(2,'y')"}

	writeInsert(&compact, prefix, rows, true)
	wantCompact := "INSERT INTO `d`.`t` (`a`, `b`) VALUES (1,'x'),(2,'y');\n"
	if compact.String() != wantCompact {
		t.Errorf("compact = %q, want %q", compact.String(), wantCompact)
	}

	writeInsert(&pretty, prefix, rows, false)
	wantPretty := "INSERT INTO `d`.`t` (`a`, `b`)\nVALUES\n    (1,'x'),\n    (2,'y');\n"
	if pretty.String() != wantPretty {
		t.Errorf("pretty = %q, want %q", pretty.String(), wantPretty)
	}
}

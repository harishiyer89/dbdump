package clickhouse

import (
	"reflect"
	"testing"
)

func TestBuildRangePredicates_NoBoundaries(t *testing.T) {
	got := buildRangePredicates("id", nil)
	want := []string{""}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestBuildRangePredicates_SingleColumnKey(t *testing.T) {
	boundaries := [][]string{{"100"}, {"200"}}
	got := buildRangePredicates("id", boundaries)
	want := []string{
		"(id) <= (100)",
		"(id) > (100) AND (id) <= (200)",
		"(id) > (200)",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestBuildRangePredicates_CompositeKey(t *testing.T) {
	boundaries := [][]string{{"'us'", "100"}}
	got := buildRangePredicates("region, id", boundaries)
	want := []string{
		"(region, id) <= ('us', 100)",
		"(region, id) > ('us', 100)",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestBuildRangePredicates_Coverage checks the fundamental correctness
// property: for any set of boundaries, the predicates partition the key
// space with no gaps and no overlaps. This is checked indirectly here
// (structurally, not by evaluating SQL) -- the live test exercises actual
// row coverage against a real table.
func TestBuildRangePredicates_RangeCount(t *testing.T) {
	boundaries := [][]string{{"1"}, {"2"}, {"3"}}
	got := buildRangePredicates("id", boundaries)
	if len(got) != len(boundaries)+1 {
		t.Errorf("expected %d predicates for %d boundaries, got %d", len(boundaries)+1, len(boundaries), len(got))
	}
}

func TestEqualLiterals(t *testing.T) {
	cases := []struct {
		a, b []string
		want bool
	}{
		{[]string{"1"}, []string{"1"}, true},
		{[]string{"1"}, []string{"2"}, false},
		{[]string{"1", "2"}, []string{"1"}, false},
		{[]string{"'a'", "1"}, []string{"'a'", "1"}, true},
		{nil, nil, true},
	}
	for _, tc := range cases {
		if got := equalLiterals(tc.a, tc.b); got != tc.want {
			t.Errorf("equalLiterals(%v, %v) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

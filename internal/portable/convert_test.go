package portable

import (
	"math/big"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

// TestToInt64_NumericUint64Overflow covers a recovered ClickHouse UInt64
// value exceeding math.MaxInt64, whose pgtype.Numeric.Int64Value() call
// rejects it outright even though it fits in a uint64.
func TestToInt64_NumericUint64Overflow(t *testing.T) {
	n := pgtype.Numeric{Int: big.NewInt(0).SetUint64(18446744073709551615), Exp: 0, Valid: true}
	got, err := toInt64(n)
	if err != nil {
		t.Fatalf("toInt64: %v", err)
	}
	if uint64(got) != 18446744073709551615 {
		t.Errorf("got %d, want 18446744073709551615 (bit-cast)", uint64(got))
	}
}

// TestToInt64_NumericUint64OverflowWithExponent covers the same overflow
// case but with a nonzero Exp -- Postgres's binary wire format represents
// a round number by dropping trailing zero digit groups and recording a
// positive Exp instead, so the actual value is Int * 10^Exp, not just
// Int. Reproduces a live failure ("cannot convert {124234835852570687 2
// false finite true} to int64") seen dumping a numeric(20,0) column back
// out of Postgres.
func TestToInt64_NumericUint64OverflowWithExponent(t *testing.T) {
	n := pgtype.Numeric{Int: big.NewInt(124234835852570687), Exp: 2, Valid: true}
	got, err := toInt64(n)
	if err != nil {
		t.Fatalf("toInt64: %v", err)
	}
	want := uint64(12423483585257068700)
	if uint64(got) != want {
		t.Errorf("got %d, want %d", uint64(got), want)
	}
}

func TestToInt64_NumericSmallValue(t *testing.T) {
	n := pgtype.Numeric{Int: big.NewInt(42), Exp: 0, Valid: true}
	got, err := toInt64(n)
	if err != nil {
		t.Fatalf("toInt64: %v", err)
	}
	if got != 42 {
		t.Errorf("got %d, want 42", got)
	}
}

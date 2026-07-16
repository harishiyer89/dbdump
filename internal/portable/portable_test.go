package portable

import (
	"bytes"
	"testing"
	"time"

	"github.com/littlebitlabs/dbdump/internal/schema"
)

func TestRoundTrip(t *testing.T) {
	columns := []schema.Column{
		{Name: "id", Type: schema.Type{Kind: schema.KindUint, Width: 64}},
		{Name: "name", Type: schema.Type{Kind: schema.KindString}},
		{Name: "price", Type: schema.Type{Kind: schema.KindFloat, Width: 64}},
		{Name: "tags", Type: schema.Type{Kind: schema.KindArray, Elem: &schema.Type{Kind: schema.KindString}}},
		{Name: "active", Type: schema.Type{Kind: schema.KindBool}},
		{Name: "created", Type: schema.Type{Kind: schema.KindDateTime}},
		{Name: "note", Type: schema.Type{Kind: schema.KindString}, Nullable: true},
	}

	now := time.Date(2026, 7, 16, 12, 0, 0, 0, time.UTC)
	const bigUint64 = uint64(18446744073709551615) // math.MaxUint64, well above math.MaxInt64
	rows := [][]any{
		{uint64(1), "Foo", 9.99, []any{"red", "blue"}, true, now, "hello"},
		{uint64(2), "Bar", 19.5, []any{}, false, now, nil},
		{bigUint64, "Baz", 0.0, []any{}, false, now, nil},
	}

	var buf bytes.Buffer
	w := NewWriter(&buf)
	if err := w.WriteTable("widgets", columns); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if err := w.WriteRow(columns, row); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.EndTable(); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	r := NewReader(&buf)
	name, gotCols, ok, err := r.NextTable()
	if err != nil || !ok {
		t.Fatalf("NextTable: ok=%v err=%v", ok, err)
	}
	if name != "widgets" || len(gotCols) != len(columns) {
		t.Fatalf("got table %q with %d columns, want widgets/%d", name, len(gotCols), len(columns))
	}

	var gotRows [][]any
	for {
		vals, ok, err := r.NextRow(gotCols)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		gotRows = append(gotRows, vals)
	}
	if len(gotRows) != 3 {
		t.Fatalf("got %d rows, want 3", len(gotRows))
	}

	row0 := gotRows[0]
	if row0[0].(uint64) != 1 {
		t.Errorf("row0 id = %v, want 1", row0[0])
	}
	if row0[1].(string) != "Foo" {
		t.Errorf("row0 name = %v, want Foo", row0[1])
	}
	if row0[2].(float64) != 9.99 {
		t.Errorf("row0 price = %v, want 9.99", row0[2])
	}
	tags := row0[3].([]any)
	if len(tags) != 2 || tags[0] != "red" || tags[1] != "blue" {
		t.Errorf("row0 tags = %v, want [red blue]", tags)
	}
	if row0[4].(bool) != true {
		t.Errorf("row0 active = %v, want true", row0[4])
	}
	if !row0[5].(time.Time).Equal(now) {
		t.Errorf("row0 created = %v, want %v", row0[5], now)
	}
	if row0[6].(string) != "hello" {
		t.Errorf("row0 note = %v, want hello", row0[6])
	}

	row1 := gotRows[1]
	if row1[6] != nil {
		t.Errorf("row1 note = %v, want nil", row1[6])
	}
	tags1 := row1[3].([]any)
	if len(tags1) != 0 {
		t.Errorf("row1 tags = %v, want empty", tags1)
	}

	row2 := gotRows[2]
	if row2[0].(uint64) != bigUint64 {
		t.Errorf("row2 id = %v, want %v (a uint64 above math.MaxInt64 must round-trip losslessly)", row2[0], bigUint64)
	}

	// End of stream.
	_, _, ok, err = r.NextTable()
	if err != nil || ok {
		t.Fatalf("expected end of stream, got ok=%v err=%v", ok, err)
	}
}

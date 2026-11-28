package portable

import (
	"bytes"
	"testing"
	"time"

	"github.com/harishiyer89/dbdump/internal/schema"
)

// Bug 0005: a date must round-trip as the same calendar date, whatever
// timezone the source driver attached to it. clickhouse-go hands a Date
// back as midnight in the *server's* timezone; stored as an instant, a
// server east of UTC read back as the previous day.

func roundTrip(t *testing.T, col schema.Column, v any) any {
	t.Helper()
	var buf bytes.Buffer
	w := NewWriter(&buf)
	cols := []schema.Column{col}
	if err := w.WriteTable("t", cols); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteRow(cols, []any{v}); err != nil {
		t.Fatal(err)
	}
	if err := w.EndTable(); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	r := NewReader(&buf)
	_, gotCols, ok, err := r.NextTable()
	if err != nil || !ok {
		t.Fatalf("NextTable: ok=%v err=%v", ok, err)
	}
	row, ok, err := r.NextRow(gotCols)
	if err != nil || !ok {
		t.Fatalf("NextRow: ok=%v err=%v", ok, err)
	}
	return row[0]
}

func mustZone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Skipf("timezone %s not available: %v", name, err)
	}
	return loc
}

func TestDateKeepsCalendarDateInAnyZone(t *testing.T) {
	dateCol := schema.Column{Name: "d", Type: schema.Type{Kind: schema.KindDate}}
	for _, zone := range []string{"Asia/Kolkata", "Pacific/Kiritimati", "America/New_York", "Pacific/Pago_Pago", "UTC"} {
		loc := mustZone(t, zone)
		in := time.Date(2026, 1, 1, 0, 0, 0, 0, loc) // how a driver hands back a Date
		got, ok := roundTrip(t, dateCol, in).(time.Time)
		if !ok {
			t.Fatalf("%s: decoded value is not a time.Time", zone)
		}
		if y, m, d := got.Date(); y != 2026 || m != 1 || d != 1 {
			t.Errorf("%s: date round-tripped to %s, want 2026-01-01", zone, got.Format(time.RFC3339))
		}
		if got.Location() != time.UTC || got.Hour() != 0 || got.Minute() != 0 {
			t.Errorf("%s: decoded date = %s, want midnight UTC", zone, got.Format(time.RFC3339))
		}
	}
}

func TestDateArrayKeepsCalendarDates(t *testing.T) {
	loc := mustZone(t, "Asia/Kolkata")
	col := schema.Column{Name: "ds", Type: schema.Type{Kind: schema.KindArray, Elem: &schema.Type{Kind: schema.KindDate}}}
	in := []time.Time{time.Date(2026, 1, 1, 0, 0, 0, 0, loc), time.Date(2026, 9, 7, 0, 0, 0, 0, loc)}
	got, ok := roundTrip(t, col, in).([]any)
	if !ok || len(got) != 2 {
		t.Fatalf("decoded %#v, want two dates", got)
	}
	for i, want := range []string{"2026-01-01", "2026-09-07"} {
		if s := got[i].(time.Time).Format("2006-01-02"); s != want {
			t.Errorf("element %d = %s, want %s", i, s, want)
		}
	}
}

func TestDateTimeKeepsExactInstant(t *testing.T) {
	loc := mustZone(t, "Asia/Kolkata")
	col := schema.Column{Name: "ts", Type: schema.Type{Kind: schema.KindDateTime}}
	in := time.Date(2026, 1, 1, 0, 0, 0, 0, loc) // 2025-12-31T18:30:00Z
	got := roundTrip(t, col, in).(time.Time)
	if !got.Equal(in) {
		t.Errorf("datetime round-tripped to %s, want the same instant as %s", got.Format(time.RFC3339), in.Format(time.RFC3339))
	}
}

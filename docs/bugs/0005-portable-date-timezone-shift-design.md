# 0005 — Portable `Date` values shift by a day on UTC+ servers (design)

See the [research note](0005-portable-date-timezone-shift-research.md).
**Status: approved 2026-11-28 and implemented in v0.5.1.** Compatibility option 1, document only, was taken.

## Fix

Encode a `date` as its *calendar date*, not as an instant. The encoder
keeps the current wire format (8-byte Unix nanoseconds), but for
`KindDate` it first normalizes the value to midnight UTC of the
calendar date *as seen in the value's own timezone*:

```go
// toDateUnixNano encodes a date-only value: the calendar date in t's own
// location, stored as midnight UTC of that date.
func toDateUnixNano(v any) (int64, error) {
    t, ok := v.(time.Time)
    if !ok {
        return 0, fmt.Errorf("expected time.Time, got %T", v)
    }
    y, m, d := t.Date() // in t's location: 2026-01-01 for 00:00 +05:30
    return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).UnixNano(), nil
}
```

In `encodeValue`, `KindDate` gets its own case using `toDateUnixNano`.
`KindDateTime` keeps `toUnixNano`. Decoding doesn't change: it already
returns UTC, and every value is now at UTC midnight. The array element
path inherits the change through `encodeValue`.

**Why this is enough:** with this rule the stored value no longer
depends on the timezone the source driver used. Postgres already
returns UTC midnight, so its files are byte-for-byte unchanged. Load
paths (`chGoValue`, `pgGoValue`) receive a UTC-midnight `time.Time`.
ClickHouse's `batch.Append` for a `Date` column and pgx for `date` both
take the calendar date from such a value. This needs checking against a
non-UTC server, because the bug itself was invisible on a UTC one.

**Compatibility:** files written *before* the fix from an affected
server stay shifted, and the reader can't tell them apart from good
files. Options:

1. Do nothing for old files, and document the problem in the release
   notes. **(Proposed)**
2. Add a format version byte first (Exercise 6-1 in the book), so later
   fixes like this one can be detected. This is worth doing anyway, but
   it's a separate change.

Considered and rejected: converting on load, by guessing the source
timezone. The file doesn't record it.

## Tests

- `portable` unit tests:
  - a `time.Time` of `2026-01-01 00:00` in `Asia/Kolkata`,
    `America/New_York` and UTC each round-trips to `2026-01-01`
  - a `date` array does the same
  - a `datetime` value keeps its exact instant, so there's no change
    there
- **Integration** (manual, against a ClickHouse server set to
  `Asia/Kolkata`): portable round trips to ClickHouse and to Postgres.
  Compare `min`, `max` and a checksum of the date column with the
  source, not just row counts. Repeat with a server set to UTC to show
  nothing changed there.
- Add date checks to the integration harness proposed in the book's
  Chapter 8, so a shift like this can't hide behind matching counts
  again.

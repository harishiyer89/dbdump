# 0005 — Portable `Date` values shift by a day on UTC+ servers (research)

## Symptom

A ClickHouse table with a `Date` column, dumped with
`--format=portable` from a server whose timezone is ahead of UTC (here
`Asia/Kolkata`, UTC+5:30), restores with every date one day early:

```
source  (ClickHouse):         min(order_date) 2026-01-01   max 2026-09-07
portable -> ClickHouse:       min(order_date) 2025-12-31   max 2026-09-06
portable -> Postgres:         min(order_date) 2025-12-31   max 2026-09-06
```

Row counts and every non-date column are correct, so a check that only
compares counts and sums passes. The shift is the same whatever the
client's timezone (`TZ=UTC dbdr ...` gives the same result), and it
happens even for a ClickHouse to ClickHouse portable round trip.

Found on 2026-11-28 while checking the fix for
[0001](0001-date-sort-key-ranges-research.md).

## Root cause

clickhouse-go returns a `Date` as a `time.Time` at **midnight in the
server's timezone**, here `2026-01-01 00:00 +05:30`. The portable
encoder treats `date` exactly like `datetime` and stores the instant:

- `encodeValue` (`internal/portable/portable.go:335`) handles
  `KindDate` and `KindDateTime` in the same case.
- `toUnixNano` (`internal/portable/convert.go:90`) returns
  `t.UnixNano()`. For the value above, that is `2025-12-31 18:30 UTC`.
- `unixNanoToTime` (`convert.go:97`) decodes in UTC, so the calendar
  date read back is `2025-12-31`.

A date has no time of day and no timezone. Storing it as an instant ties
it to whichever timezone the source driver happened to use.

## Affected

- **ClickHouse sources** whose server timezone is ahead of UTC (all of
  Europe east of the UK in winter, Africa, Asia, Oceania), for `Date`
  and `Date32` columns and arrays of them, in `--format=portable`, into
  any destination. Servers at UTC or west of it aren't affected: their
  midnight is the same day, or later, in UTC.
- **Not affected**: Postgres sources (pgx returns `date` as UTC
  midnight), `datetime` columns (instants are correct), and the `sql`
  and `native` formats.
- Existing `.dbdata` files written from an affected server already hold
  the shifted instant. The original dates can be recovered only by
  someone who knows the source server's timezone.

## Severity

**High.** It silently corrupts data: every date is wrong, nothing
reports an error, and the usual checks (row counts, numeric sums) don't
notice.

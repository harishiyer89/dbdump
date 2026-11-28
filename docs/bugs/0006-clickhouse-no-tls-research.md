# 0006 — ClickHouse connections are never encrypted (research)

## Symptom

Every byte `dbdr` exchanges with ClickHouse crosses the network in
plain text. That includes the password, the schema, and every row.
There is no flag to turn on TLS.

## Root cause

- **Native TCP** (introspection, the SQL and portable paths, schema
  restores): `Connect` builds `ch.Options` (`internal/dumper/clickhouse/clickhouse.go:40`)
  with no `TLS` field. clickhouse-go only uses TLS when that field is
  set, so the connection is always plain.
- **HTTP** (native data, both directions): requests are built as
  `http://host:port/...` (`native.go:377`, `native.go:401`) and
  authenticated with `req.SetBasicAuth(cfg.Username, cfg.Password)`
  (`native.go:383`, `native.go:407`). HTTP Basic auth is base64, not
  encryption, so **the password is readable on the network in every
  native data request.** A large table sends one request per range, so
  up to 256 of them.

## Affected

Every ClickHouse run: dumps in every format, restores, and
`list-databases`. Native data is the worst case, because it repeats the
credential on every request.

## Severity

**High.** Credentials and data are exposed to anyone who can observe
the network path. This conflicts directly with FedRAMP SC-8
(transmission confidentiality and integrity) and SC-8(1)
(cryptographic protection), and with SOC 2 CC6.7 (data in transit).
Until it is fixed, the only protection is the network around `dbdr`,
as documented in Volume II, Chapter 3.

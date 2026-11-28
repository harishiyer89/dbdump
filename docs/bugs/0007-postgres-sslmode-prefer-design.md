# 0007 — Postgres TLS silently falls back and is never verified (design)

See the [research note](0007-postgres-sslmode-prefer-research.md).
**Status: proposed, awaiting approval. Not implemented.**

## Fix

Use the shared `--tls`, `--tls-ca` and `--tls-server-name` flags from
[0006's design](0006-clickhouse-no-tls-design.md), mapped onto pgx's
connection settings:

| `--tls` | Postgres `sslmode` | Notes |
|---|---|---|
| `verify-full` (default) | `verify-full` | `--tls-ca` becomes `sslrootcert`; the system trust store is used otherwise |
| `require` | `require` | encrypts, doesn't verify |
| `disable` | `disable` | plain text, with a warning on standard error |

`prefer` and `allow` aren't offered, because they are the silent
fallback this issue is about. The connection is built with
`pgx.ParseConfig` and its `TLSConfig` is set directly, rather than by
appending more parameters to the URL string, which removes the
hand-built URL as well.

The Postgres port doesn't change with TLS (it's 5432 either way). A
server without TLS now fails with a clear error from the driver instead
of quietly connecting in plain text. That is the intended behaviour,
and the release notes must say so.

## Tests

- A unit test of the connection-config builder: each `--tls` value
  gives the expected `sslmode` behaviour (`TLSConfig` nil for
  `disable`, `InsecureSkipVerify` for `require`, a verifying config with
  the CA for `verify-full`), and no fallback configurations are set.
- **Integration** (manual): a Postgres server with `ssl = on` and a
  self-signed CA. `verify-full` with `--tls-ca` works; without it, it
  fails with a certificate error. A server with `ssl = off` fails under
  the default and works only with `--tls=disable`, printing the
  warning.

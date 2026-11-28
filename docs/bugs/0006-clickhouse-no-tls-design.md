# 0006 — ClickHouse connections are never encrypted (design)

See the [research note](0006-clickhouse-no-tls-research.md). The same
flags fix [0007](0007-postgres-sslmode-prefer-design.md) for Postgres.
**Status: proposed, awaiting approval. Not implemented.**

## Fix

One set of flags, the same for every command (dump, `restore`,
`list-databases`) and every engine:

| Flag | Values | Default |
|---|---|---|
| `--tls` | `verify-full` (encrypt, check the certificate chain and the host name), `require` (encrypt, but don't check the certificate), `disable` (plain text) | **`verify-full`** |
| `--tls-ca` | path to a PEM bundle of trusted CAs | the system trust store |
| `--tls-server-name` | the name to check the certificate against, when it differs from `--hostname` (tunnels) | `--hostname` |

The default is chosen to be secure. Plain text has to be asked for with
`--tls=disable`, and when it is, `dbdr` prints a warning on standard
error. This is a breaking change for anyone running against a
ClickHouse server without TLS today. It belongs in the release notes,
and it is the reason for a minor version bump at least.

For ClickHouse:

- **Native TCP:** set `ch.Options.TLS` to a `*tls.Config` built from the
  flags. `InsecureSkipVerify` is set only for `require`.
- **HTTP:** use `https://` and a `http.Client` whose `Transport` uses
  the same `tls.Config`. Basic auth then travels inside TLS.
- **Default ports follow TLS:** 9440 for native and 8443 for HTTPS when
  TLS is on; 9000 and 8123 with `--tls=disable`. An explicit `-pn` or
  `--http-port` always wins. `config.DefaultPort` gains a TLS
  parameter.

Considered and rejected: defaulting to `require`. It encrypts, but a
connection that doesn't check the certificate can be intercepted by
anyone in the path, which fails SC-8 just as well. Also rejected:
keeping plain text as the default with an opt-in flag, because the
safe behaviour must not depend on remembering a flag.

## Tests

- `config` tests: flag parsing, defaults, invalid values, and the
  default port changing with `--tls`.
- A unit test of the `tls.Config` builder: `verify-full` checks
  certificates, `require` sets `InsecureSkipVerify`, `--tls-ca` loads
  the bundle, and an unreadable CA file is an error.
- `native.go`: requests use `https` when TLS is on, tested with an
  `httptest.NewTLSServer` that checks the scheme and the Basic auth.
  This one needs no ClickHouse.
- **Integration** (manual, against a ClickHouse server with a
  self-signed CA): `verify-full` with `--tls-ca` works; `verify-full`
  without it fails with a certificate error; `require` works;
  `disable` against a TLS-only port fails. A packet capture
  (`tcpdump -A port 8443`) shows no readable `Authorization` header.

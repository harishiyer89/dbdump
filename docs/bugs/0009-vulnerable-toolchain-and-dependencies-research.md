# 0009 — Released binaries are built with an unsupported Go and outdated dependencies with known vulnerabilities (research)

## Symptom

```
$ go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 -mode=binary dbdr_v0.9.1_darwin_arm64
...
55 vulnerabilities found in code the binary calls
```

`dbdr v0.9.1`, the current release, was scanned on 2026-12-03 with
`govulncheck` v1.10.0. In binary mode, it found **55 known
vulnerabilities in functions the binary calls**:

| Module | Version shipped | Findings | Fixed in |
|---|---|---|---|
| Go standard library | go1.25.3 | 48 | go1.26.11 / go1.27.4 |
| `github.com/klauspost/compress` | v1.18.6 | 2 | v1.20.2 |
| `golang.org/x/text` | v0.29.0 | 2 | v0.41.0 |
| `github.com/andybalholm/brotli` | v1.2.1 | 1 | v1.2.7 |
| `go.opentelemetry.io/otel` | v1.44.0 | 1 | v1.47.0 |
| `go.opentelemetry.io/otel/trace` | v1.44.0 | 1 | v1.47.0 |

The source-mode scan, which traces calls from dbdr's own code with a
local go1.27.2, finds 6 reachable vulnerabilities. Examples:
`GO-2026-5970` (an infinite loop in `x/text/unicode/norm`, reached
through `pgx.ConnectConfig` from `internal/dumper/postgres/postgres.go:95`)
and `GO-2026-6865` (a panic in `klauspost/compress/huff0`, reached from
`internal/dumper/clickhouse/xportable.go:642`).

## Root cause

There are two causes, and they add up.

**1. The release toolchain is pinned, by accident, to an unsupported
Go.** `go.mod:3` says `go 1.25.3` and has no `toolchain` line. Both
workflows set up Go with `go-version-file: go.mod`
(`.github/workflows/ci.yml`, `.github/workflows/release.yml`), and
`actions/setup-go` installs exactly that version. The v0.9.1 release
log shows `Setup go version spec 1.25.3`, and
`go version -m dbdr_v0.9.1_darwin_arm64` reports `go1.25.3`. Go supports
only its two newest major releases, which are go1.27.4 and go1.26.11
today, so go1.25 no longer gets security fixes. The `go` line in
`go.mod` is meant to state the *minimum* language version. Here it also
picks the release compiler, which nobody intended.

**2. Dependencies are never updated.** `go.mod` pins
`klauspost/compress` v1.18.6, `x/text` v0.29.0 and the others (most of
them indirect, through `clickhouse-go` and `pgx`). The repo had no
Dependabot or other update mechanism, and no vulnerability scan in CI,
so nothing flagged them.

## What is affected

- **Every released binary**: v0.8.1 and v0.9.1 on GitHub, and every
  binary built locally with `scripts/build.sh` on a machine whose Go is
  older than go1.27.4.
- **`go install github.com/littlebitlabs/dbdr/cmd/dbdr@latest`** uses
  whichever Go the user has, so the standard-library half depends on
  them. The dependency half (compress, x/text, brotli, otel) affects
  them whatever Go they use.
- **The findings that matter most for dbdr**:
  - **TLS and certificate handling** (`crypto/tls`: GO-2026-4337, -4340,
    -4870, -5856, -6090, -6607; `crypto/x509`: GO-2025-4155, -4175,
    GO-2026-4946, -4947, -5037, -6809). Since v0.6.1, dbdr encrypts and
    verifies every connection by default, so a hostile or compromised
    server, or anyone in the network path, reaches this code. GO-2026-6809
    (trusting compromised intermediate certificates) directly weakens
    `--tls=verify-full`.
  - **Decompression of server-supplied data** (`klauspost/compress`
    GO-2026-6865, GO-2026-5841; `brotli` GO-2026-6888;
    `archive/zip` GO-2026-4342). These are reached when reading
    ClickHouse responses and restoring native zips. A malicious server
    or a crafted dump file can crash dbdr or exhaust its memory.
  - **Text normalisation** (`x/text` GO-2026-5970, GO-2026-6629). These
    are reached while connecting to Postgres. They can cause a hang or a
    panic.
- **Findings that barely apply.** Many standard-library findings are in
  server-side or unrelated code paths (`html/template`, `net/mail`,
  HTTP/2 *server* handling). The binary links them, but dbdr runs no
  server and renders no templates. They count as exposure for
  compliance scanning, but dbdr can't realistically be attacked through
  them.

## Severity

**High.** dbdr is a client that connects to database servers and reads
dump files. The reachable findings above let a malicious or compromised
server, a network attacker, or a crafted dump file crash dbdr, exhaust
its memory, or, in GO-2026-6809's case, get a certificate accepted that
should be refused. None of them gives remote code execution.

The bigger problem is compliance. SOC 2 CC7.1 (vulnerability
management) and FedRAMP RA-5 (vulnerability scanning) and SI-2 (flaw
remediation) expect known vulnerabilities to be found and fixed on a
schedule, and expect components to be supported versions. FedRAMP
SA-22 covers unsupported system components. Any scanner run against
the published binaries reports all 55 findings, and an unsupported Go
release fails SA-22 outright.

## How it was found

On 2026-12-03, while adding `govulncheck` as a CI job during
open-source maintenance setup. The binary scan used the published
`dbdr_v0.9.1_darwin_arm64`, whose provenance was verified with
`gh attestation verify` beforehand.

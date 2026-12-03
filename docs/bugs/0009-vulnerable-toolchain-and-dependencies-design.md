# 0009 — Released binaries are built with an unsupported Go and outdated dependencies with known vulnerabilities (design)

See [the research note](0009-vulnerable-toolchain-and-dependencies-research.md)
for the root cause and evidence.

## Goal

A release is never built with an unsupported Go, and never ships a
known vulnerability that `govulncheck` can see. New advisories surface
within a week, even if nobody pushes code.

## The fix

### 1. Pick the release toolchain on purpose

In `go.mod`, keep the `go` line as the minimum language version, and
add a `toolchain` line that names the compiler for builds and releases:

```
go 1.25.3
toolchain go1.27.4
```

`actions/setup-go` with `go-version-file: go.mod` installs the
`toolchain` version when there is one. Both workflows already read
`go.mod`, so they need no change. The `go` line stays where it is, so
`go install` still works for users whose Go is older. A user's own Go
then decides their standard-library exposure, which the README will
say (see 5).

*Alternative considered:* raise the `go` line to `1.27.4`. It forces
every user to that version too, but a user with go1.26.11 gets nothing
from that. Rejected.

### 2. Update the dependencies

```
go get github.com/klauspost/compress@latest golang.org/x/text@latest \
       github.com/andybalholm/brotli@latest go.opentelemetry.io/otel@latest \
       go.opentelemetry.io/otel/trace@latest
go get -u github.com/ClickHouse/clickhouse-go/v2 github.com/jackc/pgx/v5
go mod tidy
```

The direct dependencies (`clickhouse-go`, `pgx`) are updated as well,
so they don't pull the indirect ones back down. The upgrade only has to
reach the "fixed in" versions in the research table. Going to the
latest of each is simpler and lets Dependabot (see 4) start from a
clean slate.

### 3. Scan in CI, and before every release

- **`ci.yml`**: a new `govulncheck` job runs
  `go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...` in source
  mode, with the same toolchain as the build. It fails on any finding
  that dbdr's code calls, which is govulncheck's default exit status.
- **`ci.yml`**: a weekly `schedule:` trigger (Mondays 06:00 UTC), so a
  new advisory against an unchanged `main` turns CI red within a week.
- **`release.yml`**: after the build, a binary-mode scan of the linux
  amd64 binary. A release fails if the binary that would ship has a
  finding, even when the source scan passed. That catches toolchain
  findings the source scan can't see.
- **Ruleset**: add `govulncheck` to the `main` ruleset's required
  checks (`.github/rulesets/main.json`), once the job exists and passes.

### 4. Keep dependencies current

`.github/dependabot.yml` (added in the same change as this note) opens
weekly PRs against `dev` for Go modules and for the SHA-pinned actions.
Dependabot doesn't update the `toolchain` line, so MAINTAINING.md adds
a monthly check: compare `toolchain` in `go.mod` with
`https://go.dev/dl/?mode=json`.

### 5. Releases and documentation

- Release the fix as **v0.10.1** (a minor bump: it changes dependencies
  and CI).
- In the release notes for v0.8.1 and v0.9.1, add one line pointing to
  v0.10.1 as the fixed release. Both stay published, so their
  attestations stay verifiable.
- README "Install" note: prefer release binaries. `go install` builds
  with the user's own Go, which has to be a supported release.

## How it is tested

**Automated**
1. `govulncheck ./...` (source mode) reports no called vulnerabilities,
   locally and in the new CI job.
2. A binary-mode `govulncheck` of a `scripts/build.sh` binary reports no
   called vulnerabilities. The release workflow runs this, and the dry
   run proves it before a tag is pushed.
3. `go vet ./...`, `go test -race ./...` and all 7 integration
   round trips (`make it`) pass after the upgrade. These guard against
   behaviour changes in `clickhouse-go` and `pgx`, which carry every
   byte dbdr moves. The TLS unit tests in both backends cover the
   connection code that the `crypto/tls` and `x509` fixes touch.
4. The CI log for the change shows `Setup go version spec 1.27.4`,
   which proves the `toolchain` line is honoured.

**By a person**
5. Run the release workflow as a dry run on `dev`, download the
   artifact, and check that `go version -m dbdr_*_linux_amd64` reports
   go1.27.4.
6. After tagging v0.10.1, run `gh attestation verify` on every asset,
   and run `govulncheck -mode=binary` on one downloaded binary.

**Can't be tested automatically**
- Whether `actions/setup-go` keeps honouring `toolchain`. Step 4 checks
  it every run, but only by reading the log. The binary-mode scan in the
  release would also catch a regression, because an old compiler brings
  its standard-library findings back.
- The weekly schedule only proves itself the first time it fires.

## Risk

- **Dependency upgrades can change behaviour.** `clickhouse-go` and
  `pgx` jump several minor versions. The integration harness covers
  every dump and restore path in both engines, so this is the main
  guard. Anything it doesn't cover (MySQL is a stub) isn't exposed.
- **A new advisory with no fix yet** would block releases. The way out
  is govulncheck's documented exclusion (a reviewed `-show` / ignore
  list), recorded as its own `docs/bugs` entry. Never disable the job.

## Implementation note

Step 1 said the `go` line would stay at 1.25.3. It couldn't:
`go.opentelemetry.io/otel` v1.47.0, the "fixed in" version, requires
go 1.26.0, and so do `clickhouse-go/v2` v2.52.0 and the current
`golang.org/x/*` modules. `go mod tidy` raised the line to `go 1.26.0`.
Go 1.25 is no longer supported, so this keeps to the goal: `go install`
now needs Go 1.26 or newer, which is what the README already asks for.

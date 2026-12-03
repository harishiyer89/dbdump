# Security policy

## Supported versions

Only the latest release gets security fixes. Upgrade to it before
reporting a problem if you can.

| Version | Supported |
|---|---|
| latest release | yes |
| anything older | no |

## Reporting a vulnerability

**Please don't open a public issue.** Report it privately through
GitHub: [**Report a vulnerability**](https://github.com/littlebitlabs/dbdr/security/advisories/new)
(Security tab → Advisories → Report a vulnerability).

Include the `dbdr --version` output, the engine and server version, and
the steps or input that trigger the problem. Leave out real credentials
and real data.

What to expect:

- An acknowledgement within **3 business days**.
- An assessment, and a plan or a reason it's not a vulnerability,
  within **10 business days**.
- A fix released, and a GitHub Security Advisory published crediting you
  (unless you'd rather not be named), once the fix is out. We aim for
  30 days from the report for high and critical issues.

## What counts

In scope: anything that lets a database server, a network attacker or a
crafted dump file make `dbdr` disclose credentials or data, write outside
its output, run code, or skip TLS verification it was asked to do, and
any way `dbdr` leaves dump files more readable than it should.

Known vulnerabilities in dependencies or the Go toolchain are tracked in
[`docs/bugs/`](docs/bugs/README.md) and found by `govulncheck`. You
don't need to report those privately.

## Verifying releases

Every release asset has signed build provenance. Check a download with:

```sh
gh attestation verify dbdr_<version>_<os>_<arch>.tar.gz --repo littlebitlabs/dbdr
```

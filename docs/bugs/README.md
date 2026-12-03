# Bug records

Each bug gets two documents, reviewed separately: a **research** note
(the root cause, evidence from the code, what is affected, and how
severe it is) and a **design** note (the proposed fix and how it is
tested). Each bug also has a GitHub issue.

| # | Issue | Bug | Status | Research | Design |
|---|---|---|---|---|---|
| 1 | [#1](https://github.com/littlebitlabs/dbdr/issues/1) | Chunked native and portable dumps fail on a `Date`-leading sort key, and a failed dump leaves artifacts that look complete | fixed | [research](0001-date-sort-key-ranges-research.md) | [design](0001-date-sort-key-ranges-design.md) |
| 2 | [#2](https://github.com/littlebitlabs/dbdr/issues/2) | The portable schema records ClickHouse sort-key columns in column order, not key order | fixed | [research](0002-portable-orderkey-order-research.md) | [design](0002-portable-orderkey-order-design.md) |
| 3 | [#3](https://github.com/littlebitlabs/dbdr/issues/3) | `restore -db=<new database>` fails before the database can be created | fixed | [research](0003-restore-db-new-database-research.md) | [design](0003-restore-db-new-database-design.md) |
| 4 | [#4](https://github.com/littlebitlabs/dbdr/issues/4) | `restore` defaults to port 9000 for every engine | fixed | [research](0004-restore-default-port-research.md) | [design](0004-restore-default-port-design.md) |
| 5 | [#5](https://github.com/littlebitlabs/dbdr/issues/5) | Portable `Date` values shift back one day when the ClickHouse server's timezone is ahead of UTC | fixed | [research](0005-portable-date-timezone-shift-research.md) | [design](0005-portable-date-timezone-shift-design.md) |
| 6 | [#6](https://github.com/littlebitlabs/dbdr/issues/6) | Security: ClickHouse connections are never encrypted; native data sends the password in plain text | fixed | [research](0006-clickhouse-no-tls-research.md) | [design](0006-clickhouse-no-tls-design.md) |
| 7 | [#7](https://github.com/littlebitlabs/dbdr/issues/7) | Security: Postgres TLS silently falls back to plain text and never verifies the certificate | fixed | [research](0007-postgres-sslmode-prefer-research.md) | [design](0007-postgres-sslmode-prefer-design.md) |
| 8 | [#8](https://github.com/littlebitlabs/dbdr/issues/8) | Security: dump files are created readable by every local user (0644) | fixed | [research](0008-dump-files-world-readable-research.md) | [design](0008-dump-files-world-readable-design.md) |
| 9 | not filed yet | Security: releases are built with an unsupported Go (1.25.3) and outdated dependencies; 55 known vulnerabilities in the shipped binary | open, design awaiting approval | [research](0009-vulnerable-toolchain-and-dependencies-research.md) | [design](0009-vulnerable-toolchain-and-dependencies-design.md) |

Bugs 1 to 4 were found on 2026-11-27, while every transcript in the
`book/` was checked against real ClickHouse 26.6 and Postgres 16
servers loaded with `book/volume-1-inside-dbdr/shop-database.sql`. Bug
5 was found on 2026-11-28, while checking the fix for bug 1. Bugs 6
to 8 were found the same day, while writing Volume II of the book. Bug
9 was found on 2026-12-03, while adding a `govulncheck` job to CI.

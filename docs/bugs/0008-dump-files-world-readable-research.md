# 0008 — Dump files are created readable by every local user (research)

## Symptom

```
$ dbdr -db=shop -un=dumper --only=schema -o=s.sql
$ ls -l s.sql
-rw-r--r--  s.sql
```

Under the common umask `022`, every artifact `dbdr` writes is mode
`0644`, so any user on the machine can read a full copy of the
database.

## Root cause

All artifacts are created with `os.Create`, which uses mode `0666`
before the umask is applied: `internal/compress/compress.go:31,39,63`
(SQL, portable and gzip/zip output) and `native.go:64` (ClickHouse) and
`postgres/native.go:89` (Postgres), for the native archives. Nothing
narrows the mode for files that hold database contents.

## Affected

Every output file, in every format, on every platform with Unix
permissions. Running with `umask 077` works around it. Volume II,
Chapter 3 documents that, and its backup script sets it. But the
default is unsafe for anyone who doesn't know to do it.

## Severity

**Medium.** It needs local access to exploit. But a dump holds every
row of the database, without the database's own access controls, on
any shared or multi-user host. This is the kind of thing SOC 2 CC6.1
(logical access) and FedRAMP AC-3 (access enforcement) and SC-28
(protection at rest) expect to be closed by default.

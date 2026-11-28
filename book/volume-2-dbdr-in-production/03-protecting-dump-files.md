# Chapter 3 — Protecting Dump Files

A dump file holds the same data as the database, without the database's
access controls. Anyone who can read the file can read every row. This
chapter is about protecting that data in the two places it is exposed:
on disk, and on the network between `dbdr` and the server.

Where it helps, the controls are tied to SOC 2 and FedRAMP (NIST
800-53). Those are the references to use when a policy decision needs a
defensible basis. `dbdr` alone doesn't make anything compliant. The
point is to show which controls the *operator* must provide, because
the tool doesn't provide them.

## What dbdr does and doesn't do

| Concern | What dbdr does | What you must do |
|---|---|---|
| Password on the command line | never accepted; read from `DBDR_PASSWORD`, a prompt, or stdin | supply it from a secret store |
| File permissions | creates files with the default mode, `0666` minus your umask, so **`0644`, readable by every local user**, under the common umask `022` | run with `umask 077` |
| Encryption at rest | **none**; `--compress` doesn't encrypt | encrypt the files or the volume |
| Encryption in transit, ClickHouse | **none**; native TCP has no TLS option, and native data goes over plain `http://` with the password in an HTTP Basic auth header | run over a private network or an SSH tunnel |
| Encryption in transit, Postgres | `sslmode=prefer`: uses TLS if the server offers it, otherwise **silently falls back** to plain text, and never checks the certificate | require TLS on the server, or tunnel |
| A failed dump | removes everything it created | check the exit status |
| `DROP` statements | never, unless `--add-drop-statement` | leave it off |

The in-transit rows are the serious ones. FedRAMP SC-8 (transmission
confidentiality) and SOC 2 CC6.7 both expect data and credentials to be
protected in transit. As shipped, `dbdr` doesn't do that for ClickHouse
at all, and for Postgres it only does it when the server insists.
Until the tool supports TLS, the protection has to come from the
network. All three gaps (no TLS for ClickHouse, the Postgres fallback,
and world-readable files) are filed as issues #6, #7 and #8, with
designed fixes in `docs/bugs/`. Check the release notes of your
version.

## At rest

**Owner-only files.** Set the umask before `dbdr` runs:

```
$ dbdr -db=shop -un=dumper --only=schema -o=s.sql
$ ls -l s.sql
-rw-r--r--  s.sql                 # umask 022: readable by everyone on the box
$ (umask 077; dbdr -db=shop -un=dumper --only=schema -o=private.sql)
$ ls -l private.sql
-rw-------  private.sql           # umask 077: owner only
```

The backup script in [Chapter 7](07-running-unattended.md) sets
`umask 077` on its first line.

**Encryption.** `dbdr` writes plain files. Encrypt them once they are
complete. With `age`, using a public key so the backup host can't
decrypt what it wrote:

```bash
age -r "$BACKUP_RECIPIENT" -o data.zip.age data.zip && rm data.zip
```

or put the backup directory on an encrypted volume. Keep the decryption
key away from the machine that runs the backups (SC-28, CC6.1).

**Integrity.** Write a checksum manifest as each backup finishes and
check it before restoring:

```bash
shasum -a 256 schema.sql data.zip > SHA256SUMS
shasum -a 256 -c SHA256SUMS
```

A checksum proves the file hasn't changed since the backup. It doesn't
prove the backup was right. That is what [Chapter 6](06-proving-a-restore.md)
is for.

**Retention and disposal.** Decide how long dumps are kept, delete them
when that time is up, and include every copy: the backup volume, the
laptop someone restored to, and the bucket someone uploaded to.
Production data in a forgotten dump file is a common finding in
audits.

**Keep dumps out of source control.** By default `dbdr` writes to the
current directory. The repository's own `.gitignore` excludes
`*.sql`, `*.gz` and `*.zip` for exactly this reason: real dump files
were once found sitting in a working copy, one `git add -A` away from a
commit.

## In transit

Until `dbdr` can use TLS itself, choose one of these:

1. **Run `dbdr` on the database host**, or on a host on the same
   private network segment, and move only the finished, encrypted
   files.
2. **Tunnel.** Forward the database's ports over SSH and point `dbdr`
   at `localhost`. For ClickHouse, forward both the native port and the
   HTTP port:

   ```bash
   ssh -N -L 9000:localhost:9000 -L 8123:localhost:8123 db-host &
   dbdr -db=shop -un=dumper -hn=localhost --only=data -fmt=native -o=data.zip
   ```

3. **Postgres: make the server refuse plain connections.** In
   `pg_hba.conf`, use `hostssl` lines, not `host` lines, for the
   dumping and restoring roles. `dbdr` then has no plain-text fallback
   to take. It still doesn't check the certificate, so this protects
   against eavesdropping, not against an attacker in the middle.

## Passwords

- Never put the password on a command line. `dbdr` can't accept one
  there anyway, but a wrapper script could still leak it, for example
  as `DBDR_PASSWORD=... dbdr` in a crontab, which other users can read.
- Read it from a file or a secret store at run time. Mount the secret
  in Kubernetes. On a plain host, keep a file with mode `0600` owned by
  the backup user.
- An environment variable is visible to the same user, and to root,
  through `/proc/<pid>/environ` on Linux. That's acceptable for a
  dedicated backup user, and another reason not to run backups as a
  shared account.
- Use different passwords for the dumping and restoring users
  ([Chapter 2](02-least-privilege.md)), and rotate them on the same
  schedule as your other service credentials.

## Exercises

**Exercise 3-1.** Run a native ClickHouse dump while capturing the
traffic with `tcpdump -A -i lo port 8123`. Find the `Authorization:`
header and decode it. Then repeat the dump through an SSH tunnel and
check that the capture shows nothing readable.

**Exercise 3-2.** Change a Postgres server's `pg_hba.conf` so the
`dumper` role can only connect with `hostssl`. Confirm that `dbdr`
still works, and that `psql "sslmode=disable"` is refused.

**Exercise 3-3.** Write the retention rule for your organization's
backups as one sentence, then as a `find` command. Which copies would
the command miss?

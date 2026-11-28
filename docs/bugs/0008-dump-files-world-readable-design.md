# 0008 — Dump files are created readable by every local user (design)

See the [research note](0008-dump-files-world-readable-research.md).
**Status: proposed, awaiting approval. Not implemented.**

## Fix

Create every artifact owner-only, whatever the umask:

```go
// CreatePrivate creates (or truncates) path with mode 0600.
func CreatePrivate(path string) (*os.File, error) {
    return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
}
```

in `internal/compress`, used in place of all five `os.Create` calls.

One subtlety: if the output file *already exists*, `O_TRUNC` keeps its
old mode. A file that was once world-readable would stay that way. So
`CreatePrivate` also calls `f.Chmod(0o600)` after opening. If that
fails, for example on a filesystem without permissions, it returns the
error rather than writing data into a file it couldn't protect.

The umask can still narrow `0600`, but never widen it. Nothing else
changes: users who want to share a dump grant access to it
deliberately, after it's written.

On Windows, `os.OpenFile`'s mode only controls the read-only bit, so
this is a no-op there. That is documented, not hidden.

## Tests

- `compress` tests, run with `syscall.Umask(0o022)` in place:
  - every compression mode (`none`, `gzip`, `zip`) creates a `0600` file
  - an existing `0644` file is truncated *and* becomes `0600`
  - a path in a directory that doesn't exist returns an error
- A test over the command (using the fake dumper in `cmd/dbdr`) that
  checks the mode of a finished SQL dump.
- **Integration** (manual): one dump in every format under `umask 022`;
  `ls -l` shows `-rw-------` for each file.

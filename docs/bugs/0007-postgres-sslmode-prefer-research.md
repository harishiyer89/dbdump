# 0007 — Postgres TLS silently falls back and is never verified (research)

## Symptom

The Postgres connection error from a wrong password shows the driver
trying TLS, being refused, and carrying on in plain text:

```
127.0.0.1:5432 (localhost): tls error: server refused TLS connection
127.0.0.1:5432 (localhost): failed SASL auth: FATAL: password authentication failed ...
```

Against a server that offers no TLS, every run goes in plain text, with
no warning. Against a server that does offer TLS, the certificate is
never checked.

## Root cause

The connection string is built with a fixed
`sslmode=prefer` (`internal/dumper/postgres/postgres.go:88`). In
libpq's terms, which pgx follows, `prefer` means: try TLS, fall back to
plain text if the server refuses, and don't verify the server's
certificate in either case. Nothing lets the user choose otherwise.

## Affected

Every Postgres run: dumps, restores, `list-databases`.

## Severity

**High.** The fallback means encryption depends entirely on how the
server happens to be configured. And because the certificate is never
checked, even an encrypted connection can be intercepted by an
attacker in the path. With the password authentication shown above
(SCRAM), the password itself isn't sent in the clear. But all data,
and the session, are exposed. This conflicts with FedRAMP SC-8 and
SC-8(1), and with SOC 2 CC6.7.

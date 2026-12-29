# Shell and scripts

`:sh` opens your shell on the connection pgterm already has, for the jobs a
script does better: the same check in every database, a dump, a loop.

## What the shell gets

| Variable | Value |
|---|---|
| `PGHOST` `PGPORT` | The server, or a local port on pgterm's SSH tunnel when the connection has one |
| `PGUSER` `PGDATABASE` | The session's user and database |
| `PGPASSFILE` | A private file (`0600`) with the session's password, removed when the shell exits |
| `PGSSLMODE` | The connection's `sslmode`, when it names one |
| `PGOPTIONS` | `-c default_transaction_read_only=on` while the session is READ |

So `psql`, `pg_dump` and any script that uses them connect with nothing to
type and no tunnel to set up. The password is never in the environment.

- **READ stays READ.** In a READ session every session the shell opens is
  read-only too: the server refuses a write. `:rw` first for a shell that
  writes; `psql` then commits each statement unless you `BEGIN`.
- `exit` returns to pgterm, which closes the tunnel's port and removes the
  password file.
- `:sh command` runs one command instead, and waits for `⏎` so you can read
  its output.

## Scripts

The shell starts in `~/.config/pgterm/scripts`. The first `:sh` makes it
(private) with one template:

```sh
./every-database.sh 'runtime_%_42' check.sql
```

It lists the databases whose name matches the `LIKE` pattern, asks before
it starts, runs the SQL file in each with `psql -1 -v ON_ERROR_STOP=1` (the
whole file in one transaction: all of it kept, or none), and logs each
database as OK or ERROR to `every-database-<time>.log`. A failure does not
stop the run.

A check across databases (`select … from setting where name =
'support_hub';`) runs in READ. A change runs in WRITE; try it first on one
database, then the rest.

## Runbook or shell?

| Task | Use |
|---|---|
| One careful change to one database: stage, load a file, update, check, commit once | A [runbook](runbooks.md) |
| The same check or change in many databases | `:sh` and a script |
| A dump, an export, anything `psql` or `pg_dump` already does | `:sh` |

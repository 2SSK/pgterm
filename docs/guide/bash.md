# Shell and scripts

pgterm runs bash and `psql` on the connection it already has: the same
server, database, user and password, through the same SSH tunnel. Three
ways, from the lightest:

| You want | Use |
|---|---|
| A terminal: `psql` by hand, `nvim`, `pg_dump` with a prompt | `:sh`, full screen; `exit` returns |
| One command, its output kept in pgterm | `:sh command`, in the output pane |
| The same check or change in many databases | A script: `space s` |

## What a shell or script gets

| Variable | Value |
|---|---|
| `PGHOST` `PGPORT` | The server, or a local port on pgterm's SSH tunnel |
| `PGUSER` `PGDATABASE` | The session's user and database |
| `PGPASSFILE` | A private file (`0600`) with the password, removed when it ends |
| `PGSSLMODE` | The connection's `sslmode`, when it names one |
| `PGOPTIONS` | `-c default_transaction_read_only=on` while the session is READ, `=off` in WRITE (after any inherited options, so it wins) |
| `PGTERM_MODE` | `READ` or `WRITE` (scripts and `:sh command`) |
| `PGTERM_RESULT` | A file for the summary sheet (scripts and `:sh command`) |

The password is never in the environment.

## Scripts

`space s` lists `~/.config/pgterm/scripts`: scripts (`.sh`) and the SQL
they run (`.sql`). `:script fix-hub` makes a new one from a template:

| Template | Does |
|---|---|
| `every-database` | Runs `fix-hub.sql` in each database a `LIKE` pattern (or a list file) names; `mode=try` runs it and rolls back, `mode=apply` commits after you type `yes`; one summary row a database: OK, SKIPPED (nothing changed), ERROR |
| `dump` | `pg_dump -Fc` of each database into `dumps/<time>/`, before a risky change |
| `empty` | The variables above, and one `psql` line |

The settings are bash variables at the top of the script. Write the SQL in
its `.sql` tab, with completion, and try it on one database first.

- **`⏎` in a script tab saves and runs it.** `space w` saves and checks it
  with `bash -n`.
- **It runs in the output pane, not full screen**, on its own connections:
  pgterm stays usable (another tab, another query). One script at a time.
- **There is no terminal.** `psql` never pages or asks for a password. A
  script asks with `printf 'Type yes: '; read -r answer`; the hint says it
  waits, and `i` answers.
- **`tab` shows the summary**, a sheet with a row a database, which the
  script writes to `$PGTERM_RESULT` (tab-separated, a header first). It is
  an ordinary result: `y`, `Y`, `:copy`, `:export`. `o` jumps to a
  database's lines in the output.
- **`ctrl+c` stops it**: the templates finish reporting the database in
  progress (its transaction rolls back) and stop. Again within 3 s kills it.

## Safety

- **READ stays READ.** Every session a script opens in READ is read-only.
  `try` needs WRITE, because the statements must run, and keeps nothing.
- **WRITE asks first:** pgterm cannot roll back what a script's `psql`
  commits, and a run across databases is not atomic. Each database is: the
  template's `apply` runs the whole file in one transaction (`psql -1`).
- **READ is a guard against mistakes, not a lock.** A script that runs
  `BEGIN READ WRITE` opts out, as pgterm's own session could. A connection
  marked `read_only = true` refuses WRITE altogether.
- **Output stays in memory** (the last 10,000 lines) and is never written
  to disk by pgterm: it can hold values. The template's own log has the
  database, status, rows and time only.

## Runbook, script or shell?

| Task | Use |
|---|---|
| One careful change to one database: stage, load a file, update, check, commit once | A [runbook](runbooks.md) |
| The same check or change in many databases | A script |
| Anything interactive | `:sh` |

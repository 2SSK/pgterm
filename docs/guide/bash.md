# Bash tabs

A bash tab is a query tab whose text is bash. `psql` in it is already
connected to the session's server, so the same check or change in many
databases is a `for` loop:

```bash
for db in $(psql -XAt -c "select datname from pg_database
                         where datname like 'runtime_%_42' order by 1"); do
  echo "== $db"
  psql -X -d "$db" -c "select meta->>'hubUrl' from setting where name = 'support_hub'"
done
```

`:bash name` (or `space tb`) opens one, with a starter loop like this. `⏎`
runs it. Its output streams into the tab's output pane.

## What it gets

| Variable | Value |
|---|---|
| `PGHOST` `PGPORT` | The server, or a local port on pgterm's SSH tunnel |
| `PGUSER` `PGDATABASE` | The session's user and database |
| `PGPASSFILE` | A private file (`0600`) with the password, removed when the run ends |
| `PGSSLMODE` | The connection's `sslmode`, when it names one |
| `PGOPTIONS` | `-c default_transaction_read_only=on` in READ, `=off` in WRITE (after any inherited options, so it wins) |

So `psql`, `pg_dump` and anything built on libpq connect with nothing to
type, and `psql -d "$db"` changes only the database. The password is never
in the environment or the script.

## Running

- **`⏎` checks first** with `bash -n`: a syntax error runs nothing and
  names its line. bash runs a script one command at a time, so without the
  check a mistake on line 40 would come after lines 1 to 39 had run.
- **A selection runs alone**: select the line that lists the databases and
  press `⏎` to see them before the loop runs.
- **It runs without a terminal or stdin**: `psql` never pages and never asks
  for a password; a command that waits for input gets end-of-file.
- **pgterm stays usable**: the run has its own connections. Run SQL in
  another tab meanwhile. One run at a time; the database and connection
  cannot change until it ends.
- **`ctrl+c` stops it**: ctrl+c to its processes, and a second later they
  are killed. `psql` catches ctrl+c, so a plain loop would otherwise go on to
  the next database.
- **The output stays in memory** (the last 10,000 lines) until the next run
  or a query in the tab. To keep it, write `| tee run.log` in the script.

## READ and WRITE

In READ every `psql` is read-only. In WRITE (`space m`) every `psql`
commits, statement by statement, unless the script wraps its work in
`begin` … `commit` or runs a file with `psql -1 -f`. On a connection whose
`group` is `production`, a run in WRITE asks y/n first.

READ is a guard against mistakes, not a lock: a script that runs `BEGIN
READ WRITE` opts out. A connection marked `read_only = true` refuses WRITE
altogether.

## Saving

`:w name` saves the tab as `name.sh` beside the saved queries; `space fq`
lists both and opens it on any connection.

## Bash tab, runbook or shell?

| Task | Use |
|---|---|
| The same check or change in many databases | A bash tab |
| One careful change to one database: steps you inspect before one commit | A [runbook](runbooks.md) |
| Anything interactive: `psql` by hand, a pager, a prompt | `:sh` (your shell, full screen) |

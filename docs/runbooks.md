# pgterm: Runbooks

A multi-step change written as a file and run one step at a time, in one transaction.

A multi-step change, written down first and run by hand one step at a
time: stage a table, load a file, update, check, then commit or abort.

- **Nothing quite like it elsewhere.** psql runs a script in one
  transaction (`--single-transaction`) and can set a hidden savepoint per
  statement (`ON_ERROR_ROLLBACK`); DBeaver and DataGrip run scripts with an
  error policy (stop and roll back, stop and commit, ignore); notebooks run
  cells one at a time, each on its own; migration tools (Flyway, Liquibase,
  Bytebase) keep reviewed files and a record but run all or nothing.
  pgterm's runbook takes the stepping of a notebook, psql's savepoints and a
  migration tool's file and log.
- **The file is the plan** (`-- runbook:`, `-- database:`, optional
  `-- group:`, `-- step:` …; the format is below).
  It is validated whole before anything is sent: steps cannot hold
  `BEGIN`/`COMMIT`/`ROLLBACK`/`SAVEPOINT`/`RELEASE`, statements that cannot
  run in a transaction, or psql meta-commands; a `-- load:` file must exist.
  Its SHA-256 goes in the log, and a change on disk mid-run is refused.
- **Where it may run**: the session must be WRITE with no transaction open;
  `current_database()` must equal `-- database:`; and when the file names
  `-- group: production`, the connection's group must too, since a database
  name alone does not tell a local `app` from production's.
- **One transaction, a savepoint per step.** `BEGIN` at start; each step
  runs inside `SAVEPOINT s<n>`. A failing step is rolled back to its
  savepoint automatically (`ROLLBACK TO` + `RELEASE`), so it alone is
  undone and can be fixed and run again; `u` does the same to the last done
  step. `A` rolls back everything.
- **Commit is typed.** `C` works only when every step is done, lists each
  step's command tag and how long the transaction has been open, and needs
  the word `commit`. The commit intent is written to disk (fsync) before
  `COMMIT` is sent. A `COMMIT` the server answers with `ROLLBACK` is
  reported as nothing saved, never as committed. A connection lost before
  `C` is certain: `COMMIT` was never sent, the server rolled back, and it
  is logged `rolled_back`; only one lost while `COMMIT` is in flight is
  `unknown`, since it may or may not have landed.
- **Steps come only from the file**, so the log plus the file's hash
  is the record of what ran. **No `-- expect:` checks yet**: a check
  step's result is shown, and you read it before `C`. **`-- load:` is in**
  using the same streaming `CopyFrom` as `\copy … from`.
- **Nothing else runs meanwhile.** The transaction belongs to the session,
  so while a runbook is open only its keys work: no typing, no `:` line, no
  tab switching. Results can still be read (`ctrl+j`).
- **The log** is JSON Lines in `~/.local/state/pgterm/runbooks`, `0600`:
  step names, command tags, SQLSTATEs, timings, the hash. Never SQL text,
  values or error details.
- Tested live: a failed step rolled back alone, undo of a load, abort
  undoing a `CREATE TABLE`, commit, a `COMMIT` answered with `ROLLBACK`,
  a file changed mid-run, and a log holding no SQL or values.

- **Written in pgterm too.** A runbook opens in a tab linked to its file,
  as a saved query does (`ctrl+e` in the list); `space w`, `:w` and
  `ctrl+s` write the file back and then check it with the same parser a
  start uses, so the message says "3 steps, ready to run" or the line that
  would stop it. A broken file still saves: half-written is normal. A new
  one (`ctrl+n`, `:runbook name`) starts from a template that names the
  current database and never replaces a file. A runbook whose tab has
  unsaved changes does not start: the log's hash must name what is on
  disk. The link is kept with the tabs.

## The runbook file

```sql
-- runbook: Backfill product codes
-- database: app
-- group: production

-- step: create stage table
create temp table stage (sku text primary key, code text) on commit drop;

-- step: load codes.csv
-- load: codes.csv -> stage (csv, header)

-- step: apply update
update products p set code = s.code
  from stage s
 where p.sku = s.sku and p.code is distinct from s.code;

-- step: check no nulls left
select sku from products where code is null;
```

| Marker | Rule |
|---|---|
| `-- runbook: <name>` | Required, once, before the first step; the name in the list |
| `-- database: <name>` | Required, once, before the first step; must equal `current_database()` |
| `-- group: <name>` | Optional, once, before the first step; the connection's `group` must equal it |
| `-- step: <name>` | Starts a step that runs to the next step or the end of the file; names unique |
| `-- load: <file> -> <table> (options)` | Streams the file into the table with `COPY … FROM STDIN`; the path is relative to the runbook; options are COPY's (`csv`, `header`, `delimiter ';'`); a step holds either SQL or one load |

- Markers are full-line comments at column 0; anything else in a step is
  SQL, one or more statements. Before the first step only markers and
  comments are allowed.
- Temp tables should be `on commit drop`, or a second run in the same
  session fails with "already exists".

## The runbook log

One JSON Lines file per run; the commit intent is on disk before `COMMIT`
is sent.

```json
{"v":1,"at":"2026-12-06T11:14:14Z","event":"start","runbook":"Fix customer countries","file":"…/fix-countries.sql","sha256":"7f40…","connection":"local","database":"testdb","user":"ssk"}
{"v":1,"at":"2026-12-06T11:14:19Z","event":"step","n":1,"name":"stage the fixes","tag":"CREATE TABLE","ms":7}
{"v":1,"at":"2026-12-06T11:14:20Z","event":"step_error","n":2,"name":"load fixes.csv","ms":1,"sqlstate":"23505"}
{"v":1,"at":"2026-12-06T11:14:34Z","event":"undo","n":4,"name":"check"}
{"v":1,"at":"2026-12-06T11:15:40Z","event":"commit_intent","open_ms":86000}
{"v":1,"at":"2026-12-06T11:15:40Z","event":"end","result":"committed"}
```

`result` is `committed`, `rolled_back` (aborted, a refused commit, or the
connection lost before `COMMIT` was sent) or `unknown` (lost while `COMMIT`
was in flight); no `end` line also means unknown.

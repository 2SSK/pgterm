# Runbooks

A multi-step change, written down first and run one step at a time, in one
transaction: stage a table, load a file, update, check, then commit or
abort.

## A runbook file

Runbooks are `.sql` files in `~/.config/pgterm/runbooks`.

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
| `-- step: <name>` | Starts a step, which runs to the next step or the end of the file; names unique |
| `-- load: <file> -> <table> (options)` | Streams a file into a table with `COPY … FROM STDIN`; the path is relative to the runbook; options are COPY's; a step holds either SQL or one load |

- Markers are full-line comments at column 0; anything else in a step is
  SQL, one or more statements.
- Steps cannot hold `BEGIN`, `COMMIT`, `ROLLBACK`, savepoints, statements
  that cannot run in a transaction, or psql meta-commands. The whole file is
  checked before anything is sent.
- Make temp tables `on commit drop`, or a second run in the same session
  fails with "already exists".

## Writing one in pgterm

`space r` lists the runbooks. `ctrl+n` (or `:runbook name`) creates one from
a template that names the current database; `ctrl+e` opens one in a tab.
`space w` saves the file and checks it: the message says "3 steps, ready to
run", or which line would stop it.

## Running one

The session must be WRITE, with no transaction open, on the database the
file names (and the group, if it names one). `⏎` in the list starts it; the
steps replace the editor.

| Key | Does |
|---|---|
| `n` | Run the next step, inside its own savepoint. If it fails, it alone is rolled back and stays next; fix the data and run it again |
| `u` | Undo the last done step |
| `C` | Commit, once every step is done: lists each step's result, then asks you to type `commit` |
| `A` `q` | Abort: everything rolls back |
| `ctrl+j` | Look at the results |

Nothing else runs while a runbook is open: its transaction is the
session's.

- **An abort whose `ROLLBACK` fails** while the server still holds the
  transaction leaves the runbook open, and says so: press `A` again. It
  ends as rolled back only when no transaction is left.
- **If the log cannot be written** (a full disk, say), the run goes no
  further: `n` and `C` are refused, `u` and `A` still work. A step the log
  could not record is undone at once, so nothing that ran is missing from
  the log.

## The log

Every run writes a log to `~/.local/state/pgterm/runbooks` (`0600`): the
file's SHA-256, each step's name, command tag, SQLSTATE and timing, and the
result. Never SQL text, values or error details.

```json
{"v":1,"at":"2026-12-06T11:14:14Z","event":"start","runbook":"Fix customer countries","file":"…/fix-countries.sql","sha256":"7f40…","connection":"local","database":"testdb","user":"ssk"}
{"v":1,"at":"2026-12-06T11:14:19Z","event":"step","n":1,"name":"stage the fixes","tag":"CREATE TABLE","ms":7}
{"v":1,"at":"2026-12-06T11:14:20Z","event":"step_error","n":2,"name":"load fixes.csv","ms":1,"sqlstate":"23505"}
{"v":1,"at":"2026-12-06T11:15:40Z","event":"commit_intent","open_ms":86000}
{"v":1,"at":"2026-12-06T11:15:40Z","event":"end","result":"committed"}
```

`result` is `committed`, `rolled_back` (aborted, a refused commit, or the
connection lost before `COMMIT` was sent), or `unknown` (lost while
`COMMIT` was in flight). No `end` line also means unknown.

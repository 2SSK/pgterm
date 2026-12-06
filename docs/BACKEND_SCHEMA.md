# pgterm: Backend Schema

pgterm has no server and creates **no database objects**. This document defines its local files and the catalog data it reads. Config dir is `$XDG_CONFIG_HOME/pgterm` (fallback `~/.config/pgterm`); state dir is `$XDG_STATE_HOME/pgterm` (fallback `~/.local/state/pgterm`). Examples use placeholder hosts.

## 1. `config.toml`: settings and connections

One TOML file, pgcli-style: on first run pgterm writes it with every option at its default, commented out, so the file documents itself (`internal/config.Template`). Reading is strict: an unknown key, a wrong type or a bad value stops start-up and names the file and the key (or the line, for a syntax error).

```toml
[main]
theme = "tokyonight"          # or "terminal" (the terminal's 16 colours)
null_string = "NULL"          # never empty: NULL must not look like ''
default_connection = "local"  # used when pgterm is started without one

[editor]
relative_number = false
insert_escape = ""            # two keys typed within 1 s act as Esc, e.g. "jk"

[colors]                      # any theme role: "#rrggbb" or an ANSI number 0-255
keyword = "#bb9af7"

[connections.local]
url = "postgres://me@localhost:5432/app"

[connections.prod]
url = "postgres://app@db.internal:5432/app?sslmode=verify-full&sslrootcert=/etc/ssl/db-ca.pem"

group = "production"            # optional: a heading in the connections window
read_only = true                # optional: :rw and space w are refused

[connections.prod.ssh]          # optional tunnel through a bastion
host = "bastion.example.com"
port = 22                       # optional, 22
user = "me"
key = "~/.ssh/id_ed25519"       # optional: without it, the ssh-agent
```

- **No passwords in the file.** A `url` with a password is refused. pgterm takes the password from, in order: `PGPASSWORD` and `~/.pgpass` (libpq's rules, applied by pgx), then the system keyring (service `pgterm`, account = connection name; written by the connection form), then a prompt after the server rejects the password (SQLSTATE 28P01): on the terminal at start-up, in a password window when switching inside pgterm (with an option to save it to the keyring). A typed password is kept in memory for the session, so `\c` to another database on the server does not ask again.
- **`read_only = true`** refuses `:rw` and `space w` for that connection; the bar shows `READ ONLY`. It is a guardrail against accidents, like the read-only session itself: typed `SET`s can still change the session. Real protection is a database role without write grants.
- **SSL** is libpq's URL parameters: `sslmode`, `sslrootcert`, `sslcert`, `sslkey`. The form's SSL section edits them.
- **SSH tunnel** runs in process (`golang.org/x/crypto/ssh`): keys from the ssh-agent and `key` (a key with a passphrase must be in the agent); the bastion's host key must already be in `~/.ssh/known_hosts` — an unknown or changed key is refused, never accepted. Database host names are resolved by the bastion.
- `pgterm <name>` opens a named connection; `pgterm <url>` connects directly; no argument means `default_connection`, else the only connection.
- Options for later layers (`row_limit`, `group`) are added with the layer that makes them work, never before.

## 3. Files

| Path | Contents | Mode |
|---|---|---|
| `<config>/config.toml` | Settings and connections | `0600`, dir `0700` |
| `<config>/queries/*.sql` | Saved queries, plain SQL usable by psql; file name = slug of the query name | `0600`, dir `0700` |
| `<state>/tabs/<connection>.json` | Open tabs (name, SQL, linked saved query) per connection name, or per `user@host_port_db` for a URL | `0600`, dir `0700` |
| `<state>/history/<connection>.jsonl` | Every statement run: one JSON object per line (`time`, `db`, `sql`, `ms`, `rows` or `tag`, `error`), appended as each run ends; results are never stored. The newest `history_size` (default 10000) are kept: at start-up a file a fifth over is rewritten atomically with the newest. Renamed and deleted with its connection | `0600`, dir `0700` |
| Exports (`:export`, `\copy`) | Where you name them, relative to where pgterm started; `~/` is home. Written to a temporary file then renamed; never replace an existing file (`:export!` does) | `0600` |
| `<config>/runbooks/*.sql` | Runbooks | user-owned |
| `<state>/history` | Last 1,000 editor runs, JSON Lines; input starting with a space is not recorded | `0600` |
| `<state>/runbooks/<stem>-<YYYYMMDD-HHMMSS>.log` | Runbook log | `0600` |
| `<state>/debug.log` | Only with `-v` | `0600` |
| `<export_dir>/result-<YYYYMMDD-HHMMSS>.<md\|csv\|xlsx\|json>` | Exports; name clash adds `-2`, never overwrites | `0600` |
| `$XDG_RUNTIME_DIR/pgterm/<random>/query.sql` | `$EDITOR` file | dir `0700`, file `0600` |

Directories pgterm creates are `0700`. History, exports and runbook logs may contain sensitive data; that is why they are private.

**Saved queries:** the path below `queries/` is the name (`ops/locks/blocking.sql`, shown as `ops / locks / blocking.sql`). `Space s` appends `.sql` and creates folders. Search matches path and file text. There is no metadata; a saved query is just a file.

## 4. Runbooks

```sql
-- runbook: Backfill product codes
-- database: app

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
| `-- runbook: <name>` | Required, once, before the first step |
| `-- database: <name>` | Required, once, before the first step; must equal `current_database()` |
| `-- group: <name>` | Optional, once, before the first step; the connection's `group` must equal it (`production`), so a runbook for prod refuses a local `app` of the same name |
| `-- step: <name>` | Starts a step that runs until the next marker or end of file. At least one step; names unique; a step must contain SQL or one `-- load:` |
| `-- load: <file.csv> -> <table> (csv, header)` | Streams the file into the table with `COPY … FROM STDIN`. Path relative to the runbook file, checked when the file is opened. Options are COPY's (`csv`, `header`, `delimiter ';'`, …). A step holds either SQL or one `-- load:` |

- Markers are full-line comments starting at column 0; anything else is SQL. Text before the first step other than markers and comments is an error.
- A step may hold several statements. Refused inside steps: `BEGIN`, `COMMIT`, `ROLLBACK`, `SAVEPOINT`, `RELEASE`, `VACUUM`, `CONCURRENTLY`, `CREATE/DROP DATABASE`, `ALTER SYSTEM`.
- Temp tables should be `on commit drop`; otherwise a second run in the same tab fails with "already exists".
- `-- expect:` is not a marker (D3).
- Runbooks live in `<config>/runbooks/*.sql`, listed by their `-- runbook:` name.

## 5. Runbook log

JSON Lines, one file per run. The `commit` intent is fsynced before `COMMIT` is sent.

```json
{"v":1,"at":"2026-12-05T07:12:04Z","event":"start","runbook":"Backfill product codes","file":"runbooks/backfill-codes.sql","sha256":"9f2c…","connection":"local-dev","database":"app","user":"postgres"}
{"v":1,"at":"2026-12-05T07:12:09Z","event":"step","n":3,"name":"apply update","tag":"UPDATE 47902","ms":812}
{"v":1,"at":"2026-12-05T07:12:30Z","event":"undo","n":3}
{"v":1,"at":"2026-12-05T07:14:02Z","event":"step_error","n":3,"sqlstate":"23505"}
{"v":1,"at":"2026-12-05T07:15:40Z","event":"commit_intent","open_ms":216000}
{"v":1,"at":"2026-12-05T07:15:40Z","event":"end","result":"committed"}
```

- `result`: `committed`, `rolled_back` (abort, or the session ended), or `unknown` (connection lost during `COMMIT`). No `end` line means unknown.
- Logged: names, command tags, counts, SQLSTATE, timings, file hash. Never logged: SQL text, values, error DETAIL, passwords. The file plus its hash is the record of what ran.

## 6. Catalog reads

| Need | Source |
|---|---|
| Primary key, column type, generated | `pg_index`, `pg_attribute` (`attgenerated`), `pg_type` |
| Table kind (ordinary, partitioned, view) | `pg_class.relkind` |
| Query shape for cell edit | `EXPLAIN (FORMAT JSON, VERBOSE, COSTS OFF)` |
| Live queries | `pg_stat_activity`, `pg_backend_pid()` |
| Cancel / kill | `pg_cancel_backend(pid)`, `pg_terminate_backend(pid)` |
| Runbook database check | `current_database()` |

All catalog names are schema-qualified (`pg_catalog.`) so `search_path` cannot shadow them.

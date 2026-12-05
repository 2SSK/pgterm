# pgterm: Backend Schema

pgterm has no server and creates **no database objects**. This document defines its local files and the catalog data it reads. Config dir is `$XDG_CONFIG_HOME/pgterm` (fallback `~/.config/pgterm`); state dir is `$XDG_STATE_HOME/pgterm` (fallback `~/.local/state/pgterm`). Examples use placeholder hosts.

## 1. `config.yaml`: settings

```yaml
default_connection: local-dev
export_dir: ~/pgterm/exports
```

| Key | Required | Default |
|---|---|---|
| `default_connection` | no | open the connections window |
| `export_dir` | no | `~/pgterm/exports` (as in the demo) |

SCOPE names this file but not its settings; these two are the only ones the demo needs. Add a key only when a feature needs it. The file is optional. Unknown keys fail with key and line.

## 2. `connections.yaml`: connections and groups

```yaml
connections:
  - group: local
    name: local-dev
    host: 127.0.0.1
    database: app
    user: postgres
    access: write

  - group: prod
    name: prod-main
    host: db.example.internal
    port: 5432
    database: app
    user: ops
    password_env: PROD_DB_PASSWORD
    access: write
    prod: true
    sslmode: verify-full
    sslrootcert: ~/.certs/pg-ca.crt
    connect_timeout: 10s
    ssh:
      host: bastion-p          # alias from ~/.ssh/config works
      user: deploy
      identity_file: ~/.ssh/id_ed25519
```

| Key | Required | Default / values |
|---|---|---|
| `group` | no | `default`; any name; groups are listed in file order |
| `name`, `host`, `database`, `user` | yes | `name` unique across all groups |
| `port` | no | `5432` |
| `password_env` | no | Name of an env var, never the password; else pgx's `PGPASSWORD` / pgpass (D5) |
| `access` | no | `read` (default) or `write`; `write` allows `:rw` |
| `prod` | no | `false`; `true` adds typed confirmations and red marking |
| `sslmode` | no | `disable`, `prefer`, `require`, `verify-ca`, `verify-full`; default `prefer` on loopback, else `verify-full` (the demo form pre-fills `prefer` for every new connection; that is wrong for remote hosts) |
| `sslrootcert` | no | system roots |
| `connect_timeout` | no | `10s` (Go duration) |
| `ssh.host` | if `ssh` | – |
| `ssh.user`, `ssh.identity_file` | no | ssh's own config |

- A list, not a map, so file order is display order. Groups are a field, not nesting, so moving a connection is a one-line change.
- The connections window writes this file: validate, then write a temp file and rename, mode `0600`. Comments and key order should survive through `yaml.Node` **[U]**; if they cannot, the form says so before the first save.
- Passwords in the file are not supported; a `password` key fails validation.
- There is no `PGTERM_DSN` once this file exists (layer 3); layer 1–2 builds read only `PGTERM_DSN`.

## 3. Files

| Path | Contents | Mode |
|---|---|---|
| `<config>/config.yaml` | Settings | `0600` |
| `<config>/connections.yaml` | Connections | `0600` |
| `<config>/queries/**/*.sql` | Saved queries, plain SQL usable by psql | `0600` new, dir `0700` |
| `<config>/runbooks/*.sql` | Runbooks (assumed location; SCOPE does not name one) | user-owned |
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
| `-- database: <name>` | Required, once, before the first step; must equal `current_database()` (Q6) |
| `-- step: <name>` | Starts a step that runs until the next marker or end of file. At least one step; names unique; a step must contain SQL or one `-- load:` |
| `-- load: <file.csv> -> <table> (csv[, header])` | **D4.** Path relative to the runbook file; target table must exist (a temp table from an earlier step is fine). If D4 is "no", this marker is a validation error |

- Markers are full-line comments starting at column 0; anything else is SQL. Text before the first step other than markers and comments is an error.
- A step may hold several statements. Refused inside steps: `BEGIN`, `COMMIT`, `ROLLBACK`, `SAVEPOINT`, `RELEASE`, `VACUUM`, `CONCURRENTLY`, `CREATE/DROP DATABASE`, `ALTER SYSTEM`.
- Temp tables should be `on commit drop`; otherwise a second run in the same tab fails with "already exists".
- `-- expect:` (D3) is not a marker unless D3 says so.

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

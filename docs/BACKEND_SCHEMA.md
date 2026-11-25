# pgterm: Backend Schema

pgterm has no server and creates **no database objects**. This document defines its local data and the catalog data it reads.

## 1. Config

`$XDG_CONFIG_HOME/pgterm/config.yaml` (fallback `~/.config`)

```yaml
default_connection: local-dev
query_dir: ~/.config/pgterm/queries

connections:
  - name: local-dev
    host: 127.0.0.1
    database: app
    user: postgres
    access: write

  - name: prod-main
    host: db.internal
    database: app
    user: ops
    password_env: PROD_DB_PASSWORD
    sslrootcert: ~/.certs/pg-ca.crt
    prod: true
    ssh:
      host: bastion.internal
      user: deploy
      identity_file: ~/.ssh/id_ed25519
```

| Key | Required | Default |
|---|---|---|
| `default_connection` | no | picker |
| `query_dir` | no | `<config dir>/queries` |
| `name`, `host`, `database`, `user` | yes | – |
| `port` | no | `5432` |
| `password_env` | no | pgx's `PGPASSWORD` / pgpass |
| `sslmode` | no | `prefer` on loopback, else `verify-full` |
| `sslrootcert` | no | system roots |
| `access` | no | `read`; or `write` (allows `:rw`) |
| `prod` | no | `false` |
| `ssh.host` | if `ssh` | – ; aliases from `~/.ssh/config` work |
| `ssh.user`, `ssh.identity_file` | no | ssh's own config |

Unknown keys fail with key and line. Names are unique. Passwords in the file are not supported.
Path: `--config` > `PGTERM_CONFIG` > default. Connection: argument or `-C` > `PGTERM_CONNECTION` > `default_connection`. Configs are never merged.

## 2. Files

| Path | Contents | Mode |
|---|---|---|
| `$XDG_CONFIG_HOME/pgterm/config.yaml` | Connections | `0600` recommended |
| `<query_dir>/**/*.sql` | Plain SQL, usable by psql | user-owned |
| `$XDG_STATE_HOME/pgterm/history` | Last 1,000 queries, JSON Lines | `0600` |
| `$XDG_STATE_HOME/pgterm/edits.jsonl` | Edit journal | `0600` |
| `$XDG_STATE_HOME/pgterm/debug.log` | Only with `-v` in the TUI | `0600` |
| `$XDG_RUNTIME_DIR/pgterm/<random>/` | Editor files `query.sql`, `value.json` | dir `0700`, file `0600` |

Directories pgterm creates are `0700`. History may contain secrets typed in SQL; input starting with a space is not recorded.

## 3. Edit journal

Append-only. An `intent` is fsynced before the UPDATE; an `outcome` follows.

```json
{"v":1,"type":"intent","id":"01J…","at":"2026-11-25T12:03:44Z","connection":"local-dev","database":"app","user":"postgres","schema":"public","table":"jobs","pk":{"id":"42"},"column":"payload","prior":"{\"retry\": 9}","new":"{\"retry\": 0}"}
{"v":1,"type":"outcome","id":"01J…","at":"2026-11-25T12:03:44Z","result":"committed"}
```

- `prior` and `new` are **strings** holding server text, so numbers are never re-encoded; JSON `null` in `prior` means SQL NULL.
- `result`: `committed`, `rolled_back`, or `unknown`. No outcome means unknown.
- A journal that cannot be written prevents the edit.
- Not rotated in v0.1. Deleting it deletes recovery data.

**Manual recovery:** check that the current value equals `new`, then restore `prior` with your own UPDATE using the same guard. Trigger side effects are not reversed.

## 4. Catalog reads

| Need | Source |
|---|---|
| Databases, schemas, relations, columns | `pg_database`, `pg_namespace`, `pg_class`, `pg_attribute` |
| Primary key | `pg_index` |
| Partitions, inheritance, rules | `pg_class`, `pg_inherits`, `pg_rewrite` |
| Triggers shown before saving | `pg_trigger` |
| Privilege, replica state | `has_column_privilege()`, `pg_is_in_recovery()` |
| Query shape | `EXPLAIN (FORMAT JSON, VERBOSE, COSTS OFF)` |

All catalog names are schema-qualified so `search_path` cannot shadow them.

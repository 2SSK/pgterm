# pgterm: Technical Requirement Document

Markers: **[V]** measured or read from source during design; **[U]** unverified and must be tested. Evidence is in §12.

## 1. Stack

Go 1.26+, Linux. Pin exact versions in M1.

| Dependency | Use |
|---|---|
| `charm.land/bubbletea/v2`, `bubbles/v2`, `lipgloss/v2` | TUI; `ExecProcess` suspends for the editor, `SetClipboard` yanks through OSC 52 |
| `github.com/jackc/pgx/v5` (`pgconn`) | PostgreSQL; no pool |
| `go.yaml.in/yaml/v3` | Strict config |
| `charmbracelet/x/exp/teatest/v2` | TUI tests |
| Diff library | Choose in M6 **[U]** |

System tools: `ssh`, the user's editor. Config uses YAML, not viper/envconfig, because connections are a structured list. Prometheus, OpenTelemetry, and health endpoints do not apply to a local CLI.

## 2. Components

```
cmd/pgterm       flags, exit codes
internal/config  load and validate
internal/connect pgconn + ssh transport
internal/session run, cancel, transaction state
internal/edit    prove target, canonicalise, apply, journal
internal/editor  private files, launch $EDITOR
internal/render  Markdown, CSV, JSON
internal/library saved queries
internal/tui     screen, vim prompt, grid, overlays
```

`tui` contains no SQL. `edit` is the only code that composes a data UPDATE.

## 3. Connection

- Direct, or `ssh -T -W host:port` stdio via pgconn's `DialFunc`; no local port. ssh runs with `BatchMode=yes`, so prompts cannot corrupt the TUI; use an agent.
- Cancel requests use the same transport **[U: verify]**.
- `sslmode`: `prefer` for `localhost`, `127.0.0.1`, `::1`; `verify-full` otherwise.
- Startup: `default_transaction_read_only=on`, `TimeZone=UTC`, `DateStyle=ISO`, `application_name=pgterm`.
- Connect timeout 10 s. ssh failure classification is best effort **[U]**.
- PgBouncer transaction pooling is unsupported.

## 4. Session

- One persistent connection, one query at a time. `BEGIN`, `SET`, and temp tables persist. Transaction state comes from the protocol's ReadyForQuery status.
- SQL is sent unchanged through `pgconn.Exec`; the server splits statements. A multi-statement submission is one implicit transaction unless it controls transactions itself.
- Order: `NextResult()` → `ResultReader()` → `NextRow()`; earlier access is a nil dereference [V]. Copy values before advancing.
- A small lexer recognises completeness for `Enter`, `\` commands, and `COPY … STDIN/STDOUT`. It must handle quotes, dollar quotes, `E''`, and nested comments. COPY is refused because pgconn's `Exec` hangs on STDIN and discards STDOUT [V]. Everything else is judged by the server, including mixed `VACUUM`.
- Losing the connection clears the transaction and write mode. pgterm reconnects only when asked and never re-runs a statement.

### Read and write

`:rw` runs `SET default_transaction_read_only=off`; `:ro` reverses it. Both require an idle session. User SQL can override read mode [V], so **this is a guardrail, not a security boundary**. The header shows the mode pgterm set.

### Limits

Defaults: 10,000 rows per result set and 64 MiB retained per submission. SQL is never rewritten and no `COUNT(*)` is issued.

On reaching a limit:

| Situation | Action |
|---|---|
| Read mode, idle before run, one result set so far, and lexer found one statement | Send a cancel request, read to ReadyForQuery, keep the session **[U: late-cancel race]** |
| Anything else | Discard-read to the end; `ctrl+c` available |

Never cancel a write or multi-statement submission automatically: cancellation lost earlier inserts and prevented later statements [V]. A full set exactly at the limit is not truncated; one further row decides. Interactive runs have no timeout; `run` defaults to 30 s.

## 5. Values and output

- Server text verbatim; numbers are never floats or grouped.
- Markdown escapes pipes, backslashes, newlines; SQL NULL is `_NULL_`, literal `_NULL_` is escaped.
- CSV: NULL is an unquoted empty field, empty string is `""`. JSON: an array of result objects; `json`/`jsonb` embedded as raw JSON, other values as strings, SQL NULL as `null`. JSON null and SQL NULL are therefore the same in JSON export; use Markdown to distinguish them.
- CSV refuses several result sets. Files are created `0600`; overwriting needs `:w!`.
- Strip terminal control characters from displayed cells; preserve them in exports and edits.

## 6. JSONB editing

**If pgterm cannot prove the one table row and column behind a cell, it refuses.**

### Eligibility

| # | Condition |
|---|---|
| E1 | Session is in write mode, idle, and server is not in recovery |
| E2 | Result came from one statement (server check: `EXPLAIN` over the extended protocol rejects several [V]) |
| E3 | Plan matches the whitelist |
| E4 | Field has table OID and attribute number, and that table is the one scanned |
| E5 | Ordinary permanent table; no partitioning, inheritance, rules, system schema, or temp table |
| E6 | Catalog column type is exactly `jsonb` and not generated. RowDescription hides domains [V] |
| E7 | Full primary key in the result, from that table, non-null, no float PK columns |
| E8 | Session `TimeZone` and `DateStyle` are still pgterm's values |
| E9 | Role can SELECT what is re-read and UPDATE the column |
| E10 | Re-read by PK returns exactly one row; value ≤ 1 MiB |

Whitelist: one `Seq`, `Index`, `Index Only`, `Bitmap Heap`, `Tid`, `Tid Range`, or `Sample Scan`, optionally below `Limit`, `Sort`, `Incremental Sort`, `Gather`, `Gather Merge`; bitmap index/and/or nodes only below a bitmap scan. Any other node, SubPlan, or InitPlan refuses. Planning runs in a `READ ONLY` transaction without `ANALYZE`.

Field metadata alone is unsafe. PostgreSQL reports plausible columns for both [V]:

```sql
SELECT a.id, b.doc FROM t a JOIN t b ON b.id = a.parent;
WITH x AS MATERIALIZED (SELECT * FROM t)
SELECT a.id, b.doc FROM x a JOIN x b ON b.id = a.parent;
```

The second scans `t` only once, so counting scans is insufficient.

### Write

```sql
BEGIN READ WRITE;
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '30s';
UPDATE "schema"."table" SET "doc" = $1::pg_catalog.jsonb
 WHERE "id" = $2 AND "doc"::text IS NOT DISTINCT FROM $3
 RETURNING "doc"::text;
COMMIT;
```

- Identifiers quoted; values parameterised.
- Commit only for one row whose returned value equals the preview; else roll back.
- Text comparison is deliberate: `jsonb` equality hides `1.0` → `1.00` [V]. Changes to other columns are not conflicts.
- Zero rows is diagnosed as changed, gone/hidden, or suppressed by RLS/trigger.
- A trigger that rewrites the value causes rollback. AFTER triggers and cascades cannot be previewed.
- Connection loss at commit is `unknown`; a later matching value does not prove who wrote it. Never retry.

### Fidelity

- Local token walk: valid, ≤ 1 MiB, no duplicate keys. Then `SELECT $1::jsonb::text`; that value is previewed and sent.
- Pretty-print with `json.Indent`; never decode numbers into floats.
- `jsonb` drops whitespace and key order, expands `1e40`, and turns `-0` into `0` [V]; the diff shows the stored form.

## 7. Editor

- `$VISUAL`, then `$EDITOR`; neither set is an error. Run `sh -c "$editor \"\$1\"" sh <path>`: the editor setting is trusted shell text; the path is only ever a positional argument.
- Create under `XDG_RUNTIME_DIR` with `O_EXCL`. Without it, refuse; do not fall back to `/tmp`.
- Reopen by path after exit; refuse symlinks and non-regular files.
- Query text: one editor-added final newline is ignored.
- Delete on every exit path except SIGKILL; remove stale directories whose process is gone.
- **Known leak:** swap, undo, and backup files are the editor's. nvim users can disable them for `$XDG_RUNTIME_DIR/pgterm/*`.

## 8. CLI

```
pgterm [NAME]
pgterm run (-f FILE | -Q SQL) [-C NAME] [--format md|csv|json]
           [--limit N] [--timeout D] [-o FILE] [--write]
pgterm list [--queries]
Global: --config PATH  -v  -V
```

`run` is read-only unless `--write`; it requires `access: write` and refuses `prod: true`, because that confirmation is interactive. `--limit 0` removes the row limit; the byte cap remains. stdout is data only.

| Code | Meaning |
|---|---|
| `0` | Success |
| `1` | SQL error from PostgreSQL, and nothing else |
| `64` | Usage, refused input, no TTY |
| `65` | Bad config |
| `66` | Missing config or file |
| `69` | Unreachable or TLS failure |
| `70` | Internal error |
| `73` / `74` | Cannot create / write output |
| `75` | Timeout |
| `77` | Authentication or local permission |
| `130` | Interrupted |

A query error after connection is `1`, including SQLSTATE 42501; authentication failure while connecting is `77`.

## 9. Security and logging

Never log passwords, DSNs, SQL text, parameters, PKs, values, or error DETAIL. `-v` writes slog JSON with connection name, duration, counts, edit id, and outcome: stderr for `run`, a `0600` file for the TUI. No telemetry.

## 10. Tests

- **Unit:** lexer, vim motions, config, renderers, exit codes, plan whitelist, JSON walk, editor lifecycle.
- **Integration, PostgreSQL 15–19:** types, transactions, limit behavior, read override, cancellation, every eligibility refusal, both traps, views, unions, partitions, composite and quoted keys, `search_path` shadowing.
- **Edit failures:** concurrent change, deleted row, lock timeout, RLS, triggers, deferred constraints, replica, NULL forms, 1 MiB edge, connection loss at commit through a fault proxy.
- **Limits:** wide rows at 10 ms/row, asserting cancellation in `pg_stat_activity` and a usable session afterward.
- **E2E:** full TUI with a scripted editor, bastion, no TTY, `NO_COLOR`.
- **Gates:** `gofmt`, `golangci-lint`, `go test -race`, ≥ 80% coverage, benchmarks for startup and grid rendering.

## 11. Retained findings

| Finding | Source |
|---|---|
| `mrr.Close()` drains: 20.2 s vs 4.6 s (2,000 rows at 10 ms); 428 vs 54 ms (500k rows) | Original PRD (removed), not re-run |
| 4.6 s is server buffering (~8 KB): 4.65 s narrow, 0.16 s at 1 KB, 0.10 s at 9 KB; cancel ~5 ms | [V] |
| Stock PostgreSQL `ssl=off`: `require` and `verify-full` fail, `prefer` connects | Original PRD (removed), not re-run |
| Lone `VACUUM` works; mixed with another statement fails 25001 | [V] |
| BubbleTea moved to `charm.land`; `gopkg.in/yaml.v3` is abandoned | Original PRD (removed) |

## 12. Evidence

Measured by the design agent on a throwaway PostgreSQL 18.7 over a Unix socket with pgx 5.13.0. Not tested: other majors, bastions, replicas, PgBouncer, generated columns, session survival after cancel, TUI behavior, startup targets.

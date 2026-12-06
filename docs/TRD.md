# pgterm: Technical Requirement Document

Markers: **[V]** measured, or read from source or library docs, during design; **[U]** unverified and must be tested. Evidence is in §13. Open product decisions are D1–D7 ([PRD §11](PRD.md#11-decisions)); open technical questions are Q1–Q8 (§12).

## 1. Stack

Go 1.27 (per `go.mod`), Linux. Pin exact versions when each dependency is added.

| Dependency | Status | Use |
|---|---|---|
| `github.com/jackc/pgx/v5` (`pgconn`) v5.13.0 | in `go.mod` | PostgreSQL wire protocol; no pool |
| `charm.land/bubbletea/v2`, `bubbles/v2`, `lipgloss/v2` | add in layer 1 | TUI; `ExecProcess` suspends for `$EDITOR` [V], `SetClipboard` writes OSC 52 [V], kitty keyboard enhancements [V] |
| `go.yaml.in/yaml/v3` | add in layer 5 | Strict decode; `yaml.Node` round-trip for the connection form **[U: comment preservation]** |
| XLSX writer | add in layer 7 | **D7.** Assumed `github.com/xuri/excelize/v2` stream writer |
| `charmbracelet/x/exp/teatest/v2` | add in layer 1 | TUI tests |

System tools: `ssh`, the user's editor. No Prometheus, OpenTelemetry, or health endpoints: pgterm is a local TUI.

## 2. Components

What exists today [V]: `internal/db` (read-only connect, `Query` via `ExecParams`, `Batch` via `Exec`, NULL kept as `nil`, command tag), `internal/sqltext` (statement split, fuzzed), `internal/editor` (vim subset), `internal/render` (Markdown), `internal/config` (`PGTERM_DSN`), `internal/tui`.

```
cmd/pgterm        start the TUI: pgterm [NAME]
internal/config   config.toml: template, strict load, validate
internal/connect  resolve name or URL, password order, open the session
internal/library  saved queries as .sql files
internal/workspace open tabs per connection
internal/connect  pgconn config, ssh transport, layered connect status
internal/db       session: exec, transaction state, cancel, limits
internal/sqltext  lexer: statement split, transaction-control and no-txn statements, runbook markers
internal/render   md, csv, json, xlsx
internal/library  saved queries
internal/activity live queries, cancel, terminate
internal/celledit prove target, compose UPDATE text
internal/runbook  parse, step state, log
internal/editor   vim subset over a line buffer; draws the statement highlight
internal/tui      layout, grid, floating windows
```

`tui` composes no SQL. `celledit` and `runbook` produce SQL text; only `db` sends it.

## 3. Connection

- Direct, or `ssh -T -W host:port` over stdio through pgconn's `DialFunc`; no local port. ssh runs with `BatchMode=yes` so prompts cannot corrupt the TUI; use an agent.
- `CancelRequest` re-dials through the same `config.DialFunc` [V source], so cancel goes over ssh too **[U: over a bastion]**.
- Startup parameters: `default_transaction_read_only=on`, `TimeZone=UTC`, `DateStyle=ISO`, `application_name=pgterm`.
- `sslmode` per connection; default `prefer` on loopback, `verify-full` otherwise. `connect_timeout` default 10 s.
- **Connect status by layer:** `ssh <bastion>` → `tcp host:port` → `tls` → `auth user` → `session settings`. The first failing layer is named. ssh-vs-tcp classification is best effort **[U]**; otherwise show ssh's stderr.
- Passwords: `password_env`, then pgx's own `PGPASSWORD` / pgpass handling (**D5**).
- One connection per tab. PgBouncer transaction pooling is unsupported.

## 4. Session and transactions

- One persistent connection per tab, one statement batch at a time. Transaction state comes from `PgConn.TxStatus()` after ReadyForQuery (`I`, `T`, `E`) [V source], never from parsing.
- **Execution path (Q3, decided).** pgterm runs the statement under the cursor, or the visual selection when one exists; never the whole editor. Statement boundaries come from a small SQL splitter that respects quotes, E-strings, dollar quotes and nested comments [V: table tests and fuzzing]; `BEGIN ATOMIC … END` bodies are split at inner semicolons **[U: not handled]**; it also drives the highlight of the current statement. One statement goes through `ExecParams` as today. A selection that holds several statements goes through `Exec` (simple protocol); the last result set is shown and the message line states `N statements`.
- Copy values before advancing a reader: `NextResult()` → `ResultReader()` → `NextRow()`; earlier access is a nil dereference [V].
- Keep each result's field metadata (`DataTypeOID`, `TableOID`, `TableAttributeNumber`) [V source]; the grid shows the type, cell edit needs the table.
- Losing the connection clears the transaction and write mode. pgterm reconnects only when asked and never re-runs a statement.
- `Ctrl+c` while a query runs sends `CancelRequest`; when idle it is `:q`. Layer 1 has no cancel: `Ctrl+c` quits.
- Layer 1 has no splitter: it sends the whole editor buffer through `ExecParams`, so several statements come back as a server error. The splitter and Q3's behaviour arrive in layer 2.
- The session is read-only from the first layer: `default_transaction_read_only=on` in the startup parameters.

### Transactions (D1)

`:commit` / `:rollback` send `COMMIT` / `ROLLBACK`. Header shows `TRANSACTION mm:ss` from the first statement of the transaction, or `FAILED TRANSACTION` when `TxStatus` is `E`; in that state only `:rollback` is useful.

**Assumption until D1 is decided:** the transaction follows the mode. READ: autocommit, no `BEGIN`. WRITE: pgterm sends `BEGIN` before the first statement. Under the "reads too" alternative, every typo fails the transaction and every `SELECT` must be ended before `:rw`, which the demo shows.

- `:commit` on a `prod: true` connection in write mode asks for typed `commit`.
- **Q1 (no-transaction statements).** `VACUUM`, `CREATE INDEX CONCURRENTLY`, `REINDEX … CONCURRENTLY`, `CREATE/DROP DATABASE`, `ALTER SYSTEM` fail inside a transaction (25001) [V for VACUUM]. With D1's assumption they work in READ only if the server allows them read-only **[U]**. Needs a rule before layer 3: run them outside the transaction when the session is idle, or refuse with the reason.
- **Q2 (COMMIT in SQL text).** `COMMIT` typed in the editor, or `update …; commit;` in one batch, ends the transaction without the prod confirmation. Either the lexer refuses transaction-control statements on prod, or this is documented as a guardrail gap.
- `idle_in_transaction_session_timeout` on the server can end a session while a transaction or runbook waits; this shows as connection loss.

### Read and write

`:rw` sends `SET default_transaction_read_only=off`; `:ro` reverses it. Both need an idle session (`TxStatus` = `I`). User SQL can override read mode [V], so **this is a guardrail, not a security boundary**. The header shows the mode pgterm set.

### Limits

10,000 rows per result set and 64 MiB retained per run; truncation is stated, no `COUNT(*)` is issued. On a limit: if the session was idle before the run, it is a single read statement, and no transaction is open, send a cancel and keep the session **[U: late-cancel race]**; otherwise read to the end with `Ctrl+c` available. Never cancel inside an open transaction automatically: that fails the transaction. Cancellation once lost earlier inserts in a batch [V].

## 5. Values, grid and export

- Server text verbatim; numbers are never floats or grouped. Strip terminal control characters from displayed cells; keep them in exports and edits.
- **Markdown** (exists [V]): escapes pipes, backslashes, newlines; SQL NULL is `_NULL_`, a literal `_NULL_` is escaped.
- **CSV:** NULL is an unquoted empty field, empty string is `""`. One result set only. Values are written verbatim, so a cell starting with `=` may run as a formula in a spreadsheet (Q7).
- **JSON:** array of row objects; `json`/`jsonb` embedded raw, other values as strings, NULL as `null`. JSON `null` and SQL NULL are the same here; Markdown distinguishes them.
- **XLSX (D7):** one sheet `result`, bold frozen header. NULL → empty cell; `''` → empty text cell (most spreadsheet apps show both as blank). Assumption: numeric cell only when the server text round-trips through `float64` exactly, else text; dates and `jsonb` as text. excelize silently truncates strings over 32,767 characters [V docs]; pgterm must check first and refuse with the column and row. **[U]** for the whole format until tested.
- Files: `<export_dir>/result-<YYYYMMDD-HHMMSS>.<ext>`, created `0600` with `O_EXCL`; a name clash adds a suffix, never overwrites.
- **Clipboard:** `tea.SetClipboard` (OSC 52) [V]. Not for XLSX. Delivery cannot be confirmed; inside tmux it needs `set-clipboard on`; terminals cap the size **[U: limit per terminal]**. Messages say "sent to the terminal clipboard".

## 6. Live queries

- Reads `pg_stat_activity` for the tab's database; columns pid, user, state, age, wait, query; age ticks client-side between refreshes.
- `c` → `pg_cancel_backend(pid)`; `K` → `pg_terminate_backend(pid)` after confirmation **[U both]**. Own session (`pg_backend_pid()`) is refused.
- Requires the same role, `pg_signal_backend`, or superuser; other roles' query text shows as `<insufficient privilege>`. Both are shown, not hidden.
- **Q4 (which connection).** pgterm's own query is often the one stuck, and the tab's connection is then busy. Also, inside a transaction, `pg_stat_activity` is a snapshot held until the transaction ends **[U]**, so refresh would show stale data. Assumption: the window opens its own short-lived connection over the same transport, autocommit, closed with the window.
- **Q5.** Does `K` (or `c`) need write mode, or a typed name on prod? The demo asks y/n on any connection.

## 7. Cell edit

**If pgterm cannot prove the one table row behind a cell, it refuses and says why.** pgterm only writes UPDATE text into the editor; the user runs it and commits.

Eligibility: the result came from one statement; the plan scans one ordinary table exactly once (`EXPLAIN (FORMAT JSON, VERBOSE, COSTS OFF)` in a read-only transaction, whitelist of scan nodes as before); the edited field and every primary key column have that table's OID; PK values are non-null; the edited column is not part of the PK and not generated. Field metadata alone is unsafe; both of these report plausible columns [V]:

```sql
SELECT a.id, b.doc FROM t a JOIN t b ON b.id = a.parent;
WITH x AS MATERIALIZED (SELECT * FROM t)
SELECT a.id, b.doc FROM x a JOIN x b ON b.id = a.parent;
```

Generated text (identifiers quoted, values as escaped literals, composite keys all in `WHERE`):

```sql
-- edit public.jobs.payload where id = 42
update "public"."jobs"
   set "payload" = jsonb_set("payload", '{"retry"}', '9')
 where "id" = 42
   and "payload" #> '{"retry"}' = '9';
```

- **Guard line.** Plain columns: `"col"::text IS NOT DISTINCT FROM '<server text>'`, because `=` is missing for some types and hides `1.0` vs `1.00` [V for jsonb]; this relies on pgterm's `TimeZone`/`DateStyle` still being set. Whole `jsonb`: `"col"::text = '<text>'`. Key path: `"col" #> path = '<old>'::jsonb`. Path elements are always quoted so keys with commas, braces or quotes stay one element.
- `UPDATE 0` after an edit is reported as "Not changed: the row changed or is gone."; `UPDATE 1` as "inside the transaction · :commit to save".
- The new value for a key path must be a JSON literal; a bare word fails the statement (and, in a transaction, the transaction). The pick list shows the current JSON literal to copy.
- No transaction or lock is held while the UPDATE sits in the editor.

## 8. Runbook

- File format and markers: [Backend Schema §4](BACKEND_SCHEMA.md#4-runbooks). Parsed and validated before start; the file's SHA-256 is recorded; a change on disk mid-run is refused.
- Start requires: write mode, idle session, `-- database:` equal to `current_database()`. The database name alone does not tell local from prod (Q6).
- Start: `BEGIN`. Each step: `SAVEPOINT s<n>`, then the step SQL via `Exec`. `u`: `ROLLBACK TO SAVEPOINT s<n>`. `A`: `ROLLBACK`. `C`: only when every step is done, after typed `commit`, then `COMMIT`.
- A failing step: `ROLLBACK TO SAVEPOINT s<n>` automatically, the step stays next with the error shown; nothing earlier is lost. (Not shown in the demo; assumption.)
- Validation refuses steps containing `BEGIN`, `COMMIT`, `ROLLBACK`, `SAVEPOINT`, `RELEASE`, or any no-transaction statement (Q1).
- `CREATE TEMP TABLE` survives `COMMIT` for the session; runbooks should use `ON COMMIT DROP` or a second run in the same tab fails.
- `-- load: file.csv -> table (csv, header)` is **D4**. If in: `PgConn.CopyFrom` with `COPY table FROM STDIN (FORMAT csv, HEADER)` [V source exists] **[U: inside a savepoint, over ssh]**; the path is relative to the runbook file; reads from the file are not interruptible by context [V source comment].
- Extra steps typed mid-run are **D2**; check steps that block commit are **D3**. Assumed absent.
- Locks taken by a step are held until `C` or `A`; the screen shows the transaction timer.
- Log: [Backend Schema §5](BACKEND_SCHEMA.md#5-runbook-log). A commit whose result is lost to a dropped connection is logged `unknown`.

## 9. Editor and files

- `$VISUAL`, then `$EDITOR`; neither set is an error. Run `sh -c "$editor \"\$1\"" sh <path>`. Temp file under `XDG_RUNTIME_DIR` with `O_EXCL`; no `/tmp` fallback; deleted on every exit path except SIGKILL. Swap/undo files are the editor's (known leak).
- The key that opens `$EDITOR` is not in the demo (Q8).
- Config files are written atomically (temp file + rename) with mode `0600`.

## 10. Security and logging

Never log passwords, DSNs, SQL text, parameters, PK values, cell values, or error DETAIL. A debug log (`-v`) is slog JSON in a `0600` file: connection name, duration, counts, outcome. Runbook logs hold step names, command tags and timings, not values. No telemetry.

## 11. Tests

- **Unit:** lexer, vim motions, config load/validate/save, renderers (incl. XLSX number rule and 32,767 limit), plan whitelist, UPDATE text and quoting, runbook parser, help-key audit.
- **Integration, PostgreSQL 15–19:** transactions and `TxStatus`, read override, no-txn statements, limits and cancel, cell-edit eligibility and both traps, composite and quoted keys, guard on NULL / jsonb / timestamptz, runbook savepoints and failure recovery, `CopyFrom` (if D4), `pg_cancel_backend` / `pg_terminate_backend`, `pg_stat_activity` inside a transaction.
- **Faults:** connection loss mid-transaction, mid-runbook and at commit, through a fault proxy.
- **E2E:** full TUI via teatest with a scripted editor and a bastion container; `NO_COLOR`.
- **Gates:** `gofmt`, `go vet`, `golangci-lint`, `go test -race`, ≥ 80% coverage, benchmarks for startup and grid rendering.

## 12. Open technical questions

| # | Question | Needed before |
|---|---|---|
| Q1 | How do `VACUUM` / `CONCURRENTLY` / `ALTER SYSTEM` run with transactions by default? | **Decided:** never wrapped in pgterm's BEGIN; refused while a transaction is open (`sqltext.NoTransaction`) |
| Q2 | Is `COMMIT` inside SQL text refused on prod, or a documented gap? | **Decided:** documented guardrail gap. pgterm follows the server's `TxStatus`, so typed `BEGIN`/`COMMIT` never desync the header; statements that manage transactions get no BEGIN of their own |
| Q3 | Editor with several statements: what runs? | **Decided:** the statement under the cursor (highlighted), or the visual selection |
| Q4 | Live queries on a separate connection? | Layer 8 |
| Q5 | Does `c`/`K` need write mode or a typed prod confirmation? | Layer 8 |
| Q6 | Is `-- database:` enough, or must a runbook also name a connection or group? | **Answered:** `-- database:` required; an optional `-- group:` must match the connection's group |
| Q7 | Escape spreadsheet formulas in CSV, or export verbatim? | Layer 7 |
| Q8 | Keys missing from the demo: `$EDITOR`, history (cancel own query is decided: `Ctrl+c`) | Layer 4 |

## 13. Evidence

| Finding | Source |
|---|---|
| pgconn has `CopyFrom`, `CancelRequest` (dials via `config.DialFunc`), `TxStatus`, field `TableOID`/`TableAttributeNumber` | [V] pgx v5.13.0 source |
| Bubble Tea v2.0.10 has `SetClipboard` (OSC 52), `ExecProcess`, `KeyboardEnhancements` | [V] module source |
| excelize `StreamWriter.SetRow` types cells by Go type; `nil` = empty cell; strings cut at 32,767 chars | [V] excelize docs, version not pinned |
| `db.Query` uses `ExecParams`; NULL is `nil`, empty is `[]byte{}` | [V] repo code and tests |
| Lone `VACUUM` works; mixed with another statement fails 25001 | [V] earlier design |
| Self-join and materialized-CTE report plausible field metadata | [V] earlier design |
| `jsonb` equality hides `1.0` → `1.00` | [V] earlier design |
| Server buffering ~8 KB; cancel ~5 ms; cancel lost earlier inserts | [V] earlier design, PostgreSQL 18.7, Unix socket |
| `Ctrl+Enter` reaches the app only with kitty keyboard support; `Ctrl+r` and `Enter` in normal mode always work. Bubble Tea v2 reports support via `KeyboardEnhancementsMsg.SupportsKeyDisambiguation()` | [V] module source; tmux behaviour [U] |
| Not tested: other majors, bastions, replicas, PgBouncer, cancel/terminate functions, XLSX, OSC 52 limits | – |

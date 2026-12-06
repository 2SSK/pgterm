# pgterm: Product Requirements Document

> **Status:** Draft for approval · **Date:** 2026-12-05
> **Module:** `github.com/2SSK/pgterm` · **Binary:** `pgterm`
> **UI spec:** the running app; keys in [KEYBINDINGS.md](KEYBINDINGS.md), reasons in [DECISIONS.md](DECISIONS.md)

| Document | Answers |
|---|---|
| **PRD** (this file) | What and why |
| [TRD](TRD.md) | How it must behave technically |
| [App Flow](APP_FLOW.md) | What happens, step by step |
| [Design Brief](DESIGN_BRIEF.md) | How it looks and which keys do what |
| [Backend Schema](BACKEND_SCHEMA.md) | Config files, saved queries, runbooks, logs, exports |
| [Implementation Plan](IMPLEMENTATION_PLAN.md) | Build order |

## 1. Summary

**pgterm is a quiet, vim-native PostgreSQL TUI where an SRE can look at data, fix it, and carry out a multi-step change safely, without psql scripts, bash wrappers or a GUI.**

One screen: a SQL editor on top (~70%), output below (~30%). Everything else is a floating window. pgterm is interactive only; there is no scripting mode. Multi-step changes are done by hand with `BEGIN` / `SAVEPOINT` / `:commit`; the Runbook feature (F12) comes last, behind a usage gate.

## 2. Problem

- `psql` shows wide rows and JSON poorly, cannot edit a cell, and multi-step fixes end up as fragile scripts.
- `pgcli` has a good prompt, but fixing a value still means hand-writing `UPDATE` / `jsonb_set` with no guard.
- GUI tools edit cells and list sessions, but break the terminal workflow and need separate tunnel setup.
- A data fix run by hand on production has no undo per step, no record, and no forced pause before commit.

No user research is recorded beyond the author's own need. The author's own use must test it.

## 3. Principles

1. **One screen.** Editor and output; everything else floats and `Esc` closes it.
2. **Vim by default.** There is no second keymap.
3. **Read first.** Every session starts read-only; writing is a deliberate act; production asks for a typed name.
4. **Show the SQL.** pgterm never writes data behind your back: cell edits and saved queries become visible SQL you run.
5. **Never guess a row.** If pgterm cannot prove the row behind a cell, it refuses and says why.
6. **Say what happened.** Committed, rolled back, or unknown; NULL is never shown as empty.

## 4. Users

**Primary:** SRE or DevOps engineer with 5–30 databases across local, staging and production, often behind bastions, who lives in a terminal and nvim.
**Secondary:** backend engineer in an incident who needs to find and stop a blocking query, or paste a result.

## 5. User stories

- I pick a connection from a grouped, searchable list, including one behind a bastion, and see which layer failed if it does not connect.
- I keep several databases open as tabs and always see which one I am on, whether I can write, and how long my transaction has been open.
- I write multi-line SQL with vim keys and run it; results appear below, NULL distinct from empty.
- I press `e` on a cell and get a guarded `UPDATE` in the editor that I can read, change and run.
- I open a saved query by searching its name or SQL and it runs.
- I see live sessions, cancel a runaway query, or kill a stuck session after confirming.
- I export a result as Markdown, CSV, XLSX or JSON, to a file or the clipboard.
- I run a multi-step change from a runbook file, undo the last step, and commit only after a typed confirmation, with a log.

## 6. Features

| # | Feature | Key | Done when |
|---|---|---|---|
| F1 | Editor + output layout | `Ctrl+j`/`Ctrl+k`, `f`, `gt`/`gT` | Panes switch; output toggles full size; one tab per open connection |
| F2 | Vim editor | `i`/`Esc`, `Enter` (normal), `Ctrl+Enter`, `Ctrl+r` | Multiline SQL, line numbers, history, long SQL in `$EDITOR`. The statement under the cursor is highlighted (bold, different background) and is what runs; a visual selection runs instead when present |
| F3 | Result grid | `hjkl`, `gg`/`G` | NULL is a dim word, empty string is blank, truncation is stated |
| F4 | Connections window | `Space c` | Groups, search by name/group/host, add/edit/delete form, SSH, sslmode, timeout, access, prod; connect status by layer |
| F5 | Read/write mode | `:rw`, `:ro` | Read-only by default; `access: write` required; prod needs the typed connection name |
| F6 | Transactions | `:commit`, `:rollback` | Header shows `TRANSACTION mm:ss` or `FAILED TRANSACTION`; prod commit asks for typed `commit` (D1) |
| F7 | Saved queries | `Space o`, `Space s` | Search name or SQL; `Enter` pastes and runs (D6); save with a name, overwrite asks |
| F8 | Live queries | `Space p` | `pg_stat_activity` list with ticking age; `c` cancel, `K` kill with confirmation; own session refused |
| F9 | Export | `x` in output | md, csv, xlsx, json to a `0600` file; md/csv/json to clipboard (D7) |
| F10 | Cell edit | `e` in output | Guarded `UPDATE` in the editor; `jsonb` key path → `jsonb_set`; refused with a reason when the row cannot be proven |
| F11 | Help | `?` | Lists every bound key; a test checks it |
| F12 | Runbook (gated, last) | `Space r` | `.sql` file with markers; one transaction, savepoint per step; `n`/`u`/`A`/`C`; logged (D2–D4). Built only after the gate in §11 is met |

**Removed:** `pgterm run` and all non-interactive output. Work across many databases is done interactively, in tabs.

### Cell edit boundary

| First version | Later |
|---|---|
| One cell of a single-table result that includes the full primary key | Joins, CTEs, views, bulk edits |
| Plain columns; `jsonb` by one key path or whole value | `json`, arrays, domains |
| UPDATE text in the editor with a guard line; the user runs and commits | Automatic apply |
| Primary key columns are not editable | – |

## 7. Non-goals

- Any non-interactive or scripting mode, exit-code contract, or stdout output.
- Embedding vim or psql; a schema designer; charts, dashboards, plugins, mouse support, themes.
- Context-aware SQL completion.
- `COPY` / `\copy` from the editor (runbook `-- load:` is D4), query parameters, `\watch`.
- A tunnel daemon or local forwarded port.
- Storing passwords in config files.
- Databases other than PostgreSQL.

## 8. Success criteria

| Measure | Target |
|---|---|
| Start to first frame, before connecting | < 150 ms |
| 100 saved queries listed and searchable | < 300 ms |
| Cell-edit UPDATEs that change a row other than the one shown | 0 |
| Concurrent changes overwritten by a cell-edit UPDATE | 0 (guard line) |
| Runbook commits without typed confirmation | 0 |
| Author doing a week of normal SQL and data-fix work without a GUI or psql script | Yes |

These are targets, not measurements.

## 9. Acceptance

- A write on a read-mode session fails, unless the SQL itself overrides read-only (guardrail, not security).
- `:rw` on a `prod: true` connection only succeeds after typing the connection name.
- The header always shows connection, mode, and transaction state; the timer ticks while a transaction is open.
- `:q` with an open transaction in any tab asks first.
- Cell edit refuses the self-join and materialized-CTE traps ([TRD §7](TRD.md#7-cell-edit)).
- An `UPDATE 0` from a guarded edit is reported as "changed or gone", never as success.
- Runbook `u` undoes only the last step; `A` leaves nothing saved; `C` needs typed `commit`.
- Killing pgterm's own session is refused.
- `NO_COLOR` loses no information.

## 10. Risks

| Risk | Response |
|---|---|
| Open transactions hold locks and block vacuum while the user thinks (F6, F12) | Ticking timer in the header; D1 decides how often a transaction is open at all |
| Runbook holds row locks for the whole run on production | Timer on the runbook screen and the commit dialog; docs tell authors to keep steps short |
| `VACUUM`, `CREATE INDEX CONCURRENTLY` cannot run inside a transaction | TRD Q1; must be answered before layer 3 |
| COMMIT typed into the editor bypasses the prod commit confirmation | Guardrail only; TRD Q2 |
| Wrong row from a cell edit | Prove the row or refuse; guard line; adversarial tests before `e` is bound |
| Typed `commit` becomes muscle memory | Production write mode is also unlocked by typing the connection name |
| Read mode mistaken for security | It is a guardrail. Use a read-only role for real protection |
| XLSX changes numbers or cuts long text | D7; refuse rather than truncate |
| OSC 52 clipboard silently fails (tmux, size limits) | Say "sent", never "copied"; file export always works |
| Sensitive data on disk (exports, runbook logs, history) | `0600` files, `0700` dirs, no SQL values in logs |
| Scope growth | Section 7 |

## 11. Decisions

| # | Question | Status |
|---|---|---|
| D1 | Every query in a transaction: reads too, or only from the first write? | **Decided** (layer 3): the transaction follows the mode. READ runs autocommit (the server refuses writes anyway, so there is nothing to commit and no lock is held); WRITE opens a transaction at the first statement. No SQL classification needed |
| D2 | Runbook: steps only from the file, or extra steps typed mid-runbook? | **OPEN** · Recommendation: file only; the log then matches a reviewable file |
| D3 | Runbook: can a check step block commit (`-- expect: 0 rows`)? | **OPEN** · Recommendation: not in the first runbook version; the commit dialog lists every step's command tag. Add once real runbooks show which checks recur |
| D4 | Runbook CSV loading (`-- load:` via pgconn `CopyFrom`) in the first version? | **OPEN** · Recommendation: a separate sub-layer after the core runbook works; the demo's example depends on it, so decide when the runbook gate opens (layer 11) |
| D5 | Passwords: env var / `~/.pgpass` only, or also typed in the TUI and kept in memory? | **OPEN** · Recommendation: env var and pgpass only (the demo form has only `password_env`) |
| D6 | Saved queries auto-run: always, or only reads? | **OPEN** · Recommendation: auto-run in READ mode (the server enforces read-only); in WRITE mode paste and ask, regardless of what the SQL looks like |
| D7 | XLSX library and number cells | **OPEN** · Recommendation: `excelize/v2` stream writer; numeric cells only when the value round-trips exactly, else text |
| D8 | `\copy` (client-side COPY to and from local files via pgconn `CopyFrom`/`CopyTo`): reverse the non-goal? | **OPEN** · Recommendation: yes, in layer 4, read-only direction (`\copy (query) to file`) first; `from file` needs write mode and follows D1 |
| – | Remove `pgterm run` | Decided |
| – | Step-by-step feature is named Runbook | Decided |
| – | Runbook is the last layer. Gate: the manual `BEGIN` / `SAVEPOINT` / COPY flow done in pgterm about five times on real changes, and a recurring pain named | Decided |
| – | Run key: `Ctrl+Enter`, with `Ctrl+r` as the fallback in every mode; `Enter` in normal mode from layer 2. Vim redo is not bound | Decided |
| – | `Ctrl+c`: layer 1 quits; from layer 3 it cancels a running query and behaves like `:q` when idle | Decided |
| – | Layer 1 connects read-only (`default_transaction_read_only=on`) | Decided |
| – | One config file, `config.toml`, pgcli-style (template with every option on first run); connections in it, no passwords in it | Decided |
| – | Tabs are the workspace (always kept, per connection); saved queries are the library (one `.sql` file each, global). The tab dot means "not saved as a query, or changed since" (Beekeeper's model) | Decided |
| – | Output keys: arrows and `hjkl`; vim modes only in the editor. NULL stays a dim `NULL`. `Ctrl+W` closes a tab | Decided |
| – | SQL highlighting: chroma v3 (MIT). Formatting: dimitri/sqlfmt (PostgreSQL licence, pure Go), output checked against the input | Decided |
| – | Editor: pgterm's own vim grammar in `internal/editor`; no embedded vim or neovim | Decided |
| – | Name `pgterm`, Apache-2.0, PostgreSQL 15–19 | Decided earlier |

Where another document must assume an answer to stay coherent, it says so and cites the decision ID.

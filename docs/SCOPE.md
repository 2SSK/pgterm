# pgterm: new scope (brief for the docs rewrite)

Date: 2026-12-05 · Status: agreed direction, decisions marked **OPEN** still need the owner.
UI spec: [`pgterm-demo.html`](pgterm-demo.html), an interactive mockup. Open it in a browser; the side panel lists the keys.

This file replaces the scope in PRD, TRD, App Flow, Design Brief, Backend Schema and Implementation Plan where they disagree.

## Goal

A quiet, vim-native PostgreSQL TUI where an SRE can look at data, fix it, and carry out a multi-step change
safely, without psql scripts, bash wrappers or a GUI.

## What changed from the current docs

| Change | Detail |
|---|---|
| **Removed: `pgterm run`** (F12) | No non-interactive mode. Remove `cmd/pgterm/cli.go`, `run.go`, `internal/exitcode` and the exit-code tables in the docs. Working across many databases is done interactively. |
| **New layout** | One screen: SQL editor on top (~70%), output below (~30%). Output can be toggled to full size. |
| **New: floating windows** | Connections, saved queries, live queries, export, cell edit, help, runbook. One open at a time, `Esc` closes. |
| **New: connection groups** | Connections are grouped (e.g. local, staging, prod), searchable by name, group or host, and added/edited/deleted from a form in the connections window. |
| **Changed: two config files** | `~/.config/pgterm/config.yaml` for settings; `~/.config/pgterm/connections.yaml` for connections, groups, SSH and advanced settings. |
| **New: live queries** | Window over `pg_stat_activity`: pid, user, state, age (ticking), wait, query. `c` cancels the query (`pg_cancel_backend`), `K` kills the session (`pg_terminate_backend`, with confirmation). |
| **Changed: saved queries** | Search by name or SQL; `Enter` pastes into the editor **and runs**. A saved query that writes asks first when the session is in write mode. Save the current query with a name; overwriting asks. |
| **Changed: export** | Four formats: Markdown, CSV, **XLSX (new)**, JSON. Save to a file or copy to the clipboard (not XLSX). |
| **Changed: cell editing** | Replaces the M6 editor-and-diff flow. `e` on a cell generates an `UPDATE` in the SQL editor with the current value and a guard line; the user edits the value and runs it. For `jsonb`, the user picks a key path first and gets a `jsonb_set` update. |
| **New: transactions by default** | Queries run inside a transaction, shown in the header with a timer. `:commit` / `:rollback`. See OPEN D1. |
| **New: Runbook** | A `.sql` file with `-- runbook:`, `-- database:` and `-- step:` markers. One transaction, a `SAVEPOINT` before each step. Keys: `n` next, `u` undo last step, `A` abort all, `C` commit (typed confirmation). Logged to a file. |
| **Kept** | Read mode by default and `:rw` (typed name on prod); vim keys; `$EDITOR` for long SQL; NULL distinct from empty; never log secrets; SSH via system `ssh`; PostgreSQL 15–19. |

## Features

| # | Feature | Key | Notes |
|---|---|---|---|
| F1 | Editor + output layout | `Ctrl+j` / `Ctrl+k` move between panes, `f` full-size output | Tabs across the top: one per open connection, `gt` / `gT` |
| F2 | Vim editor | `i`/`Esc`, `Enter` (normal) or `Ctrl+Enter` runs | Multiline SQL, line numbers, history |
| F3 | Result grid | `hjkl`, `gg`/`G` | NULL shown as a dim word, empty string as blank, truncation stated |
| F4 | Connections window | `Space c` | Groups, search, add/edit/delete form, SSH tunnel, sslmode, timeout, access, prod flag; connect status by layer |
| F5 | Read/write mode | `:rw`, `:ro` | Read-only by default; `access: write` required; prod needs the typed name |
| F6 | Transactions | `:commit`, `:rollback` | Header shows `TRANSACTION mm:ss` and `FAILED TRANSACTION` |
| F7 | Saved queries | `Space o` open, `Space s` save | Universal library under `~/.config/pgterm/queries/` |
| F8 | Live queries | `Space p` | Cancel vs kill; refuses to kill pgterm's own session |
| F9 | Export | `x` in output | md, csv, xlsx, json |
| F10 | Cell edit | `e` in output | Needs the table's primary key in the result; otherwise refused with the reason |
| F11 | Help | `?` | Lists every bound key; a test checks it |
| F12 | Runbook | `Space r` | Needs write mode and the matching database |

## Build order (each layer works end to end)

1. Layout: editor + output, one connection from `PGTERM_DSN`, run a query, show the grid. Reuse `internal/db` and `internal/render`.
2. Vim modes, pane switching, full-size output, transactions and `:commit`/`:rollback`, read/write mode.
3. Connections window, `connections.yaml`, groups, search, form, tabs.
4. SSH tunnels and advanced settings; connect status by layer.
5. Saved queries; export (md, csv, json, then xlsx).
6. Live queries.
7. Cell edit (plain columns, then `jsonb` key paths).
8. Runbook.
9. Hardening: PostgreSQL 15–19, fault injection, performance, help audit; release.

## Decisions

| # | Question | Status |
|---|---|---|
| D1 | Every query in a transaction: **reads too, or only from the first write?** Reads-too keeps a transaction open after a forgotten `select`, which blocks vacuum and can stall other sessions' DDL. | **OPEN** |
| D2 | Runbook: steps only from the file, or can extra steps be typed mid-runbook? | **OPEN** |
| D3 | Runbook: can a check step block commit automatically (e.g. `-- expect: 0 rows`)? | **OPEN** |
| D4 | Runbook CSV loading (`-- load:` via pgconn `CopyFrom`) in the first version? `COPY` was a non-goal. | **OPEN** |
| D5 | Passwords: env var / `~/.pgpass` only, or also asked in the TUI and kept in memory? | **OPEN** |
| D6 | Saved queries auto-run: always, or only reads? (Demo asks before running a write.) | **OPEN** |
| D7 | XLSX library choice and how numbers are written (text vs numeric cells). | **OPEN** |
| — | Remove `pgterm run` | Decided |
| — | Name for the step-by-step feature: Runbook | Decided |
| — | Two config files: `config.yaml` and `connections.yaml` | Decided |

## Constraints for the rewrite

- Keep the docs short, as they are now. The demo is the UI spec; don't redraw every screen in prose.
- Keep `[V]` / `[U]` evidence markers in the TRD; new claims (cancel, terminate, `CopyFrom`, XLSX) are `[U]` until tested.
- No employer names, hosts or data in examples.
- AGENTS.md applies: no backward compatibility, simplest design, grow in layers.

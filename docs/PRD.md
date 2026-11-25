# pgterm: Product Requirements Document (v0.1)

> **Status:** Draft for approval · **Date:** 2026-11-25
> **Module:** `github.com/2SSK/pgterm` · **Binary:** `pgterm`

| Document | Answers |
|---|---|
| **PRD** (this file) | What and why |
| [TRD](TRD.md) | How it must behave technically |
| [App Flow](APP_FLOW.md) | What happens, step by step |
| [Design Brief](DESIGN_BRIEF.md) | How it looks and which keys do what |
| [Backend Schema](BACKEND_SCHEMA.md) | Config, files, journal, catalog data |
| [Implementation Plan](IMPLEMENTATION_PLAN.md) | Build order |

## 1. Summary

**pgterm is a quiet, vim-native PostgreSQL shell for DevOps and SRE work, so you never open a GUI to look at or fix data.**

One screen: results above, a vim prompt below. Anything longer than a line, whether a query or a `jsonb` value, opens in your own `$EDITOR`.

## 2. Problem

- `psql` shows wide rows and JSON poorly and cannot edit a cell.
- `pgcli` has a good prompt, but fixing JSON still means hand-writing `jsonb_set`.
- GUI tools edit cells, but break the terminal workflow and need separate tunnel setup.

No user research is recorded beyond the author's own need. The beta must test it.

## 3. Principles

1. **One screen.** Everything else is a temporary overlay.
2. **Your editor, not ours.** `$VISUAL`, then `$EDITOR`. No built-in text editor beyond the prompt.
3. **Vim by default.** There is no second keymap.
4. **Read first.** Every session starts read-only; writing is a deliberate act.
5. **Never guess a row.** If the target cannot be proven, editing is refused.
6. **Say what happened.** Committed, not committed, or unknown.

## 4. Users

**Primary:** SRE or DevOps engineer with 5–30 databases, often behind bastions, who lives in a terminal and nvim.
**Secondary:** backend engineer in an incident who needs a query result they can paste.

## 5. User stories

- I connect by name, including through a bastion, and land at a prompt.
- I edit SQL at a vim prompt, or press `v` to write it in nvim and come back ready to run.
- I move through result cells with `hjkl` and open a JSON value in full.
- I press `e` on a `jsonb` cell, edit it in nvim, review a diff, and press `y`.
- If someone changed the value meanwhile, theirs is not overwritten and my text is kept.
- I open saved queries from a picker and edit the files in nvim.
- I yank a row or the whole result as Markdown.
- I run the same SQL from a script with `pgterm run`.
- I always see which database I am on and whether I can write.

## 6. Features

| # | Feature | Done when |
|---|---|---|
| F1 | Connections | Named YAML connections, direct or via system `ssh`; switch from a picker |
| F2 | Vim prompt | Insert and normal modes, history, multiline, documented motions |
| F3 | Query in editor | `v` or `\e` opens the buffer; saving returns it to the prompt; **it does not auto-run** |
| F4 | Result grid | Cell cursor, search, expanded view, NULL distinct from empty, truncation always stated |
| F5 | JSON view | Full `json`/`jsonb` value, pretty-printed, exact numbers |
| F6 | **JSONB edit** | `e` → editor → diff → `y`; provable rows only; conflict-safe; prior value recoverable |
| F7 | Read/write mode | Starts read-only; `:rw` unlocks connections that allow it |
| F8 | Saved queries | Nested `.sql` directory, picker, open in editor |
| F9 | Inspect | `\l`, `\dn`, `\dt`, `\d name`, `\x` |
| F10 | Completion | `Tab` completes keywords, tables, and columns by prefix |
| F11 | Copy and export | `y`/`Y` yank Markdown; `:w file.{md,csv,json}` |
| F12 | Non-interactive | `pgterm run` with stable output and exit codes |

### JSONB editing boundary

| v0.1 | Later |
|---|---|
| One cell, whole value | Path-level or bulk edits |
| Single-table query including the full primary key | Joins, CTEs, views, partitions, inheritance |
| Column type exactly `jsonb`, up to 1 MiB | `json`, arrays, domains (`json` is viewable) |
| SQL NULL → JSON; JSON `null` | Setting SQL NULL |
| Conflict refusal, text kept | Merge |
| Journal for manual recovery | `:undo` |

For anything outside this boundary, write the `UPDATE` yourself on a write-enabled session.

## 7. Non-goals

- Embedding vim or psql; general cell editing; a schema designer.
- Charts, dashboards, plugins, mouse support, themes.
- Context-aware SQL completion in v0.1.
- `COPY FROM STDIN` / `TO STDOUT`, `\copy`, query parameters, `\watch`.
- A tunnel daemon or local forwarded port.
- Databases other than PostgreSQL.

## 8. Success criteria

| Measure | Target |
|---|---|
| Start to first frame, before connecting | < 150 ms |
| 100 saved queries listed | < 300 ms |
| Rows or columns changed other than the one previewed (excluding server triggers/cascades) | 0 |
| Concurrent changes to the edited value overwritten | 0 |
| Beta users doing a week of normal SQL work without opening a GUI | 3 of 5 |

These are targets, not measurements.

## 9. Acceptance

- `VISUAL=nvim` and `EDITOR=nvim` work, as does an editor command with arguments such as `code --wait`.
- A failed editor exit leaves the prompt or cell unchanged.
- A write on a read-mode session fails unless the SQL itself overrides read-only.
- Two self-join cases ([TRD §6](TRD.md#6-jsonb-editing)) are refused for editing.
- No transaction or lock is held by an edit while the editor or diff is open.
- Losing the connection during commit reports neither success nor failure.
- `NO_COLOR` loses no information.

## 10. Risks

| Risk | Response |
|---|---|
| Wrong row updated | Prove identity or refuse; adversarial tests before the UI is reachable |
| Too many refusals | State the reason; use beta reports to choose what comes next |
| Read mode mistaken for security | It is a guardrail. Use a read-only database role for real protection |
| Sensitive data on disk | Private modes, documented leak paths, and cleanup |
| Scope growth | Section 7 |

## 11. Decisions in this draft

| Decision | Reason |
|---|---|
| Name is `pgterm` | Chosen by the owner |
| Licensed under Apache-2.0 | Chosen by the owner |
| Interactive shell replaces the report browser | Owner's stated purpose |
| Persistent session | `BEGIN`, `SET`, and temp tables must work as in pgcli |
| Writes allowed after `:rw` | A DevOps shell that cannot write sends users back to another tool |
| `y` after a diff; typed name only for `:rw` on `prod: true` | One strong gate, then low friction |
| Journal keeps old and new values | It is the only recovery source |
| Removed: auto-saved reports, `open-last`, `check`, browser opener, TUI file deletion | Not needed for this purpose; `:w` and `pgterm run` cover output |
| PostgreSQL 15–19 | Community-supported majors on this date |

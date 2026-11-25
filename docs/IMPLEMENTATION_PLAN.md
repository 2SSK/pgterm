# pgterm: Implementation Plan

Each milestone works end to end. Test first. No dates: capacity is unknown.

| # | Milestone | Exit check |
|---|---|---|
| M1 | **Run one query.** Module, CI, pinned deps, strict config, direct connection, `pgterm run`, Markdown, exit codes | Script gets correct output and codes |
| M2 | **Trust it.** Read mode, `--write`, lexer, limits, cancel, timeout, CSV/JSON | Limit and lost-write tests pass; cancel race resolved |
| M3 | **Use it daily.** TUI: prompt, vim modes, grid, history, persistent session, `v`/`\e` in editor, `:rw` | Author uses it for local work |
| M4 | **Reach everything.** ssh, TLS, connection picker, reconnect | Bastion e2e, including cancel |
| M5 | **Read everything.** JSON view, expanded view, search, yank, `:w`, saved queries, `\d` family, completion | **Shippable without editing** |
| M6 | **Edit JSONB.** (a) target proof, (b) apply and journal, (c) editor and diff | `e` stays unbound until (a) and (b) tests pass |
| M7 | **Harden.** PostgreSQL 15–19, fault injection, redaction, performance, help audit | All gates green |
| M8 | **Beta, then v0.1.** README, install, release | Success criteria reviewed |

M4 and M5 can swap. Editing depends on M3 and M5.

## First tasks (M1)

1. Approve these documents.
2. `go mod init github.com/2SSK/pgterm`; pin dependencies.
3. CI: format, lint, race tests, build.
4. Tests then code: config → exit codes → connect → execute → render → `run`.

## Spikes

| Before | Question | If no |
|---|---|---|
| M2 | Can a session safely survive a limit cancel? | Drain always; tell the user to add `LIMIT` |
| M3 | Is the prompt's vim subset small enough to own? | Reduce motions and rely on `v` |
| M4 | Does cancel work over ssh? | Close the session on cancel and say so |
| M4 | Can ssh failures be classified? | Show ssh's stderr |
| M6 | Do plan JSON shapes match across 15–19? | Refuse unknown shapes |

## Beta

About five SREs. Week 1: read only. Week 2: JSONB edits on non-production. Production edits only with zero wrong-row or overwrite defects. Collect refusal reasons, GUI fallbacks, and missing commands.

## Rollback

- **Immediate withdrawal:** wrong row, lost concurrent change, or false commit message.
- **User mitigation:** remove `access: write`; use a read-only role.
- **Release:** return to the previous tag. This does not revert data edits; recover them manually from the journal, which must not be cleaned up.
- **Other triggers:** leaked value or DSN, wrong exit `1`, incorrect rendering.

## Definition of done

Tests, lint, and race checks pass; coverage ≥ 80%; help matches keys; affected documents updated.

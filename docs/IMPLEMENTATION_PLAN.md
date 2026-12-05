# pgterm: Implementation Plan

Build order from [SCOPE.md](SCOPE.md). Each layer leaves a working TUI and adds one capability on top. Test first. No dates: capacity is unknown. A layer may not start while a decision it depends on is OPEN.

| # | Layer | Needs decided | Acceptance check |
|---|---|---|---|
| 1 | **Layout.** Delete `cmd/pgterm/cli.go`, `run.go`, their tests, `internal/exitcode`. Bubble Tea v2 app: editor (~70%) over output (~30%), one connection from `PGTERM_DSN`, statement splitter and current-statement highlight, run, grid. Reuse `internal/db` (extend `Result` with field metadata) and `internal/render` | – | `PGTERM_DSN=… pgterm` shows the screen; with two statements in the editor, only the one under the cursor is highlighted and runs; a query renders rows with NULL distinct from empty; an error shows SQLSTATE; teatest e2e in CI against PostgreSQL 18 |
| 2 | **Modes and transactions.** Vim normal/insert, line numbers, history, `$EDITOR`, `Ctrl+j`/`Ctrl+k`, `f`, header, `:rw`/`:ro`, transactions, `:commit`/`:rollback`, `Ctrl+c` cancel, limits | D1, Q1, Q2, Q8 | Write in READ is refused by the server; `:rw` then UPDATE shows `TRANSACTION mm:ss`; error shows `FAILED TRANSACTION`; `:rollback` restores; `VACUUM` behaves per Q1; limit truncation is stated |
| 3 | **Connections.** `config.yaml`, `connections.yaml`, connections window, groups, search, add/edit/delete form, tabs (`gt`/`gT`), prod typed name for `:rw`. Remove `PGTERM_DSN` from the app | – | Two tabs on different databases keep separate transactions; form rejects missing fields and duplicate names and writes `0600` atomically; `:q` asks if any tab has a transaction |
| 4 | **Reach.** ssh tunnel via `DialFunc`, sslmode, `sslrootcert`, connect timeout, status by layer, cancel over ssh | D5 | Bastion container e2e: connect, cancel a `pg_sleep`, kill ssh and see the layer named; `verify-full` fails cleanly against a server without TLS |
| 5 | **Saved queries and export.** `Space o`, `Space s`; export md, csv, json, then xlsx; clipboard | D6, D7, Q7 | Saved query search by name and SQL; write-mode run behaves per D6; exports are `0600`, never overwrite; CSV keeps NULL vs `""`; XLSX opens in LibreOffice with the agreed number rule and refuses > 32,767 chars |
| 6 | **Live queries.** `Space p`, ticking age, refresh, `c`, `K` | Q4, Q5 | Cancel stops a `pg_sleep` in another session and the session stays; kill ends it after confirmation; own session refused; refresh inside an open transaction shows fresh data |
| 7 | **Cell edit.** (a) target proof, (b) UPDATE text for plain columns, (c) `jsonb` key picker and `jsonb_set` | – | `e` stays unbound until (a) passes both traps and composite/quoted-key tests; guard catches a concurrent change (`UPDATE 0` message); NULL, `timestamptz`, numeric and jsonb guards match on PostgreSQL 15–19 |
| 8 | **Runbook.** (a) parse and validate, (b) BEGIN, savepoints, `n`/`u`/`A`/`C`, failure recovery, log, (c) `-- load:` if D4 | D2, D3, D4, Q6 | Example runbook runs end to end; `u` undoes only the last step; a failing step rolls back to its savepoint; `A` leaves no change; `C` needs typed `commit`; log has no SQL text; changed file mid-run is refused |
| 9 | **Hardening and release.** PostgreSQL 15–19 matrix, fault proxy (loss mid-transaction, mid-runbook, at commit), performance, help-key audit, README, install, release | – | All gates green; startup < 150 ms; 100 saved queries < 300 ms; help lists every bound key |

Layers 5 and 6 can swap. Layer 7 needs 2. Layer 8 needs 2 and 3.

## First tasks (layer 1)

1. Q3 is decided (run the highlighted statement under the cursor, or the selection). Owner answers D1, which blocks layer 2.
2. Delete the `pgterm run` code and its tests; CI stays green on `internal/db` and `internal/render` tests.
3. Add and pin Bubble Tea v2, bubbles v2, lipgloss v2, teatest.
4. Tests then code: `db.Result` field metadata → model update on run → grid view → main.

## Spikes

| Before layer | Question | If no |
|---|---|---|
| 1 | Does `bubbles/v2` `textarea` carry a small vim subset (modes, motions, line numbers) cleanly? | Own a minimal editor model; rely on `$EDITOR` for the rest |
| 2 | Is `Ctrl+Enter` delivered in common terminals and tmux with kitty keyboard enabled? | Document `Esc Enter` as the way to run |
| 2 | Can a session survive a limit cancel? | Always drain; tell the user to add `LIMIT` |
| 3 | Does `yaml.Node` round-trip keep comments and order in `connections.yaml`? | Form warns before first save that comments are dropped |
| 4 | Does cancel work over ssh? Can ssh failures be classified? | Close the session on cancel and say so; show ssh's stderr |
| 6 | Is `pg_stat_activity` frozen inside a transaction on 15–19? | If not, Q4 may use the tab's connection |
| 7 | Do plan JSON shapes match across 15–19? | Refuse unknown shapes |
| 8 | Does `CopyFrom` work inside a savepoint over ssh? | D4 stays out |

## Beta

About five SREs. Week 1: reads, saved queries, export, live queries on non-production. Week 2: cell edits and runbooks on non-production. Production writes only after zero wrong-row, overwrite, or false-commit-message defects. Collect refusal reasons, confirmation fatigue, transaction ages at commit, and fallbacks to psql or a GUI.

## Rollback

- **Immediate withdrawal:** wrong row in a generated UPDATE, a commit without its confirmation, a false "Committed." message, or a runbook that commits partially.
- **User mitigation:** remove `access: write`; use a read-only role.
- **Release:** return to the previous tag. Data already committed is not reverted; runbook logs show what ran and must be kept.
- **Other triggers:** leaked value, DSN or password in a log; NULL shown as empty; incorrect export.

## Definition of done

Tests, `gofmt`, `go vet`, `golangci-lint` and race checks pass; coverage ≥ 80%; help matches keys; affected documents and the demo updated together.

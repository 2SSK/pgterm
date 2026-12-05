# pgterm: Implementation Plan

Build order. Each layer leaves a working TUI and adds one capability on top. Test first. No dates: capacity is unknown. A layer may not start while a decision it depends on is OPEN.

| # | Layer | Needs decided | Acceptance check |
|---|---|---|---|
| 1 ✓ | **Run one query.** Bubble Tea v2 app: editor (~70%) over output (~30%), one connection from `PGTERM_DSN`, opened read-only (`default_transaction_read_only=on`). `Ctrl+Enter` runs the whole editor buffer; `Ctrl+r` also runs it, and a hint names `Ctrl+r` when the terminal reports no key disambiguation. One query at a time. Grid via `internal/render` rules; statements without rows show their command tag. `Ctrl+c` quits | – | `PGTERM_DSN=… pgterm` shows the screen; `select 1` renders a row with NULL distinct from empty; a write is refused by the server; a typo shows SQLSTATE and the next query works; two statements come back as a server error and the session stays usable; the run key is ignored while running; `Enter` and `q` only type into the editor; resize keeps the split |
| 2 ✓ | **Panes and vim.** Vim normal/insert, line numbers, `Enter` (normal) runs, statement splitter and current-statement highlight (Q3), `v`/`V` selection, `Ctrl+j`/`Ctrl+k`, `f`, header | – | With two statements, only the one under the cursor is highlighted and runs; a selection runs instead; panes switch; output toggles full size |
| 2b ✓ | **Editor and tabs.** No header; status bar band with mode, tabs, pending command, access mode; tokyonight theme by role (`internal/theme`). Vim grammar in `internal/editor` (buffer, motions, grammar, view in separate files): counts, `d`/`c`/`y` with motions and text objects (`iw aw i" i' i( i[ i{` and `a` forms), `f t F T ; ,`, `x X D C s S Y p P J r ~ u .`, yank flash. `:` command line; tabs with `:tabnew :tabclose :tabonly :tabn :tabp`, `gt gT {n}gt`; one query at a time across tabs | – | Grammar table tests against vim's documented behaviour; results land in the tab that ran them; the last tab cannot close; a running tab cannot close |
| 2d ✓ | **Sheet and pages.** Output as a sheet: row numbers, header rule, cell cursor (`hjkl 0 $ gg G Ctrl+d Ctrl+u`), sideways column scrolling, footer with count, time and position, the selected cell in full on the message line. Tab bar on top with named tabs (`:tabnew name`, `:tabname name`). Tabs saved per connection in `$XDG_STATE_HOME/pgterm/tabs/<user@host_port_db>.json` (`0600`, atomic), 1 s after the last change and on quit | – | Restart restores tabs, names, SQL and the current tab; a corrupt file stops start-up naming the file |
| 2e ✓ | **Polish** ([polish-proposal.html](polish-proposal.html)). Output sheet without rules: types in the header, stripes, full-width row band, right-aligned numbers, footer bar; ⏎ opens the cell (JSON pretty-printed), `x` record view, `y` copies the cell (OSC 52). Tab keys `Ctrl+T` `Ctrl+W` `Alt+←/→` or `Alt+h/l`, `Alt+1–9`. Saved queries as `.sql` files in `$XDG_CONFIG_HOME/pgterm/queries/` (global), `Ctrl+S` / `:w [name]` / `:w!`, the dot for "not saved as a query, or changed since", closing a dotted tab asks. SQL highlighting with chroma v3 (cached per statement: 0.4 ms per keystroke in 500 lines). `=` / `:fmt` formats with dimitri/sqlfmt, guarded: unchanged text and literals or the SQL stays as it was | – | Each checked in kitty against PostgreSQL 18 |
| 2c ✓ | **Settings and named connections.** `~/.config/pgterm/config.toml`, pgcli-style: written on first run with every option commented, read strictly ([Backend Schema §1](BACKEND_SCHEMA.md)). `[main]` theme, null_string, default_connection; `[editor]` relative_number, insert_escape; `[colors]` role overrides; `[connections.<name>]` url and password_command. `pgterm <name>` or `pgterm <url>`; passwords from PGPASSWORD, ~/.pgpass, password_command, then a prompt | – | A typo names the file and key; first run writes the template (`0600`); a named connection with password_command connects; NULL text and relative numbers follow the file |
| 3 ✓ | **Mode and transactions.** `:rw`/`:ro`, transactions, `:commit`/`:rollback`, `Ctrl+c` cancels a running query and acts as `:q` when idle | D1, Q1, Q2 | Write in READ is refused; `:rw` then UPDATE shows `TRANSACTION mm:ss`; error shows `FAILED TRANSACTION`; `:rollback` restores; `VACUUM` behaves per Q1; `Ctrl+c` cancels a `pg_sleep` and the session stays |
| 4a ✓ | **psql meta-commands** (`internal/meta`): `\l \d [name] \dt \dv \dm \di \ds \dn \df \du` with psql patterns (`*`, `?`, `schema.name`, `"Quoted"`), `+` accepted, `\x` toggles the record view. A backslash line is its own statement up to the newline; it never opens a transaction; patterns reach SQL only as quoted literals. `\c` waits for layer 5, `\copy` for D8 | – | Every generated query runs on PostgreSQL 18 in CI |
| 4 | **History, `$EDITOR`, limits.** (meta-commands done in 4a) `\l \dt \d name \dn \df \du \x` turned into catalog queries | Q8, D8 | History recalls; `$EDITOR` round-trips the buffer; limit truncation is stated; each meta-command matches psql's output columns |
| 5 | **Connections.** connections window (connections already live in `config.toml`; `pgterm <name>` works), groups, search, add/edit/delete form, each tab bound to a connection, `\c name`, prod typed name for `:rw`. Remove `PGTERM_DSN` from the app | – | Two tabs on different databases keep separate transactions; form rejects missing fields and duplicate names and writes `0600` atomically; `:q` asks if any tab has a transaction |
| 6 | **Reach.** ssh tunnel via `DialFunc`, sslmode, `sslrootcert`, connect timeout, status by layer, cancel over ssh | D5 | Bastion container e2e: connect, cancel a `pg_sleep`, kill ssh and see the layer named; `verify-full` fails cleanly against a server without TLS |
| 7 | **Saved queries and export.** `Space o`, `Space s`; export md, csv, json, then xlsx; clipboard | D6, D7, Q7 | Saved query search by name and SQL; write-mode run behaves per D6; exports are `0600`, never overwrite; CSV keeps NULL vs `""`; XLSX opens in LibreOffice with the agreed number rule and refuses > 32,767 chars |
| 8 | **Live queries.** `Space p`, ticking age, refresh, `c`, `K` | Q4, Q5 | Cancel stops a `pg_sleep` in another session and the session stays; kill ends it after confirmation; own session refused; refresh inside an open transaction shows fresh data |
| 9 | **Cell edit.** (a) target proof, (b) UPDATE text for plain columns, (c) `jsonb` key picker and `jsonb_set`. If time runs short, ship (b) without (c) | – | `e` stays unbound until (a) passes both traps and composite/quoted-key tests; guard catches a concurrent change (`UPDATE 0` message); NULL, `timestamptz`, numeric and jsonb guards match |
| 10 | **Hardening and release.** PostgreSQL 15–19 matrix, fault proxy (loss mid-transaction, at commit), performance, help-key audit, README, install, release | – | All gates green; startup < 150 ms; 100 saved queries < 300 ms; help lists every bound key |
| 11 | **Runbook (gated).** (a) parse and validate, (b) BEGIN, savepoints, `n`/`u`/`A`/`C`, failure recovery, log, (c) `-- load:` if D4 | Gate, D2, D3, D4, Q6 | **Gate:** the author has done the manual BEGIN / SAVEPOINT / COPY flow in pgterm about five times on real changes and can name the pain that recurs. Until then this layer does not start. Then: example runbook runs end to end; `u` undoes only the last step; a failing step rolls back to its savepoint; `A` leaves no change; `C` needs typed `commit`; log has no SQL text; changed file mid-run is refused |

Layers 7 and 8 can swap. Layer 9 needs 3. Until layer 10, integration tests run against PostgreSQL 18 only.

## First tasks (layer 1)

1. Remove `"q"` from the quit keys in `internal/tui/model.go`; only `Ctrl+c` quits.
2. Add the run key (`Ctrl+Enter`, `Ctrl+r`), the one-query-at-a-time rule, and the Update tests for run, result, error and resize.
3. Connect read-only; keep the command tag in `db.Result`.
4. View: 70/30 split, grid, error line, the `Ctrl+r` hint from `KeyboardEnhancementsMsg`.
5. `main.go`: load config, connect with the 5-second timeout, run the program. CI green before pushing.

## Spikes

| Before layer | Question | If no |
|---|---|---|
| 1 | Is `Ctrl+Enter` delivered in the author's terminal, and inside tmux with `extended-keys` on? | `Ctrl+r` is the run key there; the hint says so |
| 2 | Does `bubbles/v2` `textarea` carry a small vim subset (modes, motions, line numbers) cleanly? **Answered: no.** It can style a selection but not an arbitrary range, so it cannot draw the current statement. `internal/editor` is pgterm's own | Own a minimal editor model; rely on `$EDITOR` for the rest |
| 4 | Can a session survive a limit cancel? | Always drain; tell the user to add `LIMIT` |
| 5 | Can the connections form edit `config.toml` without losing the user's comments? (BurntSushi/toml does not round-trip comments) | Form appends new tables as text and edits only its own lines, or says comments are dropped |
| 6 | Does cancel work over ssh? Can ssh failures be classified? | Close the session on cancel and say so; show ssh's stderr |
| 8 | Is `pg_stat_activity` frozen inside a transaction on 15–19? | If not, Q4 may use the tab's connection |
| 9 | Do plan JSON shapes match across 15–19? | Refuse unknown shapes |
| 11 | Does `CopyFrom` work inside a savepoint over ssh? | D4 stays out |

## Own use

pgterm is a solo side project; the author's own use replaces a beta. Reads, saved queries, export and live queries on non-production first; cell edits on non-production next; production writes only after zero wrong-row, overwrite, or false-commit-message defects. Note refusal reasons, confirmation fatigue, transaction ages at commit, and every fallback to psql or a GUI.

## Rollback

- **Immediate withdrawal:** wrong row in a generated UPDATE, a commit without its confirmation, a false "Committed." message, or a runbook that commits partially.
- **User mitigation:** remove `access: write`; use a read-only role.
- **Release:** return to the previous tag. Data already committed is not reverted; runbook logs show what ran and must be kept.
- **Other triggers:** leaked value, DSN or password in a log; NULL shown as empty; incorrect export.

## Definition of done

Tests, `gofmt`, `go vet`, `golangci-lint` and race checks pass; coverage ≥ 80%; help matches keys; affected documents and the demo updated together.

# pgterm: design decisions

Why pgterm works the way it does: each decision, the reason, and what was
rejected. Keys are in [KEYBINDINGS.md](KEYBINDINGS.md), the files on disk in
[BACKEND_SCHEMA.md](BACKEND_SCHEMA.md), an example config in
[config.example.toml](config.example.toml), the build order in
[IMPLEMENTATION_PLAN.md](IMPLEMENTATION_PLAN.md).

How decisions are made ([AGENTS.md](../AGENTS.md)): the simplest thing that
fully works; grow in layers, each one working before the next; lean on
established libraries; no compatibility layers, so a replaced path is removed
(`password_command` was); decide for the long term.

## 1. Shape

- **One terminal program, one PostgreSQL session at a time.** Bubble Tea v2
  (the Elm architecture: model, update, view), lipgloss v2 for styles, pgx v5's
  low-level `pgconn` for the wire protocol. `pgconn`, not `pgx.Conn`, because
  pgterm needs text values exactly as the server sends them (NULL distinct
  from empty), command tags, and control of the protocol (row limit, COPY).
- **Packages by concern**, none knowing about the screen except `tui`:
  `editor` (vim over a buffer), `sqltext` (split, highlight, format), `meta`
  (psql commands), `db` (session), `connect` (targets, passwords, SSH),
  `config`, `secret` (keyring), `workspace` (tabs), `library` (saved
  queries), `history`, `export`, `theme`, `tui`.
- **Testing:** unit tests for every package; the database packages run
  against a real PostgreSQL (CI uses PostgreSQL 18); the statement splitter
  is fuzzed; the SSH tunnel is tested through an SSH server started inside
  the test.

## 2. The editor and its vim grammar

**Decision: pgterm's own editor, `internal/editor`, a vim subset written for
SQL.** There is no second keymap: vim is the only way to edit.

Rejected, and why:

| Option | Why not |
|---|---|
| bubbles `textarea` | Can style a selection but not an arbitrary byte range, so it cannot draw "this statement will run" bold with the others dim, nor syntax colours |
| Embed vim or neovim (`nvim --embed`, a vim-tiny binary) | A second program inside the TUI: its own terminal handling, startup, config, and a hard dependency on the user's machine. pgterm needs a few hundred lines of SQL, not all of vim |
| Port vim to a Bubble Tea library | Vim is enormous; most of it (windows, buffers, ex ranges, scripting) means nothing here |
| `$EDITOR` round-trip | Dropped once the built-in editor covered real editing |

The precedent is how editors that offer "vim mode" do it: VSCodeVim and
IdeaVim re-implement vim's grammar inside the host editor rather than
embedding vim. pgterm does the same, smaller.

**How it is built.** Four files, each one concern:

| File | Holds |
|---|---|
| `buffer.go` | The text: lines of runes, positions, spans; knows nothing about vim |
| `motion.go` | Motions (`w b e W B E 0 ^ $ gg G f t F T ; ,`, `h j k l`) and text objects (`iw aw iW aW`, quotes, brackets) |
| `vim.go` | The grammar: modes, counts, operators, dot-repeat, the register |
| `view.go` | Drawing: line numbers (absolute or relative), cursor line, selection, the statement highlight and syntax tokens |

**The grammar** is vi's: `[count] operator [count] motion-or-object`, where
the operators are `d` (delete), `c` (change), `y` (yank). `dw`, `c2w`,
`2d3w` (counts multiply: six words), `ci(`, and doubling an operator means
the whole line (`dd`, `cc`, `yy`). Everything else is a short command built on
the same pieces: `x` is `dl`, `D` is `d$`, `C` is `c$`, `s` is `cl`, `S` is
`cc`, `Y` is `yy`.

The details follow vim's own documentation, cited in the code where they
apply:

- **Motion kinds** (`:help exclusive`, `:help inclusive`, `:help linewise`):
  every motion is exclusive (`w`), inclusive (`e`, `f`) or linewise (`j`,
  `gg`), which decides how much an operator takes.
- **The exclusive-motion exception** (`:help exclusive`): when an exclusive
  motion ends at the start of a later line, it stops at the end of the line
  before, so `dw` on a line's last word does not join the lines.
- **`cw` acts like `ce`** (`:help cw`): changing a word keeps the space
  after it.
- **`J`** (`:help J`) joins lines with one space; **`.`** (`:help .`)
  repeats the last change, including text typed in insert mode;
  **`;` `,`** repeat the last `f` `t` `F` `T`.
- **`p` `P`** put charwise text after/before the cursor and linewise text
  below/above the line, as vim does.
- **`insert_escape`** (`jk`): two keys typed within a second in insert mode
  act as Esc, the common nvim mapping, built in because there is no vimrc.

Left out on purpose: registers other than the unnamed one, marks, macros,
ex ranges, search (`/`), and redo (`ctrl+r` is the run key). Each is easy to
add when it is missed in use.

`=` (and `:fmt`) formats the statement with `dimitri/sqlfmt`, and keeps the
result only if it is the same query (`sqltext.sameQuery` compares the token
streams); `u` undoes it.

**Tests** type key strings (`"d2w"`, `"ci("`, `"<esc>"`) into an editor and
check the text and the cursor, case by case.

## 3. SQL text

- **Statement splitting without a parser** (`sqltext.Split`): only what can
  hide a semicolon matters (strings, `E''` escapes, quoted identifiers,
  dollar quotes, line and nested block comments). A line starting with `\`
  is a psql meta-command up to the newline. Fuzzed for its invariants.
- **The statement under the cursor is what runs**, drawn bold with the rest
  dim: no guessing what `⏎` will send.
- **Highlighting** with chroma's PostgreSQL lexer, cached per statement so a
  500-line buffer stays fast to edit.
- **psql meta-commands** (`\l \d \dt \dv \dm \di \ds \dn \df \du \x`) are
  rewritten into the catalog queries psql itself sends (see `psql -E`), with
  psql's patterns (`*`, `?`, `schema.name`, `"Quoted"`) passed only as quoted
  literals. Tests run every generated query against a real server.

## 4. Safety: read-only first, transactions explicit

- **Every session starts read-only** (`default_transaction_read_only=on`):
  the server itself refuses writes (25006) until `:rw` / `space w`.
- **In WRITE, the first statement opens a transaction** (pgterm sends
  `BEGIN`); the bar shows `TRANSACTION mm:ss` until `:commit` or
  `:rollback`. Nothing is ever committed behind your back.
- **Statements that cannot run in a transaction** (`VACUUM`, `CREATE
  DATABASE`, …) never get that `BEGIN`, and are refused while one is open.
- **A typed `BEGIN`/`COMMIT` is followed**, not fought: pgterm reads the
  server's transaction status after every statement.
- **Quit, switching and closing refuse an open transaction**; `:qa!` quits
  anyway and the server rolls back.
- **`read_only = true` connections** refuse `:rw` (the bar shows `READ
  ONLY`), for production. Like the read-only session, it is a guardrail
  against accidents: a typed `SET` can still change the session. Real
  protection is a database role without write grants.
- **`ctrl+c` cancels** with PostgreSQL's cancel request on a separate
  connection (through the SSH tunnel too); the session stays usable.

## 5. Results

- **A sheet, like Beekeeper's**: types in the header, striped rows, a row
  band, numbers right-aligned, NULL a dim `NULL` (configurable) so it never
  looks like an empty string. The selected cell is always shown in full on
  the bottom line; `⏎` opens it (JSON indented), `x` shows one row as
  fields, `y` copies (OSC 52, so it works over SSH).
- **Row limit: the server stops** at `row_limit` (1000) rows. Researched:
  pgcli caps at 1000; DBeaver shows 200 with "fetch next page"; pgAdmin pages
  1000 at a time but still loads everything into memory; psql streams with
  `FETCH_COUNT`. pgterm sends the extended protocol by hand with `Execute`
  MaxRows = limit + 1, as JDBC's fetch size and psql's chunked mode do:
  - the SQL is never rewritten (no added `LIMIT`);
  - nothing is cancelled, so an open transaction stays healthy;
  - a write with `RETURNING` still runs to completion; only what is shown is
    cut (the server sends no command tag then);
  - memory stays bounded: 50 million streaming rows stop at 1000 in 0.07 s.

  The footer says `first 1000 rows · more not loaded`; `:all` runs again
  without a limit. A sort, or `generate_series` in `FROM`, still does its
  work first: no client can stop that early.
- **Column widths come from the first 1000 rows**: measuring every cell of
  250,000 rows took 10.6 s and froze the screen; 1000 take 50 ms. A wider
  value further down is cut with `…` like any long value.

## 6. Connections

- **Named connections live in `config.toml`**, pgcli-style, so they can be
  read, diffed and copied; `pgterm <name>` or `pgterm <url>` opens one.
- **Managed in pgterm too** (`space c`): a form with fields (name, host,
  port, user, password, database), a read-only switch, and two folding
  sections, **SSL** and **SSH tunnel**, the shape of Beekeeper's and
  TablePlus's forms. Pasting a `postgres://` URL into host fills every field.
- **SSL is libpq's URL parameters** (`sslmode`, `sslrootcert`, `sslcert`,
  `sslkey`), stored in the URL, so the URL alone describes the connection.
- **SSH tunnels run inside pgterm** (`golang.org/x/crypto/ssh`), not by
  starting `ssh -L`: no extra process, the same behaviour everywhere. Keys
  come from the ssh-agent or a key file; **the bastion's host key must
  already be in `~/.ssh/known_hosts`**: an unknown or changed key is
  refused, never accepted on its own. Database host names are resolved by
  the bastion. Trade-off: `~/.ssh/config` aliases and `ProxyJump` are not
  read.
- **Switching**: `\c dbname` (same server) and the window. Each named
  connection has its own tabs and history; switching saves the open tabs and
  brings the other connection's. A switch is refused while a query runs or a
  transaction is open.

## 7. Passwords

- **Never in `config.toml`.** A URL with a password is refused at load, so
  the file is safe to share or keep in git.
- **Order**: `PGPASSWORD`, then `~/.pgpass` (libpq's rules, applied by pgx),
  then the **system keyring**, then a prompt.
- **The keyring** (`zalando/go-keyring`: Secret Service on Linux, Keychain
  on macOS, Credential Manager on Windows), service `pgterm`, account = the
  connection's name. Written from the form or the password window; renamed
  and deleted with the connection. A missing or locked keyring is not fatal:
  the next source is tried.
- **The password window** opens when a switch is refused with 28P01 (wrong
  or missing password): `ctrl+r` shows what you type, and it can save to the
  keyring. A typed password is kept in memory for the session, so `\c` to
  another database does not ask again.
- **`password_command` was removed**: the keyring covers the need with less
  configuration.

## 8. Configuration

- **One TOML file**, `$XDG_CONFIG_HOME/pgterm/config.toml`, the pgcli way:
  settings and connections together. On first run pgterm writes a template
  with every option commented and explained, so the file documents itself.
- **Read strictly**: an unknown key, a wrong type or a bad value stops
  start-up with the line named. A typo never silently does nothing.
- **pgterm edits only its own lines**: saving a connection rewrites only its
  `[connections.<name>]` table (and its `.ssh` table). Comments and
  everything else stay byte-for-byte, because the TOML library cannot
  round-trip comments. The file is written atomically and loaded strictly
  again; if it would not load, the old file is put back.

## 9. Tabs, saved queries and history

Three kinds of SQL, kept apart on purpose (DataGrip's consoles vs files is
the closest model):

| | What | Where | Written |
|---|---|---|---|
| **Tabs** | Drafts: what you are working on | `$XDG_STATE_HOME/pgterm/tabs/<connection>.json` | Automatically, a second after each edit, and on quit |
| **Saved queries** | SQL kept on purpose, with a name | `$XDG_CONFIG_HOME/pgterm/queries/<name>.sql` | Only when you ask (`ctrl+s`, `:w`, `space s`) |
| **History** | Every statement that ran | `$XDG_STATE_HOME/pgterm/history/<connection>.jsonl` | As each run ends |

- **`~/.config` holds what you chose to keep** (worth putting in git);
  **`~/.local/state` holds what pgterm keeps for you** (safe to delete).
- **Tabs belong to a connection; saved queries are global**: a query is
  useful against staging and production alike.
- **Saved queries are plain `.sql` files**: open them in nvim, grep them,
  run them with `psql -f`. No database inside pgterm.
- **The `●`** on a tab means its text is not saved as a query, or changed
  since. It does not mean "you will lose this": tabs are always kept.
- **`ctrl+s` saves the whole tab** and links it to the file; **`space s`
  saves only the statement under the cursor** (or the selection) and leaves
  the tab unlinked, since the tab holds more.
- **History**: the text as typed (`\dt` stays `\dt`), the database, time,
  duration, and rows, command tag or error; never the results. Password
  statements are recorded too (the user's choice).
  - **Retention**: the newest `history_size` (10000) per connection.
  - **Rotation**: at start-up, a file a fifth over the size is rewritten
    atomically with the newest entries, so nothing slows down while you work.
  - A statement run several times in a row shows once, at its latest run.
  - One JSON line per run, appended: a crash loses at most that line, and a
    torn line is skipped on load.

## 10. Export

Researched: Beekeeper exports what is loaded (capped) and offers "Download
full results" that re-runs and streams; DataGrip's help says exporting a
result runs the query again; psql's `\copy` streams `COPY … TO STDOUT` into
a local file. pgterm has both, named for what they do:

- **`:export file.csv|.json|.md`** writes **the result shown**. A result cut
  at the row limit is exported cut, and the message says so.
  - CSV follows RFC 4180 the way `COPY … CSV` does: NULL is an empty field,
    an empty string is `""`.
  - JSON is an array of objects: numbers and booleans stay JSON numbers and
    booleans, `json`/`jsonb` stay JSON, NULL is `null`; a repeated column
    name (two tables' `id`) becomes `id_2` so no value is lost.
  - Markdown is a GitHub table: numbers right-aligned, `|` escaped, line
    breaks as `<br>`.
- **`\copy (query) to 'file' csv header`**, psql's syntax: the server streams
  **every row** with `COPY … TO STDOUT` straight into the file; memory stays
  flat. `ctrl+c` cancels. `\copy … from` (loading a file) is not supported
  yet: it writes, and needs its own design.
- **Files are safe**: private (`0600`), written to a temporary file and
  renamed into place (a cancelled export leaves nothing), and **never
  overwrite** an existing file (`:export!` does; `\copy` never does).

## 11. Live queries

Researched: pg_activity reads `pg_stat_activity` on its own connection every
2 s (by default) and cancels with `C`, terminates with `K`; pgAdmin's
dashboard and TablePlus's process list show the same view as a table.
Inside a transaction, `pg_stat_activity` is a snapshot taken at the first
read, so a busy or in-transaction session cannot watch the server reliably.

- **A live sheet, like the results**, not a list: one row per process, the
  columns `pid`, `type` (`backend_type`), `state`, `duration`,
  `transaction`, `query`, `wait`, `user`, `database`, `application`,
  `client`, `connected`. What a process is doing comes first so the query is
  on screen; the query column takes the rest of the line. Empty fields are
  blank, not `NULL`: these are not SQL values.
- **A second connection**, opened when the window opens and closed with it,
  to the same database with the same password (a password typed at start-up
  is kept in memory for this). It works while your own query runs: that is
  when you need it.
- **It refreshes itself every 2 s** while open; there is no refresh key. The
  selected process stays selected across refreshes.
- **Running and in-transaction sessions by default**; `tab` shows every
  process, idle sessions and the server's own (autovacuum, checkpointer,
  WAL writer, …). The oldest transaction comes first, so a forgotten
  `idle in transaction` sits at the top. This pgterm is marked `●` by its
  pid.
- **`c` cancels a query, `K` ends a session** (pg_activity's keys), each
  after a y/n question naming the pid: `pg_cancel_backend` and
  `pg_terminate_backend`. Your own session is refused (use `ctrl+c` or
  `:qa`). Signalling another role needs superuser or `pg_signal_backend`;
  the server's refusal is shown as is. Letters move and act in the sheet,
  so filtering is `/`, as in vim.
- **`⏎` views a cell in full; `t` copies a query into a tab**, e.g. to
  `EXPLAIN` it.

### How it works

**Opening** (`tui/activity.go`, `openActivity`). `space p` opens the window
at once and, off the update loop, asks the switcher for a second session
(`connect.Switcher.Monitor`): the current target, with the password the
session already used. A password typed at start-up is kept in memory for
this; nothing is written anywhere. Until the session is up, the window
says "Opening a second session…"; if it cannot open, it says why.

**Reading** (`db.Activity`). One query, sent as its own statement so it
never sees a transaction's snapshot:

```sql
SELECT pid, backend_type, usename, datname, application_name,
       host(client_addr) / client_hostname / 'local',
       state, wait_event_type || ': ' || wait_event, query,
       now() - query_start, now() - xact_start, now() - backend_start   -- as seconds
  FROM pg_stat_activity
 WHERE pid <> pg_backend_pid()                    -- not the watcher itself
 ORDER BY backend_type <> 'client backend',       -- client sessions first
          coalesce(xact_start, query_start, backend_start)  -- oldest first
```

Ages are computed by the server (`now() - …`), so the clock on this
machine does not matter. Fields another role may not see come back NULL and
are shown blank.

**Refreshing.** Each read ends by scheduling the next one 2 s later
(`tea.Tick`), so reads never overlap and a slow server simply refreshes more
slowly. Three guards keep it correct:

- a **generation number** (`gen`): closing and reopening the window starts
  a new generation, and a tick or result from an earlier one is ignored, so
  a closed window never refreshes;
- a **busy flag**: a refresh is skipped while a read or a signal is still
  using the second session, which must never run two statements at once;
- **the selected pid**: after each read the cursor goes back to the same
  process, wherever its row moved.

**Showing** (`activityRows`, `activityBox`). The rows are turned into a
`db.Result` and drawn by the same sheet as query results (`styles.grid`),
so moving, sideways scrolling, the cell window and copying behave the same.
The Active page keeps processes that are `active` or `idle in transaction`;
the All page keeps everything; `/` keeps rows containing the text in any
column. The query column is widened to the rest of the line
(`queryRoom`). The footer is replaced by
`N processes · live, every 2s · ● this pgterm · row r of n`, and this
pgterm's own session is found by comparing pids with the main session
(`db.PID`).

**Signalling** (`sendSignal`). `c` and `K` first ask y/n in the bottom
border; any key but `y` keeps the process. Then the second session runs
`SELECT pg_cancel_backend(pid)` or `SELECT pg_terminate_backend(pid)`.
`false` means the process was already gone; an error (not allowed) is shown
as the server wrote it. The list is read again right after.

**Closing.** `esc` or `q` closes the window and the second session; the
generation moves on, so any read still in flight is dropped when it
returns.

**Tested** in three places:

- `db/activity_test.go`, against a real server: a second session runs
  `pg_sleep(30)`; the watcher lists it (and never itself), sees the
  server's own processes (the checkpointer), cancels it (57014, and the
  session is still usable), then terminates it (the session is gone);
- `tui` tests with a fake monitor: the columns and pages, the filter, the
  y/n questions, refusing this pgterm's own session, the cell window, `t`,
  stale ticks being ignored, closing the second session, and the
  empty and "no second session" states;
- by hand in a terminal, with two sessions started from psql (an
  `idle in transaction` and a long `pg_sleep`): listed, ages ticking,
  ended with `K`, cancelled with `c`.

## 12. Floating windows

- **One window component for every list** (connections, databases, saved
  queries, history, live queries, keys), quiet like lazygit's: the title and filter in the
  top border, the keys and an `n of m` count in the bottom border, nothing
  but rows inside, a detail line under a rule.
- **A fixed 80% × 80% of the terminal** (within 56–180 × 12–50), never sized
  by its rows, so it does not jump while you filter and leaves room for long
  SQL in queries and history.
- **Type to filter, always**; navigation is arrows and `ctrl+j`/`ctrl+k`, so
  `ctrl+n`, `ctrl+e`, `ctrl+x` stay free for new, edit, delete.
- **`?` lists every key**, right-aligned in groups, with a line of detail,
  searchable; a test keeps it and [KEYBINDINGS.md](KEYBINDINGS.md) in step.

## 13. Not yet, or not at all

- **Not yet:** editing a
  cell into an `UPDATE`, `\copy … from`, xlsx export, connection groups, a
  frozen first column for wide results, the runbook (gated last).
- **Not at all:** embedding vim or psql, a schema designer, charts, plugins,
  mouse support, a second keymap.

## References

- Vim's documentation: `:help motion.txt` (exclusive, inclusive, linewise),
  `:help change.txt` (operators, `cw`, `J`), `:help repeat.txt` (`.`),
  `:help visual.txt`.
- PostgreSQL protocol: [Message flow, extended query](https://www.postgresql.org/docs/current/protocol-flow.html#PROTOCOL-FLOW-EXT-QUERY)
  (`Execute` row limit, `PortalSuspended`), [COPY](https://www.postgresql.org/docs/current/sql-copy.html),
  [psql](https://www.postgresql.org/docs/current/app-psql.html) (`\copy`, `FETCH_COUNT`, `-E`).
- Row limits elsewhere: [pgcli config](https://www.pgcli.com/config),
  [DBeaver result set navigation](https://dbeaver.com/docs/dbeaver/24.3/Navigation/),
  [psql FETCH_COUNT in chunked mode](https://postgresql.org/message-id/E1rtGf6-000t9y-TP%40gemulon.postgresql.org),
  [pgAdmin server-cursor discussion](https://postgresql.org/message-id/CA%2BOCxoyOroo%3Dv5ptoUoM-cEY_5cvQWnsLoKoTYvFEbF%3D-hTpcw%40mail.gmail.com).
- Export elsewhere: [Beekeeper data export](https://docs.beekeeperstudio.io/user_guide/data-export/),
  [DataGrip export](https://www.jetbrains.com/help/datagrip/export-data.html).
- Libraries: [Bubble Tea](https://github.com/charmbracelet/bubbletea),
  [pgx](https://github.com/jackc/pgx), [chroma](https://github.com/alecthomas/chroma),
  [sqlfmt](https://github.com/dimitri/sqlfmt), [BurntSushi/toml](https://github.com/BurntSushi/toml),
  [go-keyring](https://github.com/zalando/go-keyring), [x/crypto/ssh](https://pkg.go.dev/golang.org/x/crypto/ssh).

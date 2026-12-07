# pgterm: design decisions

Why pgterm works the way it does: each decision, the reason, and what was
rejected. Keys are in [KEYBINDINGS.md](KEYBINDINGS.md), every option in
[config.example.toml](config.example.toml), the files pgterm writes in
[§16](#16-files-on-disk).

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

`space ff` (also `=` and `:fmt`) formats the statement with `dimitri/sqlfmt`, and keeps the
result only if it is the same query (`sqltext.sameQuery` compares the token
streams); `u` undoes it.

**Insert mode** keeps vim's `ctrl+w` (delete the word before the cursor)
and `ctrl+u` (delete to the line's start), so the tab keys `ctrl+t` and
`ctrl+w` act only outside insert mode.

**Leader keys, from the author's Neovim.** `space` is the leader, as
`<leader>` in a Neovim config, and the defaults copy the author's: `space w`
saves, `space q` closes the tab (as `<leader>q` quits a window there),
`space to`/`space tx` open and close a tab, `H`/`L` switch tabs (shift+h/l
there; vim's screen-top/bottom motions are not in pgterm), `?` lists the
keys, and
which-key-style groups gather the rest: `f` find (`fq` saved queries, `fh`
history, `ff` format), `e` explore (`ee` connections), then `r` runbooks
`a` live queries (processes), and `m` read/write. After `space` a box
above the bottom line lists what can follow, in as many columns as fit, as
Neovim's which-key does; `esc` cancels. One table (`tui/leader.go`)
drives both the keys and that box. **READ/WRITE is `space m`, not
`space w`**: `space w` once allowed writes, and a Neovim hand types it to
save, so the toggle moved to a key with no habit behind it; `:rw` and
`:ro` say it in words. Either way the bar says `READ` or `WRITE`, a
`read_only` connection refuses, and the mode changes only with no
transaction open.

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
  the server itself refuses writes (25006) until `:rw`.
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
- **Scrolled sideways, the first column stays pinned** on the left, after a
  thin `│`, so every row keeps its identity (usually an id) while you read
  columns further right; DataGrip and DBeaver let you pin columns by hand,
  pgterm pins the first one automatically. It is capped at 20 characters
  while pinned so a wide first column cannot crowd out the rest. The live
  queries sheet gets it too (the pid stays).
- **Column widths come from the first 1000 rows**: measuring every cell of
  250,000 rows took 10.6 s and froze the screen; 1000 take 50 ms. A wider
  value further down is cut with `…` like any long value.

## 6. Connections

- **Named connections live in `config.toml`**, pgcli-style, so they can be
  read, diffed and copied; `pgterm <name>` or `pgterm <url>` opens one.
- **Managed in pgterm too** (`space ee`): a form with fields (name, host,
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
- **Groups** (`group = "production"`), like TablePlus's groups and
  DBeaver's folders: the connections window lists ungrouped connections
  first, then each group under a `── group` heading, names in order. The
  form has a group field. Marking production itself is `read_only`; a
  per-connection colour (TablePlus's tags, DBeaver's connection types) is
  not added until it is missed.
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
| **Saved queries** | SQL kept on purpose, with a name | `$XDG_CONFIG_HOME/pgterm/queries/<name>.sql` | Only when you ask (`space w`, `ctrl+s`, `:w`, `:ws`) |
| **History** | Every statement that ran | `$XDG_STATE_HOME/pgterm/history/<connection>.jsonl` | As each run ends |

- **`~/.config` holds what you chose to keep** (worth putting in git);
  **`~/.local/state` holds what pgterm keeps for you** (safe to delete).
- **Tabs belong to a connection; saved queries are global**: a query is
  useful against staging and production alike.
- **Saved queries are plain `.sql` files**: open them in nvim, grep them,
  run them with `psql -f`. No database inside pgterm.
- **The `●`** on a tab means its text is not saved as a query, or changed
  since. It does not mean "you will lose this": tabs are always kept.
- **`space w` (or `ctrl+s`, `:w`) saves the whole tab** and links it to
  the file; **`:ws name` saves only the statement under the cursor**, and
  `space w` in visual mode only the selection, leaving the tab unlinked,
  since the tab holds more.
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
  - **Excel (`.xlsx`)**, written with
    [excelize](https://github.com/qax-os/excelize)'s streaming writer, so a
    large result is not built in memory. Values keep their meaning:
    - numbers become Excel numbers only while Excel can hold them exactly
      (15 significant digits); longer ones, like 19-digit ids or wide
      `numeric`s, stay **text** so they are never silently rounded;
    - booleans are TRUE/FALSE; NULL is an empty cell;
    - dates, timestamps and everything else are the text the server
      printed, so Excel never reinterprets a time zone or a date format;
    - text is always text, **never a formula**, even when it starts with `=`;
    - a value longer than Excel's 32,767 characters is cut, and the message
      says how many were cut (`.csv` keeps them whole); a result over
      Excel's 1,048,576 rows is refused;
    - one sheet, `result`, with a bold header row that stays frozen and
      columns sized from the first rows.

    The library adds about 8.6 MB to the binary (21.4 → 30.0 MB before
    stripping debug symbols): the price of not hand-writing the xlsx
    format.
- **`\copy (query) to 'file' csv header`**, psql's syntax: the server streams
  **every row** with `COPY … TO STDOUT` straight into the file; memory stays
  flat. `ctrl+c` cancels.
- **`\copy table from 'file' csv header`** loads a file, streamed to
  `COPY … FROM STDIN` (pgconn's `CopyFrom`), so a large file is never held
  in memory. It writes, so it follows pgterm's rules rather than psql's
  autocommit:
  - a **READ** session is refused by the server (25006);
  - in **WRITE**, pgterm opens the transaction first, as for any statement,
    and shows `COPY n · loaded <file> · :commit keeps it, :rollback undoes
    it`; nothing is kept until you `:commit`;
  - a bad row ends the load with the server's error, and the transaction is
    `FAILED` until `:rollback`;
  - a missing file, or a folder, is refused before anything is sent;
  - `from` a `(query)`, `stdin` or a `program` is refused: files and tables
    only.

  Tested live: NULL (an empty field) and an empty string (`""`) stay
  apart, CSV quoting is undone, a bad row fails the transaction, and a
  read-only session refuses it.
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

**Opening** (`tui/activity.go`, `openActivity`). `space a` opens the window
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

## 12. Editing a cell

Researched:

- **pgAdmin** lets a result be edited only when its columns come from one
  table and include all of its primary key; computed, renamed or repeated
  columns are locked; edits wait for **Save Data Changes**.
- **TablePlus** keeps GUI edits pending, shows the generated SQL in **Code
  Review**, and changes the database on **⌘S**.
- **DataGrip** edits a local copy, previews the DML, and **submits** it,
  optionally into a manual transaction.
- **DBeaver** needs a primary or unique key, or a "virtual key" (with "use
  all columns" as a shortcut its own documentation warns may change several
  rows).

The common ground: prove the row, and show the SQL before anything changes.
pgterm does both, and reuses its own safety instead of adding a second
commit system.

### Decisions

- **An edit becomes SQL in the editor, never a silent write.** `e` on a cell
  writes an `UPDATE` into the **edits** tab and puts the cursor on it. The
  "preview" is the editor; the "commit" is the transaction you already
  know: a READ session refuses it, `:rw` allows it, it runs inside a
  transaction, `:commit` or `:rollback` ends it, and `read_only`
  connections refuse it.
- **Only a proven row is editable** (pgAdmin's rule, made exact). **A table
  without a primary key is never editable**: no "all columns" guess.
- **The value you saw is part of the `WHERE`**, so a row changed by someone
  else since you loaded it is not overwritten: the `UPDATE` changes 0 rows.
- **An edit must change exactly one row.** pgterm checks the command tag
  after the run and says so if it is not `UPDATE 1`, while the transaction
  is still open.

### How it works

**1. Where each column came from** (`db.Result.Sources`). The server's
row description gives, for every result column, the oid of the table it
came from and its column number, or zero for anything computed. pgterm
keeps them with every result. Probed on a real server:

| Query shape | The server reports | So |
|---|---|---|
| `amount * 2` | nothing | read-only |
| a view | the view, not the table under it | refused by kind |
| a CTE or subquery | the real table | editable |
| `UNION` | nothing | read-only |
| a self-join | the same table and column twice | ambiguous: refused |
| `o.id AS order_id` | the real column | matched by number, not name |

**2. The catalog** (`db.Tables`). When you press `e`, one query reads, for
the tables in the result: the kind (`relkind`), the primary-key columns
(`pg_index.indisprimary`), and each column's name and whether it is
generated. Names come back through `quote_ident`, so keywords and odd
names (`"Order Items"`, a column called `select`) are quoted by the server.

**3. The proof** (`edit.Check`, a pure function). A cell is editable when:

- its column comes from an ordinary or partitioned table (not a view,
  materialized view or foreign table);
- the table has a primary key, and every key column is in the result
  **exactly once** (none missing: "the result lacks …"; one twice: "a
  self-join?");
- the column itself is in the result once, is not generated, and is not
  part of the key (the key identifies the row; changing it is a deliberate
  `UPDATE` of your own).

Each refusal is a sentence that says what to change, e.g. "the result lacks
public.customers's primary key column id: add it to the SELECT".

**4. The edit box.** It shows `table.column · key value` and the current
value. `ctrl+n` sets NULL (so the text `NULL` and SQL NULL never mix);
typing replaces it. An unchanged value writes nothing.

**5. The UPDATE** (`edit.Update`):

```sql
-- pgterm edit: expects 1 row; the last condition is the value you saw
UPDATE ONLY public.orders
   SET status = 'refunded'
 WHERE id = '7'
   AND status::text IS NOT DISTINCT FROM 'paid';
```

- **`ONLY`** for an ordinary table, so an inheritance child's row with the
  same key is never touched; not for a partitioned table, whose key is
  unique across partitions.
- **Values** are quoted as PostgreSQL's `quote_literal` does: quotes
  doubled, and an `E''` string with doubled backslashes when there is a
  backslash, so the text means the same whatever
  `standard_conforming_strings` is. The server turns the literal into the
  column's type, as it would for any typed literal.
- **The guard** compares `column::text` with the value as the server printed
  it, which works for every type, `json` included (it has no `=`), and
  `IS NOT DISTINCT FROM` matches a NULL you saw.
- **A NULL key** (a row from the empty side of an outer join) has no row to
  edit, and is refused.

**6. The edits tab.** Each `UPDATE` is appended to a tab named `edits`
(created next to the current one), and the cursor is put on it, so `⏎` runs
exactly that statement. Several edits collect there; select them to run
them together.

**7. The check after the run.** A statement starting with the
`pgterm edit: expects 1 row` line that ends with a tag other than
`UPDATE 1` gets a message: `UPDATE 0` means the row changed or went away
since you loaded it; more than 1 means `:rollback` (while the transaction is
open).

**Tested:**

- `edit` unit tests for every trap: computed, view, no key, a missing or
  partial composite key, a self-join, a column twice, a key column, a
  generated column, a join with and without the other table's key, quoting,
  `ONLY`, NULL in and out, an unchanged value, an outer join's missing row;
- `edit` live test on a real server, in a transaction rolled back: quotes,
  backslashes, unicode, `json`, `jsonb`, `timestamptz`, `bytea` and a
  30-digit `numeric` round-trip exactly, each `UPDATE` changes 1 row, and a
  row changed meanwhile is left alone (`UPDATE 0`);
- `db` live test for the catalog lookup: composite key, quoted names, a
  generated column, a table without a key, a view;
- `tui` tests: `e` → window → edits tab with the cursor on the `UPDATE`, a
  second edit below the first, refusals with their reason, unchanged values,
  and the warning after `UPDATE 0` or `UPDATE 3`.

### One key of a jsonb value

pgAdmin's JSON editor changes keys in a tree but saves the whole value;
DataGrip's docs describe a tree for viewing, and SQL (`jsonb_set`) for
changing a key. Writing the whole document back has a cost: two people
changing different keys of the same row overwrite each other. So on a
`jsonb` cell pgterm changes only the key you chose.

- **The picker** (`e` on a `jsonb` cell) lists `(whole value)` and every
  place in the document, in its order: object members and array elements,
  nested ones after their parent, shown as `ship.city`, `tags[1]`, with
  their JSON. The document is read into an ordered tree (`edit.Nodes`), so
  keys keep the order the server printed them in, and numbers keep their
  text (`1.50` stays `1.50`).
- **The value** is JSON: what you type is used as it is when it is valid
  JSON, and as a string otherwise (`app` → `"app"`); `ctrl+n` sets JSON
  `null`, not SQL NULL.
- **The UPDATE** sets that place only, and guards that place only:

  ```sql
  UPDATE ONLY public.orders
     SET meta = jsonb_set(meta, ARRAY['channel'], '"app"'::jsonb)
   WHERE id = '7'
     AND meta #> ARRAY['channel'] IS NOT DISTINCT FROM '"web"'::jsonb;
  ```

  `jsonb_set` applies to the document as it is in the database when the
  UPDATE runs, so a change someone made meanwhile to **another** key is
  kept; a change to **the same** key makes it change 0 rows. The path is a
  `text[]` of quoted literals, so a key like `odd,key"` is just a key.
- **`ctrl+x` removes** the place with `#-`, guarded the same way.
- A NULL document has no keys: it is edited as a whole.

Tested live: a key set while another key changed meanwhile (both kept), the
same key changed meanwhile (`UPDATE 0`), a nested key, an array element
replaced by an object, a key with a comma and a quote, and removing an
element.

## 13. Floating windows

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
- **Text boxes delete words as shells do.** bubbles' text input breaks
  words only at spaces, so `alt+backspace` in a URL or a path (no spaces)
  took the whole line. Every text box goes through one helper,
  `updateInput`, where a word is letters, digits and `_` (readline's
  rule): `alt+backspace`/`ctrl+w` deletes the separators before the cursor
  and the word before them, `alt+d` the next word. Hidden passwords too:
  the user typed them.

## 14. Runbooks

A multi-step change, written down first and run by hand one step at a
time: stage a table, load a file, update, check, then commit or abort.

- **Nothing quite like it elsewhere.** psql runs a script in one
  transaction (`--single-transaction`) and can set a hidden savepoint per
  statement (`ON_ERROR_ROLLBACK`); DBeaver and DataGrip run scripts with an
  error policy (stop and roll back, stop and commit, ignore); notebooks run
  cells one at a time, each on its own; migration tools (Flyway, Liquibase,
  Bytebase) keep reviewed files and a record but run all or nothing.
  pgterm's runbook takes the stepping of a notebook, psql's savepoints and a
  migration tool's file and log.
- **The file is the plan** (`-- runbook:`, `-- database:`, optional
  `-- group:`, `-- step:` …; the format is below).
  It is validated whole before anything is sent: steps cannot hold
  `BEGIN`/`COMMIT`/`ROLLBACK`/`SAVEPOINT`/`RELEASE`, statements that cannot
  run in a transaction, or psql meta-commands; a `-- load:` file must exist.
  Its SHA-256 goes in the log, and a change on disk mid-run is refused.
- **Where it may run**: the session must be WRITE with no transaction open;
  `current_database()` must equal `-- database:`; and when the file names
  `-- group: production`, the connection's group must too, since a database
  name alone does not tell a local `app` from production's.
- **One transaction, a savepoint per step.** `BEGIN` at start; each step
  runs inside `SAVEPOINT s<n>`. A failing step is rolled back to its
  savepoint automatically (`ROLLBACK TO` + `RELEASE`), so it alone is
  undone and can be fixed and run again; `u` does the same to the last done
  step. `A` rolls back everything.
- **Commit is typed.** `C` works only when every step is done, lists each
  step's command tag and how long the transaction has been open, and needs
  the word `commit`. The commit intent is written to disk (fsync) before
  `COMMIT` is sent. A `COMMIT` the server answers with `ROLLBACK` is
  reported as nothing saved, never as committed; a connection lost during
  `COMMIT` is logged `unknown`.
- **Steps come only from the file**, so the log plus the file's hash
  is the record of what ran. **No `-- expect:` checks yet**: a check
  step's result is shown, and you read it before `C`. **`-- load:` is in**
  using the same streaming `CopyFrom` as `\copy … from`.
- **Nothing else runs meanwhile.** The transaction belongs to the session,
  so while a runbook is open only its keys work: no typing, no `:` line, no
  tab switching. Results can still be read (`ctrl+j`).
- **The log** is JSON Lines in `~/.local/state/pgterm/runbooks`, `0600`:
  step names, command tags, SQLSTATEs, timings, the hash. Never SQL text,
  values or error details.
- Tested live: a failed step rolled back alone, undo of a load, abort
  undoing a `CREATE TABLE`, commit, a `COMMIT` answered with `ROLLBACK`,
  a file changed mid-run, and a log holding no SQL or values.

- **Written in pgterm too.** A runbook opens in a tab linked to its file,
  as a saved query does (`ctrl+e` in the list); `space w`, `:w` and
  `ctrl+s` write the file back and then check it with the same parser a
  start uses, so the message says "3 steps, ready to run" or the line that
  would stop it. A broken file still saves: half-written is normal. A new
  one (`ctrl+n`, `:runbook name`) starts from a template that names the
  current database and never replaces a file. A runbook whose tab has
  unsaved changes does not start: the log's hash must name what is on
  disk. The link is kept with the tabs.

### The runbook file

```sql
-- runbook: Backfill product codes
-- database: app
-- group: production

-- step: create stage table
create temp table stage (sku text primary key, code text) on commit drop;

-- step: load codes.csv
-- load: codes.csv -> stage (csv, header)

-- step: apply update
update products p set code = s.code
  from stage s
 where p.sku = s.sku and p.code is distinct from s.code;

-- step: check no nulls left
select sku from products where code is null;
```

| Marker | Rule |
|---|---|
| `-- runbook: <name>` | Required, once, before the first step; the name in the list |
| `-- database: <name>` | Required, once, before the first step; must equal `current_database()` |
| `-- group: <name>` | Optional, once, before the first step; the connection's `group` must equal it |
| `-- step: <name>` | Starts a step that runs to the next step or the end of the file; names unique |
| `-- load: <file> -> <table> (options)` | Streams the file into the table with `COPY … FROM STDIN`; the path is relative to the runbook; options are COPY's (`csv`, `header`, `delimiter ';'`); a step holds either SQL or one load |

- Markers are full-line comments at column 0; anything else in a step is
  SQL, one or more statements. Before the first step only markers and
  comments are allowed.
- Temp tables should be `on commit drop`, or a second run in the same
  session fails with "already exists".

### The runbook log

One JSON Lines file per run; the commit intent is on disk before `COMMIT`
is sent.

```json
{"v":1,"at":"2026-12-06T11:14:14Z","event":"start","runbook":"Fix customer countries","file":"…/fix-countries.sql","sha256":"7f40…","connection":"local","database":"testdb","user":"ssk"}
{"v":1,"at":"2026-12-06T11:14:19Z","event":"step","n":1,"name":"stage the fixes","tag":"CREATE TABLE","ms":7}
{"v":1,"at":"2026-12-06T11:14:20Z","event":"step_error","n":2,"name":"load fixes.csv","ms":1,"sqlstate":"23505"}
{"v":1,"at":"2026-12-06T11:14:34Z","event":"undo","n":4,"name":"check"}
{"v":1,"at":"2026-12-06T11:15:40Z","event":"commit_intent","open_ms":86000}
{"v":1,"at":"2026-12-06T11:15:40Z","event":"end","result":"committed"}
```

`result` is `committed`, `rolled_back` (aborted, a refused commit, or the
session ended) or `unknown` (the connection was lost during `COMMIT`); no
`end` line also means unknown.

## 15. Completion

pgcli's kind of completion, built in, rather than a language server.

- **Why not an LSP.** Supabase's Postgres Language Server adds syntax and
  type errors, but it is a separate binary that needs its own database
  connection, so pgterm would have to hand it credentials, and its docs
  recommend a local database (it prepares statements for type checking).
  That does not fit SSH-tunnelled production connections. pgcli's approach
  needs only the catalog.
- **The catalog** (`db.Catalog`): every relation the user may use with its
  columns and types, every function name, and the search path, read from
  `pg_catalog` (never `pg_toast` or other sessions' temp schemas), with
  names in the server's `quote_ident` form so an inserted name is always
  valid. It is read on a **second session**, as live queries are, so it
  never runs inside the user's transaction or waits behind their query. It
  is read at start, after a switch, and again after DDL (`CREATE`,
  `ALTER`, `DROP`, …) once it is visible: at once outside a transaction,
  at its end inside one.
- **What fits at the cursor** (`internal/complete`): a small lexer that
  knows strings, quoted names, dollar quotes and comments (nothing is
  offered inside them), the statement around the cursor, and the tables it
  names after `FROM`, `JOIN`, `UPDATE`, `INTO` with their aliases, even
  when written after the cursor. The word before decides: tables and
  schemas after `FROM`/`JOIN`; the statement's columns and functions after
  `SELECT`, `WHERE`, `ON`, `SET`, an operator or `(`; a comma looks back
  to its clause; `alias.` gives that table's columns, `schema.` that
  schema's relations; keywords elsewhere, in the case being typed. Matches
  starting with the typed text come first, then those containing it; the
  server's own objects (`pg_catalog`) only by prefix, since they are many.
  The lexer is fuzzed.
- **The list** opens by itself in insert mode, with blink.cmp's keys as in
  the author's Neovim: `ctrl+j`/`ctrl+k` move, `⏎` or `tab` accepts,
  `ctrl+e` hides it for the word. Accepting is part of the insert, so one
  `u` takes it back with the rest.

## 16. Files on disk

`<config>` is `$XDG_CONFIG_HOME/pgterm`, else `~/.config/pgterm`; `<state>`
is `$XDG_STATE_HOME/pgterm`, else `~/.local/state/pgterm`. Folders pgterm
creates are `0700`, files `0600`: history, exports and logs can hold
sensitive data.

| Path | Holds |
|---|---|
| `<config>/config.toml` | Settings and connections; never passwords |
| `<config>/queries/*.sql` | Saved queries: plain SQL, usable by psql; the file name is the query's name |
| `<config>/runbooks/*.sql` | Runbooks |
| `<state>/tabs/<connection>.json` | Each connection's open tabs |
| `<state>/history/<connection>.jsonl` | Every statement run, newest `history_size` kept; never results |
| `<state>/runbooks/<file>-<time>.log` | One log per runbook run |
| The system keyring (service `pgterm`) | Saved passwords, one per connection |
| Exports (`:export`, `\copy … to`) | Where you name them; written to a temporary file and renamed; never replace a file unless `:export!` |

## 17. Not yet, or not at all

- **Not yet:** `-- expect:` checks in runbooks; then hardening and release.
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

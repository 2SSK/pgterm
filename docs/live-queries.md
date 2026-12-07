# pgterm: Live queries

The server's processes as a live sheet, from a second session.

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

## How it works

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

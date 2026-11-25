# pgterm: App Flow Document

## 1. Map

```
pgterm ──> connection picker ──> MAIN
pgterm NAME ───────────────────> MAIN
pgterm run ────────────────────> stdout, exit

MAIN = result grid + prompt
 ├─ overlay: connections  (:c)
 ├─ overlay: queries      (:o)
 ├─ overlay: JSON view    (enter on a json/jsonb cell)
 ├─ overlay: edit diff    (after editor)
 ├─ overlay: help         (?)
 └─ $EDITOR               (v, \e, e)
```

`Esc` closes an overlay and returns to the same cell. Only one overlay is open at a time.

## 2. Start and connect

1. Load config. Invalid: print key and line, exit. No config: show its path and a minimal example, exit `66`.
2. Use `NAME`, else `default_connection`, else the picker.
3. Show the frame, then connect in the background. Typing is allowed; running waits.
4. Success: focus prompt in insert mode, session in read mode.
5. Failure: show the failing layer where known (bastion, network, TLS, auth, server). `r` retries, `:c` picks another.

Switching closes the old session. With an open transaction, pgterm first asks: `Open transaction will be rolled back. y/n`.

## 3. Query

| Step | Result |
|---|---|
| `Enter` in insert mode, text ends with `;` or is a `\` command | Run |
| `Enter` otherwise | New line |
| `Enter` in normal mode | Run |
| `v` in normal mode, or `\e` + Enter | Open the buffer, or the last query if empty, in the editor |
| Editor saves and exits 0 | Text returns to the prompt, **not run** |
| Editor exits non-zero | Prompt unchanged |
| Running | Elapsed time shown; `ctrl+c` cancels |
| Rows | Grid updates; focus stays in the prompt |
| No rows | Command tag |
| Error | Message and position; query stays in the prompt |
| Several result sets | `[` and `]` move between them |

`Tab` in insert mode completes. `ctrl+w` in normal mode switches prompt ↔ grid.

## 4. Read and write

```
connect ──> READ ──:rw──> access: write? ──no──> refused
                                │ yes
                     prod: true ├─> type connection name ──> WRITE
                     otherwise  └─> WRITE
WRITE ── :ro, reconnect, or switch ──> READ
```

`:rw` and `:ro` are refused inside an open transaction. The header always shows the connection, mode, and transaction state.

## 5. Saved queries

`:o` opens the picker. `/` searches, `Enter` loads the file into the prompt without running, `e` edits the file in the editor and reloads the list. `:w name.sql` with the prompt focused saves its text in the query directory; an existing file requires `:w!`.

## 6. JSONB edit

```
e on cell
 ├─ not eligible ──> reason in status line
 └─ re-read row by primary key
     ├─ row gone ──> stop
     ├─ changed since shown ──> notice; current value opens
     └─ editor
         ├─ unchanged, empty, or non-zero exit ──> cancelled
         ├─ invalid JSON ──> [e] edit again  [q] discard
         └─ diff
             ├─ q / Esc ──> cancelled
             ├─ e ──> edit again
             └─ y ──> journal ──> guarded update
                 ├─ Saved.
                 ├─ Conflict: theirs shown  [e] reopen mine  [q] discard
                 ├─ Not saved: <server message>  [e] reopen  [q] discard
                 └─ Outcome unknown: reconnect and compare; never retried
```

After saving, the grid keeps its snapshot and says `1 edit since this run · r to rerun`. `r` re-runs the query after asking if the session is in write mode. JSON `null` saves JSON null; an empty file always cancels.

## 7. Quit

`:q` or `ctrl+d` on an empty prompt. An open transaction asks before rollback. Interrupt cancels the query first and cleans up editor files.

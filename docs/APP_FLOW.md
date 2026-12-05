# pgterm: App Flow Document

The clickable version of these flows is [pgterm-demo.html](pgterm-demo.html). This file states the rules the demo only implies. Assumptions tied to open decisions cite D1–D7 ([PRD §11](PRD.md#11-decisions)) or Q1–Q8 ([TRD §12](TRD.md#12-open-technical-questions)).

## 1. Map

```
pgterm [NAME] ──> MAIN (tab per connection)

MAIN = tabs + header │ SQL editor (~70%) │ status bar │ output (~30%, f = full) │ message line
 ├─ Space c  connections ── a/e form · d delete
 ├─ Space o  saved queries
 ├─ Space s  save query
 ├─ Space p  live queries ── K confirm
 ├─ Space r  runbooks ── runbook view replaces the editor
 ├─ x        export          (output focused)
 ├─ e        cell edit / jsonb key picker (output focused)
 ├─ ?        help
 └─ confirm  y/n or typed word
```

One floating window at a time. `Esc` closes it and returns focus where it was. `Space` and `g` are prefixes in normal mode only.

## 2. Start and connect

1. Load `config.yaml` and `connections.yaml`. Invalid: print file, key and line, exit. No connections file: start with the connections window open and the form ready.
2. Open `NAME`, else `default_connection`, else the connections window.
3. Connecting a connection opens a tab and shows each layer as it passes (`ssh` → `tcp` → `tls` → `auth` → `session settings (read-only)`). Typing is allowed; running waits.
4. Success: `Connected to <name> · read-only session · :rw to allow writes`.
5. Failure: the failing layer and the server or ssh message; `Enter` on the same connection retries.

Connecting a connection already open switches to its tab. Closing a tab with an open transaction asks first.

## 3. Query

| Step | Result |
|---|---|
| Cursor in the editor | The statement under the cursor is highlighted: bold, slightly different background |
| `Ctrl+Enter` or `Ctrl+r` (any mode), or `Enter` in normal mode | Run the highlighted statement. Run keys are ignored while a query runs |
| `v`/`V` selection, then a run key | Run the selection instead (may hold several statements; last result shown) |
| Running | Elapsed time; `Ctrl+c` cancels |
| Rows | Grid replaces the output; `N rows · ms`; focus stays in the editor |
| No rows | Command tag |
| Error | `ERROR <SQLSTATE> message` and a hint; the SQL stays in the editor |
| WRITE mode, first statement (D1) | Transaction opens; header shows `TRANSACTION 00:00` |
| Error inside a transaction | Header shows `FAILED TRANSACTION`; only `:rollback` works |
| Write in READ mode | Server refuses (25006); message says `:rw` to allow writes |

`Ctrl+j` focuses output, `Ctrl+k` the editor. `f` in output toggles full size; `Ctrl+k` or `Esc` leaves it.

## 4. Read, write, transactions

```
connect ──> READ ──:rw──> idle? ──no──> refused: :commit or :rollback first
                            │ yes
                  access: write? ──no──> refused: access: read in connections.yaml
                            │ yes
             prod ├─> type connection name ──> PROD WRITE
        otherwise └─> WRITE
WRITE ── :ro (idle), reconnect, or close tab ──> READ

open transaction ── :commit ── prod and WRITE? ── type "commit" ──> Committed.
                 └─ :rollback ──> Rolled back. Nothing was saved.
```

`:q` checks every tab; any open transaction asks first. Losing the connection ends the transaction and write mode and says the outcome is unknown if a commit was in flight.

## 5. Connections window

List grouped by `group`, with `ssh`/`direct` and `PROD` beside each name; the right side shows the entry as YAML. `/` searches name, group and host. `Enter` connects, `a` adds, `e` edits, `d` deletes (y/n).

Form sections: connection (group, name, host, port, database, user, password env var), safety (access, production), ssh tunnel (bastion host, user, identity file), advanced (sslmode, connect timeout). `Ctrl+s` validates and saves; errors appear in the form and nothing is written. Editing a connection that is open applies at the next connect.

## 6. Saved queries

- `Space o`: type to search path or SQL; `Ctrl+j`/`Ctrl+k` or arrows move; the right side previews the file.
- `Enter`: replaces the editor text and runs it (D6). Assumption: in WRITE mode it asks `Run it on <name> now? y/n` for every saved query, not only those that look like writes. The replaced editor text is kept in history.
- `Space s`: enter `folder/name` (`.sql` added); an existing name shows `exists. Enter again to overwrite.`

## 7. Live queries

`Space p` lists sessions with ticking age (red after 5 minutes). `c` cancels the query (`pg_cancel_backend`), the session stays. `K` asks `Terminate session <pid>? Its open transaction will be rolled back.` (y/n, Q5). On pgterm's own session both are refused: `That is pgterm itself.` `r` refreshes.

## 8. Export

`x` in output: `j`/`k` picks md, csv, xlsx or json with a preview. `Enter` saves to `<export_dir>/result-<timestamp>.<ext>` (`0600`) and shows the path. `y` sends md/csv/json to the terminal clipboard; for xlsx: `xlsx is binary: save it instead.` No rows: `Run a query that returns rows first.`

## 9. Cell edit

```
e on cell
 ├─ no result / not provable ──> "Can't edit: <reason>"
 ├─ primary key column ──> "Can't edit the primary key here."
 ├─ jsonb, not NULL ──> key picker (each leaf path + "(whole value)")
 │                         └─ Enter ──> UPDATE with jsonb_set + guard in the editor
 └─ other column ──> UPDATE with current value + guard in the editor
                     editor focused in insert mode on the set line
                     READ:  "UPDATE ready. This session is READ: :rw first, then run it."
                     WRITE: "UPDATE ready. Nothing changes until you run it and :commit."
run ──> UPDATE 1 ──> :commit
    └─> UPDATE 0 ──> "Not changed: the row changed or is gone."
```

The previous editor text is kept in history. Under D1's "reads too" option, `:rw` here first needs `:rollback`.

## 10. Runbook

```
Space r ──> runbook list ──Enter──> READ? refused (:rw first)
                                    database mismatch? refused, names both
                                    file invalid? refused, names line
                                    └─> BEGIN · runbook view replaces editor
n  ──> SAVEPOINT s<n> · run step ──> ✓ + command tag
                                 └─> error ──> ROLLBACK TO s<n>, step stays next
u  ──> ROLLBACK TO SAVEPOINT s<n> · last step undone
A / q ──> confirm y/n ──> ROLLBACK · "Runbook aborted. Nothing was saved."
C  ──> all steps done? ──no──> "Only k of N steps done."
         └─ yes ──> summary of step tags + timer ──> type "commit" ──> COMMIT · log path
```

The demo's hint says `q leave`, but `q` aborts. Assumption: there is no way to leave the runbook view with its transaction open; `q` is `A`.

## 11. Quit

`:q`, or `Ctrl+c` when nothing is running. Any tab with an open transaction or runbook: `Open transaction on <name>: :commit or :rollback first.` `Ctrl+c` during a query cancels it and does not quit. Quitting removes editor temp files.

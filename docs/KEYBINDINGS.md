# pgterm keybindings

Every key pgterm binds. The same list, searchable, is inside pgterm: press `?`.
A test checks that each key in the `?` window is also in this file.

Key names: `ctrl+x` is Ctrl and x together, `alt+x` is Alt (Option) and x,
`space x` is Space, then x (the leader key, in normal mode), `⏎` is Enter.

## Screen

```
 Query 1 ● │ orders │ Query 3          ← tabs; ● = text not saved as a query
 1 select …                           ← the editor (vim)
 NORMAL  local · me@db:5432/app   READ ← mode, connection, access
  id  name        …                   ← results
 first 1000 rows · more not loaded …  ← footer
 ? keys · i insert · enter run …      ← hints, messages, the : line
```

## Running SQL

| Key | Does |
|---|---|
| `⏎` | Run the statement under the cursor (normal mode). The statement that will run is bold, the others dim. With a selection, the selection runs; several statements run as one batch and the last result shows |
| `ctrl+enter` | Run, from any mode. Where the terminal cannot tell `ctrl+enter` from `⏎`, `ctrl+r` runs |
| `ctrl+c` | Cancel the running query (the server stops it with 57014; the session stays usable). When nothing runs, `ctrl+c` is `:q` |
| `:all` | Run the statement again without the row limit. Results normally stop at `row_limit` (1000) rows |
| `=` | Format the statement (also `:fmt`). Left alone if formatting would change the query; `u` undoes it |
| `\dt \d name` | psql meta-commands: `\l`, `\d [name]`, `\dt`, `\dv`, `\dm`, `\di`, `\ds`, `\dn`, `\df`, `\du`, with psql patterns (`\dt public.ord*`) |
| `\x` | Toggle the record view: one row at a time, one column per line |
| `:export f.csv` | Write the result shown to a file: `.csv`, `.json`, `.md` or `.xlsx`. A result cut at the row limit is exported cut, and the message says so. Never replaces a file: `:export!` does |
| `\copy` | As in psql. `\copy (select …) to 'out.csv' csv header`: the server streams every row into a file on this machine (never replaces a file). `\copy table from 'in.csv' csv header`: loads a file into a table; refused in READ, and in WRITE it runs inside a transaction, so `:commit` keeps it and `:rollback` undoes it. `ctrl+c` cancels either |

## Session and connections

| Key | Does |
|---|---|
| `space w` | Toggle read-only / writes (also `:rw`, `:ro`). Every session starts `READ`. A connection marked `read_only` shows `READ ONLY` and refuses |
| `:commit` | Commit. In `WRITE`, the first statement opens a transaction; the bar shows `TRANSACTION mm:ss` |
| `:rollback` | Roll back; the only way out of `FAILED TRANSACTION` |
| `space c` | Connections window (also `:conn`, or `\c` alone) |
| `space p` | Live queries (also `:activity`): a live sheet of the server's processes |
| `space r` | Runbooks (also `:runbook`): run a `.sql` file step by step in one transaction, see below |
| `\c name` | Switch database on the same server; your tabs stay |
| `ctrl+r` | In the connection form and the password window: show or hide the password |

### Connections window

| Key | Does |
|---|---|
| typing | Filter |
| `↑` `↓` `ctrl+k` `ctrl+j` `pgup` `pgdown` | Move |
| `⏎` | Connect (a connection's saved tabs come with it) |
| `tab` | Connections ⇄ this server's databases |
| `ctrl+n` / `ctrl+e` / `ctrl+x` | New / edit / delete a connection (delete asks y/n) |
| `esc` | Close |

### Connection form

| Key | Does |
|---|---|
| `tab` `shift+tab` `↓` `↑` | Next / previous field |
| `⏎` | Save; on a section heading (`SSL`, `SSH tunnel`) open or close it |
| `space` | Toggle `read-only` |
| `ctrl+s` | Save from anywhere |
| `ctrl+r` | Show / hide the password |
| `esc` | Back to the list |

Paste a `postgres://` URL into **host** to fill every field; its password goes to the keyring.

### Live queries window

A sheet of the server's processes, like the results: `pid`, `type` (backend type: client backend, autovacuum worker, checkpointer, …), `state`, `duration`, `transaction`, `query`, `wait`, `user`, `database`, `application`, `client`, `connected`. Read from a second connection, so it works while your own query runs or a transaction is open. **It refreshes itself every 2 seconds** while open; the footer says `live`. The oldest transaction comes first; this pgterm is marked `●`.

| Key | Does |
|---|---|
| `hjkl` / arrows, `0` `$`, `g` `G` | Move; wide rows scroll sideways |
| `⏎` | View the cell in full (`j` `k` scroll, `y` copy, `esc` back) |
| `t` | Copy the process's query into a new tab, e.g. to `EXPLAIN` it |
| `y` | Copy the cell |
| `c` | Cancel its query (`pg_cancel_backend`); the session stays. Asks y/n |
| `K` | End the session (`pg_terminate_backend`): its transaction rolls back. Asks y/n |
| `/` | Filter rows by any text (`⏎` keeps it, `esc` clears it) |
| `tab` | Running and in-transaction sessions ⇄ every process, idle ones and the server's own too |
| `esc` `q` | Close (the second connection closes too) |

Signalling another role's session needs superuser or `pg_signal_backend`; the server's refusal is shown as it is. `c` and `K` are pg_activity's keys.

### Runbook

`space r` lists the `.sql` files in `~/.config/pgterm/runbooks`. `⏎` starts
one (refused in READ, during a transaction, or on the wrong database or
group). The steps replace the editor; each step's result shows below.

| Key | Does |
|---|---|
| `n` | Run the next step (inside its own savepoint). If it fails, it is rolled back alone and stays next; earlier steps stay |
| `u` | Undo the last done step (again for the one before) |
| `C` | Commit, once every step is done: lists each step's result, then type `commit` and `⏎` |
| `A` `q` | Abort: everything rolls back. Asks y/n |
| `ctrl+j` | Look at the results (`esc` back) |
| `ctrl+c` | Cancel the running step |

Nothing else runs while a runbook is open: its transaction is the session's.

### Password window

Opens when a switch needs a password. `⏎` connects, `ctrl+r` shows the password, `tab` then `space` ticks or unticks "save it to the keyring", `esc` cancels.

## Saved queries and history

| Key | Does |
|---|---|
| `space q` | Saved queries (also `:queries`): `⏎` opens one in a tab, `ctrl+x` deletes the file |
| `space s` | Save the statement under the cursor, or the selection, as a query: asks a name with `:ws name` (`:ws!` replaces). The tab is left as it is |
| `space h` | History of this connection (also `:history`), newest first: `⏎` opens a statement in a tab |
| `ctrl+s` | Save the whole tab as a query (`:w name`; `:w!` replaces) |

## Tabs

| Key | Does |
|---|---|
| `ctrl+t` | New tab (also `:tabnew [name]`) |
| `ctrl+w` | Close the tab (also `:q`, which quits on the last tab). A tab with `●` asks first; `:q!` does not |
| `alt+h / alt+l` | Previous / next tab (also `alt+←` `alt+→`, `gT` `gt`) |
| `alt+1 … alt+9` | Go to tab n (also `{n}gt`) |
| `:tabname` | Rename the tab |
| `ctrl+s` | Save as a named query, see above |

## Results

| Key | Does |
|---|---|
| `ctrl+j` | Go to the results; `ctrl+k` or `esc` goes back to the editor |
| `hjkl` | Move between cells (also the arrows); `h` `l` scroll wide results sideways, with the first column pinned on the left so every row keeps its id |
| `0` `$` | First / last column |
| `gg` `G` | First / last row |
| `ctrl+d` `ctrl+u` | Half a page down / up |
| `⏎` | Open the cell: the whole value in a window, JSON indented (`j` `k` scroll, `y` copy, `esc` close) |
| `e` | Edit the cell: writes an `UPDATE` into the **edits** tab for you to read and run (see below) |
| `x` | Record view: one row at a time (`j` `k` previous / next row) |
| `y` | Copy the cell to the clipboard (OSC 52) |
| `f` | Full-size results |

The bottom line always shows the selected cell in full.

### Editing a cell

`e` opens a small box with the cell's value. `⏎` writes an `UPDATE` into the
**edits** tab and puts the cursor on it; nothing is sent to the server yet.
`ctrl+n` sets NULL, `esc` cancels. Then: read it, `:rw` (or `space w`), `⏎`
runs it inside a transaction, `:commit` or `:rollback`.

On a `jsonb` cell, `e` first opens a picker of every key and element
(`channel`, `tags[1]`, `ship.city`, …) and `(whole value)`: `⏎` edits the
chosen one (type JSON; plain text becomes a string; `ctrl+n` sets JSON
`null`), `ctrl+x` removes it. The `UPDATE` uses `jsonb_set` or `#-`, so the
rest of the document stays as it is in the database.

A cell is editable only when the result proves its row: the column comes
straight from a table (not a view or an expression), and the result holds
that table's whole primary key, each column once. Otherwise pgterm says why.
If the run changes other than 1 row (the row changed meanwhile, or more
rows matched), pgterm says so while you can still `:rollback`.

## Editor (vim)

Normal mode is where keys are commands; insert mode is where they type.

| Key | Does |
|---|---|
| `i a o` | Insert before / after the cursor, on a new line below (also `I` `A` `O`) |
| `esc` | Back to normal mode; `insert_escape` in config.toml adds a two-key escape such as `jk` |
| `v V` | Select characters / lines; then `d` `c` `y`, a run key, or `space s` |
| `d c y` | Delete, change, yank, with a motion or text object: `dw`, `ci(`, `yy`, `2d3w` |
| `p P` | Paste after / before |
| `u .` | Undo / repeat the last change |
| `w b e` | Word motions (also `W` `B` `E`) |
| `x r ~ J` | Delete a character, replace one, toggle case, join lines (also `X` `D` `C` `s` `S` `Y`) |

Motions, all with counts (`3j`, `2w`): `h` `j` `k` `l`, `w` `b` `e` `W` `B` `E`,
`0` `^` `$`, `gg` `G`, `f` `t` `F` `T` with `;` `,` to repeat.

Text objects, after `d` `c` `y` or in visual mode: `iw` `aw` `iW` `aW`,
`i"` `a"` `i'` `a'`, `` i` `` `` a` ``, `i(` `a(` (`ib`), `i[` `a[`, `i{` `a{` (`iB`), `i<` `a<`.

## Command line (`:`)

| Command | Does |
|---|---|
| `:q` `:q!` | Close the tab; quit on the last one |
| `:qa` `:qa!` | Quit. Refused during a transaction; `:qa!` quits anyway and the server rolls back |
| `:wq` `:x` | Save the tab as a query, then close it |
| `:w [name]` `:w!` | Save the tab as a query |
| `:ws name` `:ws!` | Save the statement under the cursor as a query |
| `:rw` `:ro` | Allow writes / read-only |
| `:commit` `:rollback` | End the transaction |
| `:all` | Run without the row limit |
| `:export file` `:export!` | Export the result shown |
| `:fmt` | Format the statement |
| `:tabnew` `:tabname` `:tabc` `:tabn` `:tabp` `:tabo` | Tabs |
| `:conn` `:queries` `:history` `:activity` `:help` | Windows |

## Everywhere

| Key | Does |
|---|---|
| `?` | Keybindings (also `:help`): type to filter |
| `alt+backspace` | In any text box (form, filters, `:` line, password): delete the word before the cursor (also `ctrl+w`); `alt+d` the word after. A word is letters, digits and `_`, so in a URL it stops at `:` `/` `@` |
| `:qa` | Quit |

# Editing, tabs and history

The vim editor, running SQL, completion, and where your SQL is kept.

## The editor

The editor is vim: normal mode for commands, insert mode for typing,
`[count] operator [count] motion` (`dw`, `c2w`, `ci(`, `yy`), visual mode,
`.` to repeat and `u` to undo. `insert_escape = "jk"` in the config adds a
two-key escape.

**Comments and scrolling, as in Neovim.** `gcc` comments or uncomments the
line with `-- ` (`3gcc` three lines), `gc{motion}` a range (`gcip` the
statement's paragraph), `gc` a visual selection. `ctrl+e` and `ctrl+y`
scroll the view a line at a time without moving the cursor. `ip` and `ap`
select a paragraph, so `yip` copies the statement under the cursor.

**Yanks reach your clipboard.** `yy`, `y{motion}`, `Y` and `y` in visual
mode also copy to the terminal clipboard (OSC 52, so it works over SSH),
the way Neovim's `clipboard=unnamedplus` does: paste the query anywhere.
Deletes and changes stay in the editor's register, so `dd` never replaces
what you copied. `p` pastes the register inside pgterm; to paste from the
clipboard, use your terminal's paste (`ctrl+shift+v`) in insert mode.

Not there on purpose: registers other than the unnamed one, marks, macros,
ex ranges, search (`/`) and redo (`ctrl+r` runs). Every key is in
[keybindings](../reference/keybindings.md#editor-vim).

**Leader keys.** In normal mode, `space` starts a command, as `<leader>`
does in Neovim. A box lists what can follow; `esc` cancels.

| Keys | Does |
|---|---|
| `space w` / `space q` | Save the tab as a query / close the tab |
| `space to` / `space tx` | New tab / close tab |
| `space fq` / `space fh` / `space ff` | Find saved queries / history / format |
| `space ee` | Connections |
| `space r` / `space a` | Runbooks / live queries |
| `space m` | READ / WRITE |

## Running SQL

- **The statement under the cursor runs**, drawn bold with the others dim,
  so you always see what `⏎` will send. With a selection, the selection
  runs.
- **`ctrl+c` cancels** the running query; the session stays usable.
- **Results stop at `row_limit`** (1000) rows; `:all` runs the statement
  again without the limit.
- **`space ff` formats** the statement (also `=`, `:fmt`), and leaves it
  alone if formatting would change the query.
- **psql meta-commands**: `\l \d \dt \dv \dm \di \ds \dn \df \du` with psql
  patterns (`\dt public.ord*`), `\x` for the record view, `\c` to switch
  database, `\copy` to stream rows (see [results](results.md#copy)).

## Completion

In insert mode a list opens as you type a word, or after a dot: tables after
`FROM` and `JOIN`, the statement's columns after `SELECT`, `WHERE`, `ON`,
`SET`, a table's columns after its alias and a dot (`o.`), keywords
elsewhere. Names come from the server's catalog, read again after DDL.

`ctrl+j`/`ctrl+k` move, `⏎` or `tab` accepts, `ctrl+e` hides it for the
word, `ctrl+space` opens it with nothing typed.

## Tabs, saved queries, history

| | What | Where | Written |
|---|---|---|---|
| **Tabs** | What you are working on | `~/.local/state/pgterm/tabs/` | A second after each edit, and on quit |
| **Saved queries** | SQL kept on purpose, with a name | `~/.config/pgterm/queries/<name>.sql` | When you ask: `space w`, `:w name`, `:ws name` |
| **History** | Every statement that ran | `~/.local/state/pgterm/history/` | As each run ends |

- **Tabs belong to a connection** and come back with it. **Saved queries
  are shared** by every connection: a query is as useful on staging as on
  production.
- **Saved queries are plain `.sql` files**: open them in your editor, grep
  them, run them with `psql -f`.
- **`●` on a tab** means its text is not saved as a query. Tabs themselves
  are always kept.
- **`space w`** saves the whole tab (in visual mode, the selection);
  **`:ws name`** saves only the statement under the cursor.
- **History** keeps the SQL as typed, the database, time, duration and the
  row count or error, never results; the newest `history_size` (10000) per
  connection. `space fh` searches it.

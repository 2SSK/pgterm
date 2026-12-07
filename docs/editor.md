# pgterm: The editor

The vim editor, its grammar and leader keys, how SQL is split, coloured and formatted, and completion.

## The editor and its vim grammar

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

## SQL text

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

## Completion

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


## References

- Vim's documentation: `:help motion.txt` (exclusive, inclusive, linewise),
  `:help change.txt` (operators, `cw`, `J`), `:help repeat.txt` (`.`),
  `:help visual.txt`.

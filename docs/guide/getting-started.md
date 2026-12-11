# Getting started

Install pgterm, connect, run a query, and make a change safely.

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/2SSK/pgterm/main/scripts/install.sh | sh
```

Linux and macOS, amd64 and arm64. Other ways are in the
[README](../../README.md#install).

## Connect

```sh
pgterm                                   # the default connection
pgterm prod                              # a named connection
pgterm postgres://me@localhost:5432/app  # a URL, or key=value settings
```

The first run writes `~/.config/pgterm/config.toml`, every option commented
and explained. Add connections there or inside pgterm: `space ee`, then
`ctrl+n`. Passwords never go in the file: pgterm reads `PGPASSWORD`,
`~/.pgpass` or the system keyring, and asks otherwise. See
[connections](connections.md).

## The screen

```
 Query 1 ● │ orders │ Query 3          ← tabs; ● = not saved as a query
 1 select …                           ← the editor (vim)
 NORMAL  local · me@db:5432/app   READ ← mode, connection, access
  id  name        …                   ← results
 first 1000 rows · more not loaded …  ← footer
 ? keys · i insert · ⏎ run …         ← hints, messages, the : line
```

## Run a query

1. `i` to type, `esc` when done: the editor is vim.
2. `⏎` runs the statement under the cursor, drawn bold (`ctrl+enter` runs
   from insert mode too).
3. `ctrl+j` moves into the results; `⏎` opens a cell, `esc` goes back.

`?` lists every key, searchable. `space` shows the leader keys.

## Make a change

Every session starts **READ**: the server refuses writes.

1. `space m` (or `:rw`) switches to **WRITE**.
2. The first statement opens a transaction; the bar shows
   `TRANSACTION mm:ss`.
3. `:commit` keeps it, `:rollback` undoes it. Nothing is committed for you.

See [safety](safety.md) for the rules.

## Quit

`:qa`. It refuses while a transaction is open; `:qa!` quits anyway and the
server rolls back.

## Next

[Editing and tabs](editing.md) · [Results](results.md) ·
[Runbooks](runbooks.md) · [Live queries](live-queries.md) ·
[All keys](../reference/keybindings.md)

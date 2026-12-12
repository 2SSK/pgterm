# Live queries

`space a` shows the server's processes as a live sheet, like `pg_activity`
inside pgterm.

- **One row per process**: `pid`, `type`, `state`, `duration`,
  `transaction`, `query`, `wait`, `user`, `database`, `application`,
  `client`, `connected`. The oldest transaction comes first, so a forgotten
  `idle in transaction` sits at the top. This pgterm is marked `●`.
- **It refreshes every 2 seconds** while open, and keeps the selected
  process selected.
- **It reads on a second connection**, so it works while your own query
  runs or a transaction is open: when you need it most.
- **Active sessions by default**; `tab` shows every process, idle ones and
  the server's own (autovacuum, checkpointer, …).
- **Every column fits the window**, so nothing scrolls sideways. The query
  gets the most room; on a narrow screen the less telling columns narrow
  first. `hjkl` move between cells, and a value cut with `…` is whole
  when you press `⏎`.

| Key | Does |
|---|---|
| `c` | Cancel its query (`pg_cancel_backend`); the session stays. Asks y/n |
| `K` | End the session (`pg_terminate_backend`); its transaction rolls back. Asks y/n |
| `t` | Copy its query into a new tab, e.g. to `EXPLAIN` it |
| `⏎` / `y` | View / copy the cell |
| `x` | The whole process: every field and the full query |
| `Y` | Copy its whole row: then `c` CSV or `j` JSON |
| `/` | Filter rows by any text |
| `esc` `q` | Close (the second connection closes too) |

Signalling another role's session needs superuser or `pg_signal_backend`;
the server's refusal is shown as it is. Your own session is refused: use
`ctrl+c` or `:qa`.

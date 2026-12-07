# pgterm: Floating windows

The one window component behind every list.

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
  searchable; a test keeps it and [keybindings.md](keybindings.md) in step.
- **Text boxes delete words as shells do.** bubbles' text input breaks
  words only at spaces, so `alt+backspace` in a URL or a path (no spaces)
  took the whole line. Every text box goes through one helper,
  `updateInput`, where a word is letters, digits and `_` (readline's
  rule): `alt+backspace`/`ctrl+w` deletes the separators before the cursor
  and the word before them, `alt+d` the next word. Hidden passwords too:
  the user typed them.

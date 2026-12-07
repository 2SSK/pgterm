# pgterm: Tabs, saved queries and history

What is kept, where, and for how long.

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

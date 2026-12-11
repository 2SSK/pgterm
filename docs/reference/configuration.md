# Configuration

`config.toml`, colours, and every file pgterm writes.

## config.toml

One TOML file, `$XDG_CONFIG_HOME/pgterm/config.toml` (else
`~/.config/pgterm/config.toml`): settings and connections together. The
first run writes it with every option commented out at its default and
explained, so the file documents itself.

```sh
pgterm --default-config   # print that file: every option, explained
pgterm --example-config   # print a filled-in one: SSL, an SSH tunnel, a read-only production connection
pgterm --default-config > ~/.config/pgterm/config.toml   # start over
```

- **Read strictly**: an unknown key, a wrong type or a bad value stops
  start-up with the line named. A typo never silently does nothing.
- **Never passwords**: a connection URL holding one is refused. See
  [connections](../guide/connections.md#passwords).
- **pgterm edits only its own lines**: saving a connection from the form
  rewrites only its `[connections.<name>]` table. Comments and everything
  else stay as they are; the file is written atomically, and put back if it
  would not load.

## Colours

Three layers, each over the one before: the theme (`theme`: `tokyonight`,
or `terminal` for the terminal's 16 colours), the `[colors]` of
`colors_file`, then `config.toml`'s own `[colors]`. Every screen styles by
role, never by literal colour, so a role set here changes it everywhere.

`colors_file` is for a desktop theme: a program that renders the
desktop's palette as pgterm's roles writes the file, then sends `SIGUSR1`;
pgterm reads it again and recolours the open screen, tabs included. The
file holds only a `[colors]` table and is read as strictly as
`config.toml`; one that isn't there yet is skipped, and one that breaks
after start-up keeps the colours on screen.

```toml
# ~/.local/state/desktop/theme/pgterm.toml, written by the desktop's theme switch
[colors]
bg = "#1e1e2e"
keyword = "#cba6f7"
```

## Files on disk

`<config>` is `$XDG_CONFIG_HOME/pgterm`, else `~/.config/pgterm`: what you
chose to keep, worth putting in git. `<state>` is `$XDG_STATE_HOME/pgterm`,
else `~/.local/state/pgterm`: what pgterm keeps for you, safe to delete.
Folders pgterm creates are `0700` and files `0600`: history, exports and
logs can hold sensitive data.

| Path | Holds |
|---|---|
| `<config>/config.toml` | Settings and connections; never passwords |
| `<config>/queries/*.sql` | Saved queries: plain SQL; the file name is the query's name |
| `<config>/runbooks/*.sql` | Runbooks |
| `<state>/tabs/<connection>.json` | Each connection's open tabs |
| `<state>/history/<connection>.jsonl` | Every statement run, the newest `history_size` kept; never results |
| `<state>/runbooks/<file>-<time>.log` | One log per runbook run |
| The system keyring, service `pgterm` | Saved passwords, one per connection |
| Exports (`:export`, `\copy … to`) | Where you name them; never replace a file unless `:export!` |

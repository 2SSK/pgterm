# pgterm: Configuration

config.toml: how it is read, and where its templates come from.

- **One TOML file**, `$XDG_CONFIG_HOME/pgterm/config.toml`, the pgcli way:
  settings and connections together. On first run pgterm writes a template
  with every option commented and explained, so the file documents itself.
- **Read strictly**: an unknown key, a wrong type or a bad value stops
  start-up with the line named. A typo never silently does nothing.
- **pgterm edits only its own lines**: saving a connection rewrites only its
  `[connections.<name>]` table (and its `.ssh` table). Comments and
  everything else stay byte-for-byte, because the TOML library cannot
  round-trip comments. The file is written atomically and loaded strictly
  again; if it would not load, the old file is put back.

## Templates: one source

The files pgterm writes or prints live as real files in
[`templates/`](../templates), embedded into the binary with `go:embed`,
never as strings in the code:

| File | Used for |
|---|---|
| [`config.toml`](../templates/config.toml) | Written on first run, printed by `pgterm --default-config`: every option at its default, commented out, explained |
| [`config.example.toml`](../templates/config.example.toml) | Printed by `pgterm --example-config`: a filled-in config with SSL, an SSH tunnel and a read-only production connection |
| [`runbook.sql`](../templates/runbook.sql) | A new runbook (`ctrl+n` in the runbooks window, `:runbook name`), naming the current database |

This is how kitty and Ghostty keep their defaults honest: the reference
comes out of the program itself, so it matches the version you run. Two
tests hold it in place: one walks the config types' `toml` tags and the
theme's colour roles and fails if either config file leaves an option
out, so a new option cannot ship undocumented; the other loads
`config.example.toml` exactly as pgterm would.

```sh
pgterm --default-config > ~/.config/pgterm/config.toml   # start over
pgterm --example-config                                  # see a full one
```

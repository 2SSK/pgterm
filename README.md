# pgterm

A quiet, vim-native PostgreSQL client for the terminal.

- **A vim editor for SQL.** The statement under the cursor is drawn bold, and `⏎` runs it. Tabs are kept per connection.
- **Results as a sheet.** NULL is never confused with an empty string. Wide values open in full, and there's a one-row record view.
- **Safe by default.** Every session starts read-only. Writes run in a transaction you end yourself. Connections can be locked read-only.
- **Fast on big data.** The server stops at `row_limit` rows, so a huge `SELECT` stays fast and small.
- **Connections with SSL and SSH tunnels.** Passwords live in the system keyring, never in the config file.
- **Saved queries, history and export.** Saved queries are plain `.sql` files, every connection keeps a history, and results export to csv, json or markdown. `\copy` streams every row to a file.
- **psql's meta-commands:** `\l` `\d` `\dt` `\c` `\x` `\copy` …

## Run

```sh
make build                      # → bin/pgterm
./bin/pgterm                    # the default connection from config.toml
./bin/pgterm prod               # a named connection
./bin/pgterm postgres://me@localhost:5432/app
```

The first run writes `~/.config/pgterm/config.toml`, with every option explained. Press `?` inside pgterm for every key.

## Documentation

| File | What |
|---|---|
| [docs/KEYBINDINGS.md](docs/KEYBINDINGS.md) | Every key and command |
| [docs/config.example.toml](docs/config.example.toml) | A config with every option set, including SSL, an SSH tunnel and a read-only production connection |
| [docs/DECISIONS.md](docs/DECISIONS.md) | Why it works this way: the vim grammar and its references, connections, passwords, config, tabs, saved queries, history, row limits, export |
| [docs/BACKEND_SCHEMA.md](docs/BACKEND_SCHEMA.md) | The files pgterm reads and writes |
| [docs/IMPLEMENTATION_PLAN.md](docs/IMPLEMENTATION_PLAN.md) | What is built, layer by layer, and what is next |
| [docs/PRD.md](docs/PRD.md), [docs/TRD.md](docs/TRD.md), [docs/APP_FLOW.md](docs/APP_FLOW.md), [docs/DESIGN_BRIEF.md](docs/DESIGN_BRIEF.md) | The original product and technical requirements |

## Develop

```sh
make test     # loads .env (PGTERM_DSN) for the tests that need a database
make lint     # golangci-lint
```

Go 1.27+, PostgreSQL 15+.

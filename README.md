# pgterm

A vim-native PostgreSQL client for the terminal.

```sh
make build            # → bin/pgterm
bin/pgterm            # the default connection
bin/pgterm prod       # a named connection
bin/pgterm postgres://me@localhost:5432/app
```

The first run writes `~/.config/pgterm/config.toml` with every option
explained (`pgterm --example-config` prints a full one;
`pgterm --version` says which build you run). Inside, `?` lists
every key. Every session starts read-only: `space m` or `:rw` allows writes.

[Documentation](docs/README.md) · [Keybindings](docs/keybindings.md)

## Develop

```sh
make test          # needs PGTERM_DSN in .env
make test-matrix   # PostgreSQL 15–19, in containers
make lint
```

Go 1.27+, PostgreSQL 15+.

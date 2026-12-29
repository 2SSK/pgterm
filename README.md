# pgterm

[![CI](https://github.com/2SSK/pgterm/actions/workflows/ci.yml/badge.svg)](https://github.com/2SSK/pgterm/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/2SSK/pgterm)](https://github.com/2SSK/pgterm/releases/latest)
[![License](https://img.shields.io/github/license/2SSK/pgterm)](LICENSE)

**A quiet, vim-native PostgreSQL client for the terminal**, built for DevOps
and SRE work: look at data, fix it, and see what the server is doing,
without opening a GUI.

![pgterm: connections, completion, results, export, cell editing, live queries, history and a runbook](docs/demo/pgterm-demo.gif)

- **Vim, not vim-like.** Modes, motions, operators, counts, dot-repeat,
  visual mode and a `space` leader with a which-key popup.
- **Safe by default.** Every session starts read-only. Writes run in a
  transaction you end yourself with `:commit` or `:rollback`, and production
  connections can refuse writes entirely.
- **Runbooks.** Multi-step fixes from a `.sql` file: one step at a time, in
  one transaction, with a savepoint per step, undo, and an audit log.
- **Bash tabs.** A tab of bash where `psql` is already connected, through
  the same SSH tunnel: one `for` loop runs a check or a fix in every tenant
  database, its output in the pane. Read-only while the session is.
- **Live queries.** The server's processes as a live sheet; cancel or
  terminate one from there.
- **Results you can use.** A scrollable sheet, cell and row views, export
  to CSV, JSON, Markdown or Excel, `\copy` in and out. Editing a cell writes
  the `UPDATE` into the editor for you to read and run; never a silent write.
- **Connections that fit real infrastructure.** SSL, SSH tunnels through a
  bastion, groups, `~/.pgpass` and `PGPASSWORD`. No passwords in the config.
- **Completion** of tables, columns, functions and keywords, read from the
  catalog.

## Install

**Linux and macOS** (amd64 and arm64):

```sh
curl -fsSL https://raw.githubusercontent.com/2SSK/pgterm/main/scripts/install.sh | sh
```

The script installs the latest release to `~/.local/bin`, after checking the
archive against the release's `checksums.txt`. No sudo. Set
`PGTERM_VERSION=v0.1.0` for a specific release or `PGTERM_INSTALL_DIR` for
another directory:

```sh
curl -fsSL https://raw.githubusercontent.com/2SSK/pgterm/main/scripts/install.sh |
  PGTERM_INSTALL_DIR=/usr/local/bin sh
```

<details>
<summary>Other ways</summary>

**By hand:** download the archive for your system from
[Releases](https://github.com/2SSK/pgterm/releases/latest), check it, and put
`pgterm` on your `PATH`:

```sh
grep pgterm_darwin_arm64.tar.gz checksums.txt | shasum -a 256 -c   # Linux: sha256sum -c
tar -xzf pgterm_darwin_arm64.tar.gz pgterm
```

A macOS binary downloaded with a browser is quarantined by Gatekeeper once:
`xattr -d com.apple.quarantine pgterm`. The install script does not need this.

**From source** (Go 1.27+):

```sh
git clone https://github.com/2SSK/pgterm && cd pgterm
make build   # → bin/pgterm
```

</details>

**Uninstall:** `rm ~/.local/bin/pgterm`, and `~/.config/pgterm` and
`~/.local/state/pgterm` for its config, queries, runbooks and history.
Saved passwords are in the system keyring, under the service `pgterm`.

## Quick start

```sh
pgterm                                   # the default connection
pgterm prod                              # a named connection from the config
pgterm postgres://me@localhost:5432/app  # a URL, or key=value settings
```

The first run writes `~/.config/pgterm/config.toml` with every option
explained. `pgterm --example-config` prints a filled-in one: SSL, an SSH
tunnel, a read-only production connection.

Inside pgterm:

| Key | Does |
|---|---|
| `?` | Every key and command |
| `ctrl+enter` | Run the statement under the cursor (`ctrl+r` where the terminal cannot tell it from `⏎`) |
| `space m` | Toggle READ / WRITE (also `:rw`, `:ro`) |
| `:commit` / `:rollback` | End the transaction |
| `space ee` | Connections and databases |
| `space a` | Live queries |
| `space r` | Runbooks |
| `:qa` | Quit |

## Documentation

New to pgterm? Start with [getting started](docs/guide/getting-started.md).

- **Guide:** [editing and tabs](docs/guide/editing.md) ·
  [results](docs/guide/results.md) · [connections](docs/guide/connections.md) ·
  [safety](docs/guide/safety.md) · [runbooks](docs/guide/runbooks.md) ·
  [live queries](docs/guide/live-queries.md)
- **Reference:** [keybindings](docs/reference/keybindings.md) ·
  [configuration](docs/reference/configuration.md)
- **Design:** [architecture](docs/design/architecture.md) ·
  [decisions](docs/design/decisions.md)

## Requirements

- PostgreSQL 15 or newer (tested against 15–19).
- Copying a cell uses OSC 52: kitty, Ghostty, WezTerm, iTerm2, Alacritty and
  tmux (`set -g set-clipboard on`) support it; macOS Terminal.app does not.

## Development

```sh
make build         # bin/pgterm, stamped with git describe
make test          # needs PGTERM_DSN in .env (see .env.example)
make test-matrix   # PostgreSQL 15–19 in containers
make lint
```

Releases are built by [GoReleaser](.goreleaser.yaml) when a `v*` tag is
pushed, after CI passes on every PostgreSQL version.

## License

[Apache 2.0](LICENSE)

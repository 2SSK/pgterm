# Architecture

How pgterm is put together, how decisions are made, its templates and its docs.

How decisions are made ([AGENTS.md](../../AGENTS.md)): the simplest thing that
fully works; grow in layers, each one working before the next; lean on
established libraries; no compatibility layers, so a replaced path is removed
(`password_command` was); decide for the long term.

## Shape

- **One terminal program, one PostgreSQL session at a time.** Bubble Tea v2
  (the Elm architecture: model, update, view), lipgloss v2 for styles, pgx v5's
  low-level `pgconn` for the wire protocol. `pgconn`, not `pgx.Conn`, because
  pgterm needs text values exactly as the server sends them (NULL distinct
  from empty), command tags, and control of the protocol (row limit, COPY).
- **Packages by concern**, none knowing about the screen except `tui`:
  `editor` (vim over a buffer), `sqltext` (split, highlight, format),
  `complete` (what to suggest at the cursor), `meta` (psql commands), `db`
  (session, catalog), `edit` (UPDATEs for cell edits), `runbook` (parse,
  run, log), `connect` (targets, passwords, SSH), `config`, `secret`
  (keyring), `workspace` (tabs), `library` (saved queries), `history`,
  `export`, `theme`, `tui`; and `templates/` at the root, the files pgterm
  writes or prints ([configuration](../reference/configuration.md)).
- **Testing:** unit tests for every package; the database packages run
  against a real PostgreSQL (CI runs every version from 15 to 19, as does
  `make test-matrix` in containers); the statement splitter is fuzzed; the
  SSH tunnel is tested through an SSH server started inside the test.

## Builds, releases, install

- **One static binary** (`CGO_ENABLED=0`), stripped (`-s -w`) and built with
  `-trimpath`; `main.version` is stamped from the git tag, so
  `pgterm --version` names the exact build.
- **Releases are made by GoReleaser** ([.goreleaser.yaml](../../.goreleaser.yaml))
  when a `v*` tag is pushed, and only after the full CI passes on that commit:
  Linux and macOS, amd64 and arm64, cross-compiled on one Linux runner (pure
  Go needs no macOS machine), plus `checksums.txt`. Archive names carry no
  version (`pgterm_darwin_arm64.tar.gz`), so
  `releases/latest/download/<archive>` always means the newest one.
- **`scripts/install.sh`** is the `curl … | sh` installer: plain POSIX `sh`
  (tested under bash and busybox), curl or wget, `sha256sum` or `shasum`.
  It picks the archive for `uname`, takes the native arm64 build under
  Rosetta, refuses an archive whose checksum does not match, and installs
  to `~/.local/bin` with no sudo by copying then renaming, so a running
  pgterm is never half overwritten. The whole script is one function called
  on the last line, so a download cut short runs nothing. This is the
  rustup, uv and starship pattern; a Homebrew tap can come later from the
  same GoReleaser run.
- **macOS binaries are not signed or notarized.** Gatekeeper only checks
  files a browser or similar app quarantines; `curl` sets no quarantine
  flag, so the script's install runs as is. A browser download needs
  `xattr -d com.apple.quarantine pgterm` once.

## Templates: one source

The files pgterm writes or prints live as real files in
[`templates/`](../../templates), embedded into the binary with `go:embed`,
never as strings in the code:

| File | Used for |
|---|---|
| [`config.toml`](../../templates/config.toml) | Written on first run, printed by `pgterm --default-config`: every option at its default, commented out, explained |
| [`config.example.toml`](../../templates/config.example.toml) | Printed by `pgterm --example-config`: SSL, an SSH tunnel, a read-only production connection |
| [`runbook.sql`](../../templates/runbook.sql) | A new runbook (`ctrl+n` in the runbooks window, `:runbook name`), naming the current database |

This is how kitty and Ghostty keep their defaults honest: the reference
comes out of the program itself, so it matches the version you run. Two
tests hold it in place: one walks the config types' `toml` tags and the
theme's colour roles and fails if either config file leaves an option
out, so a new option cannot ship undocumented; the other loads
`config.example.toml` exactly as pgterm would.

## Documentation

`docs/guide` says how to use pgterm, task by task; `docs/reference` holds
the complete key list and configuration; `docs/design` holds this page and
[decisions](decisions.md), the research and trade-offs behind each part.
The guide links to the reference instead of repeating it, and a test keeps
[keybindings](../reference/keybindings.md) in step with the `?` window.

## References

- Libraries: [Bubble Tea](https://github.com/charmbracelet/bubbletea),
  [pgx](https://github.com/jackc/pgx), [chroma](https://github.com/alecthomas/chroma),
  [sqlfmt](https://github.com/dimitri/sqlfmt), [BurntSushi/toml](https://github.com/BurntSushi/toml),
  [go-keyring](https://github.com/zalando/go-keyring), [x/crypto/ssh](https://pkg.go.dev/golang.org/x/crypto/ssh).

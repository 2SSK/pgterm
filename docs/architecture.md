# pgterm: Architecture

How pgterm is put together, how decisions are made, and the files it writes.

How decisions are made ([AGENTS.md](../AGENTS.md)): the simplest thing that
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
  writes or prints ([configuration.md](configuration.md)).
- **Testing:** unit tests for every package; the database packages run
  against a real PostgreSQL (CI runs every version from 15 to 19, as does
  `make test-matrix` in containers); the statement splitter is fuzzed; the
  SSH tunnel is tested through an SSH server started inside the test.

## Builds, releases, install

- **One static binary** (`CGO_ENABLED=0`), stripped (`-s -w`) and built with
  `-trimpath`; `main.version` is stamped from the git tag, so
  `pgterm --version` names the exact build.
- **Releases are made by GoReleaser** ([.goreleaser.yaml](../.goreleaser.yaml))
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

## Files on disk

`<config>` is `$XDG_CONFIG_HOME/pgterm`, else `~/.config/pgterm`; `<state>`
is `$XDG_STATE_HOME/pgterm`, else `~/.local/state/pgterm`. Folders pgterm
creates are `0700`, files `0600`: history, exports and logs can hold
sensitive data.

| Path | Holds |
|---|---|
| `<config>/config.toml` | Settings and connections; never passwords |
| `<config>/queries/*.sql` | Saved queries: plain SQL, usable by psql; the file name is the query's name |
| `<config>/runbooks/*.sql` | Runbooks |
| `<state>/tabs/<connection>.json` | Each connection's open tabs |
| `<state>/history/<connection>.jsonl` | Every statement run, newest `history_size` kept; never results |
| `<state>/runbooks/<file>-<time>.log` | One log per runbook run |
| The system keyring (service `pgterm`) | Saved passwords, one per connection |
| Exports (`:export`, `\copy … to`) | Where you name them; written to a temporary file and renamed; never replace a file unless `:export!` |


## References

- Libraries: [Bubble Tea](https://github.com/charmbracelet/bubbletea),
  [pgx](https://github.com/jackc/pgx), [chroma](https://github.com/alecthomas/chroma),
  [sqlfmt](https://github.com/dimitri/sqlfmt), [BurntSushi/toml](https://github.com/BurntSushi/toml),
  [go-keyring](https://github.com/zalando/go-keyring), [x/crypto/ssh](https://pkg.go.dev/golang.org/x/crypto/ssh).

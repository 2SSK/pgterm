# pgterm documentation

Each page says how a part of pgterm works and why it is built that way.

| Page | What |
|---|---|
| [keybindings.md](keybindings.md) | Every key and command |
| [editor.md](editor.md) | The vim grammar and leader keys, SQL splitting, colours and formatting, completion |
| [connections.md](connections.md) | Connections, SSL, SSH tunnels, groups, switching, passwords |
| [safety.md](safety.md) | Read-only first; transactions you end yourself |
| [results.md](results.md) | The results sheet, row limits, export and `\copy`, editing a cell |
| [tabs-queries-history.md](tabs-queries-history.md) | Tabs, saved queries and history |
| [live-queries.md](live-queries.md) | The server's processes as a live sheet |
| [runbooks.md](runbooks.md) | Multi-step changes, one step at a time, in one transaction |
| [windows.md](windows.md) | The floating windows |
| [configuration.md](configuration.md) | config.toml and its templates |
| [architecture.md](architecture.md) | Packages, testing, how decisions are made, the files on disk |

## Not yet, or not at all

- **Not yet:** `-- expect:` checks in runbooks; then hardening and release.
- **Not at all:** embedding vim or psql, a schema designer, charts, plugins,
  mouse support, a second keymap.

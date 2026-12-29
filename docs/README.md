# pgterm documentation

## Guide

How to use pgterm, task by task. Start with getting started.

| Page | What |
|---|---|
| [Getting started](guide/getting-started.md) | Install, connect, run a query, make a change |
| [Editing, tabs and history](guide/editing.md) | The vim editor, running SQL, completion, saved queries, history |
| [Results](guide/results.md) | The results sheet, export, `\copy`, editing a cell |
| [Connections](guide/connections.md) | Named connections, SSL, SSH tunnels, switching, passwords |
| [Safety](guide/safety.md) | READ and WRITE, transactions, a lost connection |
| [Runbooks](guide/runbooks.md) | Multi-step changes, one step at a time, in one transaction |
| [Shell and scripts](guide/shell.md) | `:sh`, `:sh command`, and scripts that run SQL in many databases (`space s`) |
| [Live queries](guide/live-queries.md) | The server's processes, live; cancel or end one |

## Reference

| Page | What |
|---|---|
| [Keybindings](reference/keybindings.md) | Every key and command (also `?` inside pgterm) |
| [Configuration](reference/configuration.md) | `config.toml`, colours, every file pgterm writes |

## Design

| Page | What |
|---|---|
| [Architecture](design/architecture.md) | Packages, testing, builds and releases, templates |
| [Decisions](design/decisions.md) | The research and trade-offs behind each part |

Not planned: embedding vim or psql, a schema designer, charts, plugins,
mouse support, a second keymap.

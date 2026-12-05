# pgterm: Design Brief Document

**The UI reference is [pgterm-demo.html](pgterm-demo.html).** Open it in a browser and use the keys. The demo is partly stale: it opens a transaction for reads too (see D1), lets typed `commit` pass the prod confirmation (TRD Q2), shows `q leave` in the runbook (it aborts), loads CSV in its runbook (D4), defaults the form to `sslmode: prefer`, checks only the current tab on `:q`, has no `Ctrl+r` run key, and its help omits keys. **Where the demo and this file disagree, this file wins.**

## 1. Feel

Closer to a clean nvim window than a dashboard. Whitespace separates things. No icons, spinners or animation. The only borders are the floating window and the full-size output.

## 2. Screen

| Region | Contents |
|---|---|
| Editor (~70%) | Line numbers, SQL. Dimmed when output has focus. Replaced by the runbook view during a runbook |
| Status bar | A coloured band between editor and output: mode block (`NORMAL` blue, `INSERT` green, `VISUAL`/`V-LINE` purple, `OUTPUT` cyan) · `scratch · user@host:port/db via bastion` · right-aligned `PROD ·` (prod only), access mode, transaction. Tabs join it in the connections layer. There is no top line |
| Output (~30%) | Grid, command tag, error, or connect layers; footer `N rows · ms · row r col c · name (type)` |
| Message line | Last message, else hints for the focused pane; `:` turns it into the command line |

Mode words: `READ` (dim), `WRITE` (yellow), `PROD WRITE` (red). Transaction: `TRANSACTION mm:ss` (yellow, ticking), `FAILED TRANSACTION` (red).

Floating windows sit centred over the screen with a titled border: connections, new/edit connection, saved queries, save query, live queries, export, edit cell (key picker), confirm, runbooks, keys. One at a time.

## 3. Grid

- NULL is the word `NULL`, dim. Empty string is blank.
- Columns fit content up to 36 cells; cut on grapheme boundaries with `…`.
- Truncation is text: `10,000 rows shown · limit reached · total unknown`.
- Selected cell is reverse video.

## 4. Confirmations

| Action | Confirmation |
|---|---|
| `:rw` on prod | Type the connection name |
| `:commit` on prod in write mode | Type `commit` |
| Runbook `C` (any connection) | Summary of step tags and transaction age, then type `commit` |
| Runbook `A` / `q`, kill session, delete connection, saved query in write mode (D6) | `y` / `n` |
| Overwrite saved query | `Enter` again |

A mismatched typed word clears the field and says `did not match`. Production names in confirmations are red and bold.

## 5. Color

Default theme: tokyonight (night). `theme: terminal` in `config.yaml` uses only the 16 ANSI colours so the terminal's own theme applies; individual roles can be overridden with hex colours. Code styles by role (`internal/theme`), never by literal colour.

| Role | Style |
|---|---|
| Data | Default foreground |
| Labels, NULL, hints, line numbers | Dim |
| Selected cell, list cursor | Reverse |
| Column headers, step names | Bold |
| `WRITE`, transaction timer, warnings | Yellow |
| `PROD`, `PROD WRITE`, `FAILED TRANSACTION`, errors, age > 5 min | Red |
| Done steps `✓`, success messages | Green |
| Group headings, SQL previews | Cyan |

Color never carries meaning alone: every state is also a word.

## 6. Layout rules

- Below 60 columns, hide user and host before the connection name or mode.
- Below 12 rows, hide hints first. Mode, transaction state and truncation are never hidden.
- Full-size output covers the editor; the top line and message line stay.

## 7. Keymap

**Editor, normal:** `i a o I A` insert · `h j k l w b e 0 $ gg G` move · `x dd D u` edit · `v`/`V` select · `Enter`, `Ctrl+Enter` or `Ctrl+r` run the highlighted statement (or the selection) · `Ctrl+j` output · `gt`/`gT` tab · `:` command · `?` help
**Editor, insert:** `Esc` normal · `Ctrl+Enter` or `Ctrl+r` run the highlighted statement
**Run key:** `Ctrl+Enter` needs the kitty keyboard protocol (kitty, ghostty, wezterm, foot, recent alacritty; tmux only with `extended-keys`). When Bubble Tea's `KeyboardEnhancementsMsg` reports no key disambiguation, the hint line says `Ctrl+r runs`. `Ctrl+r` always works, so vim's redo is not bound.
**Ctrl+c:** cancels a running query; when idle it behaves like `:q` (asks if any tab has an open transaction). In layer 1 it simply quits.
**Current statement:** the statement under the cursor is drawn bold and, when the editor holds more than one statement, the others are dim, so it is always clear what will run. No background colour: it would fight the user's theme. With a visual selection, the selection is what runs.
**Space prefix (normal):** `c` connections · `o` saved queries · `s` save query · `p` live queries · `r` runbook
**Output:** `h j k l` cell · `gg`/`G` first/last row · `f` full size · `e` edit cell · `x` export · `Ctrl+k` / `Esc` editor
**Connections:** `j`/`k` · `/` search · `Enter` connect · `a` add · `e` edit · `d` delete · form: `Tab` next field, `Ctrl+s` save
**Saved queries:** type to search · `Ctrl+j`/`Ctrl+k` or arrows · `Enter` paste and run
**Live queries:** `j`/`k` · `c` cancel query · `K` kill session · `r` refresh
**Export:** `j`/`k` format · `Enter` save · `y` clipboard
**Runbook:** `n` next step · `u` undo last step · `A` abort all · `C` commit · `q` abort (asks)
**Everywhere:** `Esc` closes the floating window
**Commands:** `:rw` · `:ro` · `:commit` · `:rollback` · `:help` · `:q`

**Not yet bound (Q8):** open SQL in `$EDITOR` (`v` is taken by vim's visual mode in a full editor), history, cancel own running query (assumed `Ctrl+c`). The demo's help omits the connection, export, `r` refresh, `:ro` and `:help` keys; the real help lists all of them. A test asserts that help lists every bound key.

The vim subset is deliberately small; anything longer goes to `$EDITOR`.

## 8. Words

Short sentences without blame:

`Connected to local-dev · read-only session · :rw to allow writes` · `Writes allowed on local-dev.` · `PROD WRITE enabled.` · `Committed.` · `Rolled back. Nothing was saved.` · `Failed transaction: only :rollback works now.` · `Refused: staging-api has access: read in connections.yaml.` · `:rw needs an idle session: :commit or :rollback first.` · `UPDATE ready. Nothing changes until you run it and :commit.` · `Not changed: the row changed or is gone.` · `Can't edit: this result has no table and primary key behind it.` · `Can't edit the primary key here.` · `Refused: runbook is for database "app", this is "lab".` · `Runbook aborted. Nothing was saved.` · `That is pgterm itself.` · `Saved ~/pgterm/exports/result-20261205-071204.csv (0600)` · `Sent csv to the terminal clipboard.` (delivery cannot be confirmed; the demo's "Copied" is wrong) · `xlsx is binary: save it instead.`

## 9. Accessibility

Every action has a key; no mouse. Every state is a word, so `NO_COLOR` loses nothing. pgterm is a visual TUI with no non-interactive path; exports (Markdown, CSV, JSON) are the screen-reader-friendly way to read a result.

# pgterm: Design Brief Document

## 1. Feel

Closer to a clean nvim window than a dashboard. Whitespace separates things. No boxes around panes, icons, spinners, or animation.

## 2. Main screen

```
 local-dev  app@127.0.0.1/app                                 WRITE

 id   state    payload                              updated_at
 41   failed   {"retry": 3, "url": "https://ap…     2026-11-25 08:12:04+00
 42   failed  ▌{"retry": 9, "url": "https://ap…     2026-11-25 08:12:09+00
 43   done     NULL                                 2026-11-25 08:13:40+00

 3 rows · 12 ms
 ────────────────────────────────────────────────────────────────────
 app=> select id, state, payload, updated_at from jobs
   ->  order by id limit 3;
 NORMAL
```

- Header: where you are. Grid: data. Footer: what happened. Prompt: what is next.
- In read mode the header says `READ`; with a transaction, `WRITE · IN TRANSACTION` or `FAILED TRANSACTION`.
- Truncation is text: `10,000 rows shown · limit reached · total unknown`.

## 3. JSON view

```
 payload · jsonb

 {
   "retry": 9,
   "url": "https://api.example.com"
 }

 e edit · y yank · / search · esc back
```

## 4. Edit diff

```
 public.jobs.payload   id = 42
 local-dev  app@127.0.0.1/app                                 WRITE

   {
 -   "retry": 9,
 +   "retry": 0,
     "url": "https://api.example.com"
   }

 triggers will run: jobs_audit (effects not shown)

 y save · e edit again · q discard
```

## 5. Unlocking production

```
 Enable writes on prod-main?
 ops@db.internal/app

 Type the connection name: prod-main█                     esc cancel
```

## 6. Picker

```
 queries                                                   2/41
 /lock

   operations / locks / blocked.sql
 ▌ operations / locks / current_locks.sql
```

Connections use the same layout.

## 7. Color

Use the terminal's 16 ANSI colors and background so the user's theme applies.

| Role | Style |
|---|---|
| Data | Default foreground |
| Labels, NULL, hints | Dim |
| Selected cell, active match | Reverse |
| Column headers | Bold |
| `WRITE` | Yellow |
| Production name, errors, removed lines | Red |
| Added lines | Green |

Color never carries meaning alone: state is always a word and diffs keep `+`/`-`. Production write mode reads `PROD WRITE`.

## 8. Layout rules

- The prompt grows to at most one third of the height, then scrolls.
- Below 60 columns, hide user and host before the connection name or mode.
- Columns fit content up to 40 cells; cut on grapheme boundaries with `…`.
- Below 12 rows, hide hints first. Truncation and mode are never hidden.
- `\x` shows one record vertically.

## 9. Keymap

**Prompt, insert mode**

| Key | Action |
|---|---|
| `Esc` | Normal mode |
| `Enter` | Run if complete, else new line |
| `Tab` | Complete |
| `ctrl+p` / `ctrl+n` | History |
| `ctrl+c` | Cancel query, else clear |
| `ctrl+d` | Quit when empty |

**Prompt, normal mode**

| Key | Action |
|---|---|
| `h l w b e 0 $` | Move |
| `j k` | Line, then history at the edge |
| `i a I A o` | Insert |
| `x D dd cc p u` | Edit |
| `v` | **Open in `$EDITOR`** |
| `Enter` | Run |
| `:` | Command |
| `ctrl+w` | Grid |

`v` opens the editor, as in shell vi mode. There is no visual mode.

**Grid**

| Key | Action |
|---|---|
| `h j k l`, `gg G`, `0 $`, `ctrl+d ctrl+u`, `zz` | Move |
| `/ n N` | Search |
| `Enter` | View value |
| `e` | **Edit `jsonb` in `$EDITOR`** |
| `y` / `Y` | Yank row / result as Markdown |
| `[` / `]` | Previous / next result |
| `r` | Run again |
| `i`, `ctrl+w` | Prompt |
| `?` | Help |

**Commands:** `:c` connections · `:o` queries · `:w file` write · `:rw` · `:ro` · `:help` · `:q`
**Backslash:** `\e \l \dn \dt \d name \x \? \q`

A test asserts that help lists every bound key.

## 10. Words

Short sentences without blame: `Saved.` · `Cancelled.` · `Not saved: the value changed while you were editing.` · `Can't edit: include the primary key (id) in the query.` · `Can't edit: this query reads more than one table.` · `Sent to terminal clipboard.` (delivery cannot be confirmed)

## 11. Accessibility

Every action has a key. The TUI is visual; `pgterm run` is the screen-reader-friendly reading path. JSONB cell editing has no non-TUI path in v0.1; SQL in a script is the alternative.

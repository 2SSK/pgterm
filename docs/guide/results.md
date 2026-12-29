# Results

Reading results, exporting them, `\copy`, and editing a cell.

## The sheet

- Types in the header, numbers right-aligned, NULL drawn dim (`null_string`)
  so it never looks like an empty string.
- `ctrl+j` moves into the results, `hjkl` between cells. Scrolled sideways,
  **the first column stays pinned** so every row keeps its id.
- The selected cell is always shown in full on the bottom line. `⏎` opens it
  in a window (JSON indented), `x` shows one row as fields, `y` copies it
  (OSC 52, so it works over SSH), `f` makes the results full size.
- **`Y` copies the whole row**: then `c` for CSV with its header line, or
  `j` for one JSON object, encoded exactly as `:export` writes them, so a
  pasted row and an exported one agree.
- **Results stop at `row_limit`** (1000) rows. The server stops sending, so
  a huge `SELECT` stays quick and memory stays flat; the footer says
  `first 1000 rows · more not loaded`, and `:all` runs it again in full.

## Export

`:export file.csv` writes **the result shown**: a result cut at the row
limit is exported cut, and the message says so. The extension picks the
format:

| Format | Notes |
|---|---|
| `.csv` | RFC 4180, as `COPY … CSV`: NULL is an empty field, an empty string is `""` |
| `.json` | An array of objects; numbers, booleans and `json` stay JSON; NULL is `null`; a repeated column name becomes `id_2` |
| `.md` | A GitHub table |
| `.xlsx` | One sheet with a frozen header. Numbers Excel cannot hold exactly (19-digit ids, wide `numeric`) stay text; dates stay as the server printed them; text is never a formula |

Exports are private (`0600`) and never replace a file; `:export!` does.

**`:copy`** sends the same thing to the clipboard instead of a file. It
asks `c` CSV, `j` JSON or `m` Markdown; `:copy json` names the format at
once. Like `:export` it copies the result shown, so run `:all` first for
every row. Some terminals cap how much a program may copy at once; for a
large result, export to a file.

## \copy

psql's syntax, streamed, so memory stays flat whatever the size. `ctrl+c`
cancels.

```sql
\copy (select * from orders where placed_at > now() - interval '1 day') to 'orders.csv' csv header
\copy staging_orders from 'orders.csv' csv header
```

- **`to`** writes **every row**, not only the ones shown; it never replaces a
  file.
- **`from`** writes, so it follows pgterm's rules: refused in READ; in
  WRITE it runs inside the transaction, and nothing is kept until
  `:commit`. A bad row fails the transaction until `:rollback`. Files and
  tables only: not `stdin`, a `program` or a `(query)`.

## Editing a cell

`c` on a cell, in the sheet or in the cell opened with `⏎`, opens a box
with its value. `⏎` writes an `UPDATE` into the **edits** tab with the
cursor on it; nothing is sent yet. Read it, then `:rw`, `⏎`, and `:commit`
or `:rollback`. The hint line in the edits tab says which of these comes
next.

```sql
-- pgterm edit: expects 1 row; the last condition is the value you saw
UPDATE ONLY public.orders
   SET status = 'refunded'
 WHERE id = '7'
   AND status::text IS NOT DISTINCT FROM 'paid';
```

- **A cell is editable only when the result proves its row**: the column
  comes straight from a table (not a view or an expression), and the result
  holds that table's whole primary key. Otherwise pgterm says what to add.
- **The value you saw is part of the `WHERE`**, so a row someone changed
  meanwhile is left alone (`UPDATE 0`). Anything but `UPDATE 1` is reported
  while you can still `:rollback`.
- `ctrl+n` sets NULL; an unchanged value writes nothing.
- **On a `jsonb` cell**, `c` first lists every key and element (`ship.city`,
  `tags[1]`) and `(whole value)`. The `UPDATE` changes only the chosen one
  with `jsonb_set` (`ctrl+x` removes it with `#-`), so other keys changed
  meanwhile are kept. **`(new key)`** adds one: its name (`hubUrl`, or
  `hub.slug` inside an object), then its value; it is added only while the
  key is still missing, so one added meanwhile is not overwritten.

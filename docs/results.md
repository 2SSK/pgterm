# pgterm: Results

The results sheet, row limits, export and \copy, and editing a cell.

## Results

- **A sheet, like Beekeeper's**: types in the header, striped rows, a row
  band, numbers right-aligned, NULL a dim `NULL` (configurable) so it never
  looks like an empty string. The selected cell is always shown in full on
  the bottom line; `⏎` opens it (JSON indented), `x` shows one row as
  fields, `y` copies (OSC 52, so it works over SSH).
- **Row limit: the server stops** at `row_limit` (1000) rows. Researched:
  pgcli caps at 1000; DBeaver shows 200 with "fetch next page"; pgAdmin pages
  1000 at a time but still loads everything into memory; psql streams with
  `FETCH_COUNT`. pgterm sends the extended protocol by hand with `Execute`
  MaxRows = limit + 1, as JDBC's fetch size and psql's chunked mode do:
  - the SQL is never rewritten (no added `LIMIT`);
  - nothing is cancelled, so an open transaction stays healthy;
  - a write with `RETURNING` still runs to completion; only what is shown is
    cut (the server sends no command tag then);
  - memory stays bounded: 50 million streaming rows stop at 1000 in 0.07 s.

  The footer says `first 1000 rows · more not loaded`; `:all` runs again
  without a limit. A sort, or `generate_series` in `FROM`, still does its
  work first: no client can stop that early.
- **Scrolled sideways, the first column stays pinned** on the left, after a
  thin `│`, so every row keeps its identity (usually an id) while you read
  columns further right; DataGrip and DBeaver let you pin columns by hand,
  pgterm pins the first one automatically. It is capped at 20 characters
  while pinned so a wide first column cannot crowd out the rest. The live
  queries sheet gets it too (the pid stays).
- **Column widths come from the first 1000 rows**: measuring every cell of
  250,000 rows took 10.6 s and froze the screen; 1000 take 50 ms. A wider
  value further down is cut with `…` like any long value.

## Export

Researched: Beekeeper exports what is loaded (capped) and offers "Download
full results" that re-runs and streams; DataGrip's help says exporting a
result runs the query again; psql's `\copy` streams `COPY … TO STDOUT` into
a local file. pgterm has both, named for what they do:

- **`:export file.csv|.json|.md`** writes **the result shown**. A result cut
  at the row limit is exported cut, and the message says so.
  - CSV follows RFC 4180 the way `COPY … CSV` does: NULL is an empty field,
    an empty string is `""`.
  - JSON is an array of objects: numbers and booleans stay JSON numbers and
    booleans, `json`/`jsonb` stay JSON, NULL is `null`; a repeated column
    name (two tables' `id`) becomes `id_2` so no value is lost.
  - Markdown is a GitHub table: numbers right-aligned, `|` escaped, line
    breaks as `<br>`.
  - **Excel (`.xlsx`)**, written with
    [excelize](https://github.com/qax-os/excelize)'s streaming writer, so a
    large result is not built in memory. Values keep their meaning:
    - numbers become Excel numbers only while Excel can hold them exactly
      (15 significant digits); longer ones, like 19-digit ids or wide
      `numeric`s, stay **text** so they are never silently rounded;
    - booleans are TRUE/FALSE; NULL is an empty cell;
    - dates, timestamps and everything else are the text the server
      printed, so Excel never reinterprets a time zone or a date format;
    - text is always text, **never a formula**, even when it starts with `=`;
    - a value longer than Excel's 32,767 characters is cut, and the message
      says how many were cut (`.csv` keeps them whole); a result over
      Excel's 1,048,576 rows is refused;
    - one sheet, `result`, with a bold header row that stays frozen and
      columns sized from the first rows.

    The library adds about 8.6 MB to the binary (21.4 → 30.0 MB before
    stripping debug symbols): the price of not hand-writing the xlsx
    format.
- **`\copy (query) to 'file' csv header`**, psql's syntax: the server streams
  **every row** with `COPY … TO STDOUT` straight into the file; memory stays
  flat. `ctrl+c` cancels.
- **`\copy table from 'file' csv header`** loads a file, streamed to
  `COPY … FROM STDIN` (pgconn's `CopyFrom`), so a large file is never held
  in memory. It writes, so it follows pgterm's rules rather than psql's
  autocommit:
  - a **READ** session is refused by the server (25006);
  - in **WRITE**, pgterm opens the transaction first, as for any statement,
    and shows `COPY n · loaded <file> · :commit keeps it, :rollback undoes
    it`; nothing is kept until you `:commit`;
  - a bad row ends the load with the server's error, and the transaction is
    `FAILED` until `:rollback`;
  - a missing file, or a folder, is refused before anything is sent;
  - `from` a `(query)`, `stdin` or a `program` is refused: files and tables
    only.

  Tested live: NULL (an empty field) and an empty string (`""`) stay
  apart, CSV quoting is undone, a bad row fails the transaction, and a
  read-only session refuses it.
- **Files are safe**: private (`0600`), written to a temporary file and
  renamed into place (a cancelled export leaves nothing), and **never
  overwrite** an existing file (`:export!` does; `\copy` never does).

## Editing a cell

Researched:

- **pgAdmin** lets a result be edited only when its columns come from one
  table and include all of its primary key; computed, renamed or repeated
  columns are locked; edits wait for **Save Data Changes**.
- **TablePlus** keeps GUI edits pending, shows the generated SQL in **Code
  Review**, and changes the database on **⌘S**.
- **DataGrip** edits a local copy, previews the DML, and **submits** it,
  optionally into a manual transaction.
- **DBeaver** needs a primary or unique key, or a "virtual key" (with "use
  all columns" as a shortcut its own documentation warns may change several
  rows).

The common ground: prove the row, and show the SQL before anything changes.
pgterm does both, and reuses its own safety instead of adding a second
commit system.

### Decisions

- **An edit becomes SQL in the editor, never a silent write.** `e` on a cell
  writes an `UPDATE` into the **edits** tab and puts the cursor on it. The
  "preview" is the editor; the "commit" is the transaction you already
  know: a READ session refuses it, `:rw` allows it, it runs inside a
  transaction, `:commit` or `:rollback` ends it, and `read_only`
  connections refuse it.
- **Only a proven row is editable** (pgAdmin's rule, made exact). **A table
  without a primary key is never editable**: no "all columns" guess.
- **The value you saw is part of the `WHERE`**, so a row changed by someone
  else since you loaded it is not overwritten: the `UPDATE` changes 0 rows.
- **An edit must change exactly one row.** pgterm checks the command tag
  after the run and says so if it is not `UPDATE 1`, while the transaction
  is still open.

### How it works

**1. Where each column came from** (`db.Result.Sources`). The server's
row description gives, for every result column, the oid of the table it
came from and its column number, or zero for anything computed. pgterm
keeps them with every result. Probed on a real server:

| Query shape | The server reports | So |
|---|---|---|
| `amount * 2` | nothing | read-only |
| a view | the view, not the table under it | refused by kind |
| a CTE or subquery | the real table | editable |
| `UNION` | nothing | read-only |
| a self-join | the same table and column twice | ambiguous: refused |
| `o.id AS order_id` | the real column | matched by number, not name |

**2. The catalog** (`db.Tables`). When you press `e`, one query reads, for
the tables in the result: the kind (`relkind`), the primary-key columns
(`pg_index.indisprimary`), and each column's name and whether it is
generated. Names come back through `quote_ident`, so keywords and odd
names (`"Order Items"`, a column called `select`) are quoted by the server.

**3. The proof** (`edit.Check`, a pure function). A cell is editable when:

- its column comes from an ordinary or partitioned table (not a view,
  materialized view or foreign table);
- the table has a primary key, and every key column is in the result
  **exactly once** (none missing: "the result lacks …"; one twice: "a
  self-join?");
- the column itself is in the result once, is not generated, and is not
  part of the key (the key identifies the row; changing it is a deliberate
  `UPDATE` of your own).

Each refusal is a sentence that says what to change, e.g. "the result lacks
public.customers's primary key column id: add it to the SELECT".

**4. The edit box.** It shows `table.column · key value` and the current
value. `ctrl+n` sets NULL (so the text `NULL` and SQL NULL never mix);
typing replaces it. An unchanged value writes nothing.

**5. The UPDATE** (`edit.Update`):

```sql
-- pgterm edit: expects 1 row; the last condition is the value you saw
UPDATE ONLY public.orders
   SET status = 'refunded'
 WHERE id = '7'
   AND status::text IS NOT DISTINCT FROM 'paid';
```

- **`ONLY`** for an ordinary table, so an inheritance child's row with the
  same key is never touched; not for a partitioned table, whose key is
  unique across partitions.
- **Values** are quoted as PostgreSQL's `quote_literal` does: quotes
  doubled, and an `E''` string with doubled backslashes when there is a
  backslash, so the text means the same whatever
  `standard_conforming_strings` is. The server turns the literal into the
  column's type, as it would for any typed literal.
- **The guard** compares `column::text` with the value as the server printed
  it, which works for every type, `json` included (it has no `=`), and
  `IS NOT DISTINCT FROM` matches a NULL you saw.
- **A NULL key** (a row from the empty side of an outer join) has no row to
  edit, and is refused.

**6. The edits tab.** Each `UPDATE` is appended to a tab named `edits`
(created next to the current one), and the cursor is put on it, so `⏎` runs
exactly that statement. Several edits collect there; select them to run
them together.

**7. The check after the run.** A statement starting with the
`pgterm edit: expects 1 row` line that ends with a tag other than
`UPDATE 1` gets a message: `UPDATE 0` means the row changed or went away
since you loaded it; more than 1 means `:rollback` (while the transaction is
open).

**Tested:**

- `edit` unit tests for every trap: computed, view, no key, a missing or
  partial composite key, a self-join, a column twice, a key column, a
  generated column, a join with and without the other table's key, quoting,
  `ONLY`, NULL in and out, an unchanged value, an outer join's missing row;
- `edit` live test on a real server, in a transaction rolled back: quotes,
  backslashes, unicode, `json`, `jsonb`, `timestamptz`, `bytea` and a
  30-digit `numeric` round-trip exactly, each `UPDATE` changes 1 row, and a
  row changed meanwhile is left alone (`UPDATE 0`);
- `db` live test for the catalog lookup: composite key, quoted names, a
  generated column, a table without a key, a view;
- `tui` tests: `e` → window → edits tab with the cursor on the `UPDATE`, a
  second edit below the first, refusals with their reason, unchanged values,
  and the warning after `UPDATE 0` or `UPDATE 3`.

### One key of a jsonb value

pgAdmin's JSON editor changes keys in a tree but saves the whole value;
DataGrip's docs describe a tree for viewing, and SQL (`jsonb_set`) for
changing a key. Writing the whole document back has a cost: two people
changing different keys of the same row overwrite each other. So on a
`jsonb` cell pgterm changes only the key you chose.

- **The picker** (`e` on a `jsonb` cell) lists `(whole value)` and every
  place in the document, in its order: object members and array elements,
  nested ones after their parent, shown as `ship.city`, `tags[1]`, with
  their JSON. The document is read into an ordered tree (`edit.Nodes`), so
  keys keep the order the server printed them in, and numbers keep their
  text (`1.50` stays `1.50`).
- **The value** is JSON: what you type is used as it is when it is valid
  JSON, and as a string otherwise (`app` → `"app"`); `ctrl+n` sets JSON
  `null`, not SQL NULL.
- **The UPDATE** sets that place only, and guards that place only:

  ```sql
  UPDATE ONLY public.orders
     SET meta = jsonb_set(meta, ARRAY['channel'], '"app"'::jsonb)
   WHERE id = '7'
     AND meta #> ARRAY['channel'] IS NOT DISTINCT FROM '"web"'::jsonb;
  ```

  `jsonb_set` applies to the document as it is in the database when the
  UPDATE runs, so a change someone made meanwhile to **another** key is
  kept; a change to **the same** key makes it change 0 rows. The path is a
  `text[]` of quoted literals, so a key like `odd,key"` is just a key.
- **`ctrl+x` removes** the place with `#-`, guarded the same way.
- A NULL document has no keys: it is edited as a whole.

Tested live: a key set while another key changed meanwhile (both kept), the
same key changed meanwhile (`UPDATE 0`), a nested key, an array element
replaced by an object, a key with a comma and a quote, and removing an
element.


## References

- PostgreSQL protocol: [Message flow, extended query](https://www.postgresql.org/docs/current/protocol-flow.html#PROTOCOL-FLOW-EXT-QUERY)
  (`Execute` row limit, `PortalSuspended`), [COPY](https://www.postgresql.org/docs/current/sql-copy.html),
  [psql](https://www.postgresql.org/docs/current/app-psql.html) (`\copy`, `FETCH_COUNT`, `-E`).
- Row limits elsewhere: [pgcli config](https://www.pgcli.com/config),
  [DBeaver result set navigation](https://dbeaver.com/docs/dbeaver/24.3/Navigation/),
  [psql FETCH_COUNT in chunked mode](https://postgresql.org/message-id/E1rtGf6-000t9y-TP%40gemulon.postgresql.org),
  [pgAdmin server-cursor discussion](https://postgresql.org/message-id/CA%2BOCxoyOroo%3Dv5ptoUoM-cEY_5cvQWnsLoKoTYvFEbF%3D-hTpcw%40mail.gmail.com).
- Export elsewhere: [Beekeeper data export](https://docs.beekeeperstudio.io/user_guide/data-export/),
  [DataGrip export](https://www.jetbrains.com/help/datagrip/export-data.html).

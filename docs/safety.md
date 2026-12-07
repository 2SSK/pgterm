# pgterm: Safety

Every session starts read-only; writes run in transactions you end yourself.

- **Every session starts read-only** (`default_transaction_read_only=on`):
  the server itself refuses writes (25006) until `:rw`.
- **In WRITE, the first statement opens a transaction** (pgterm sends
  `BEGIN`); the bar shows `TRANSACTION mm:ss` until `:commit` or
  `:rollback`. Nothing is ever committed behind your back.
- **Statements that cannot run in a transaction** (`VACUUM`, `CREATE
  DATABASE`, …) never get that `BEGIN`, and are refused while one is open.
- **A typed `BEGIN`/`COMMIT` is followed**, not fought: pgterm reads the
  server's transaction status after every statement.
- **Quit, switching and closing refuse an open transaction**; `:qa!` quits
  anyway and the server rolls back.
- **`read_only = true` connections** refuse `:rw` (the bar shows `READ
  ONLY`), for production. Like the read-only session, it is a guardrail
  against accidents: a typed `SET` can still change the session. Real
  protection is a database role without write grants.
- **`ctrl+c` cancels** with PostgreSQL's cancel request on a separate
  connection (through the SSH tunnel too); the session stays usable.

## When the connection is lost

A network drop, a restarted server or an idle timeout can end the session
at any moment, often mid-transaction.

- **What it means:** when a session ends, PostgreSQL rolls its transaction
  back. Nothing of an open transaction was saved, and pgterm says so.
- **The bar says `CONNECTION LOST`** instead of a stale `TRANSACTION`: the
  session reports lost as soon as the driver has closed the connection,
  never the last state the server sent.
- **Nothing is sent on it:** `:commit`, `:rollback`, running a statement
  and `space m` are refused with the same message, so no command can
  pretend to have done something. Reconnect with `space ee` and `⏎` on the
  connection, or `\c database`; `:qa` quits without the "transaction
  open" refusal, as there is none left to protect.
- **A runbook** whose connection drops before `C` is ended as rolled back,
  with certainty: its `COMMIT` was never sent.
- **Tested** through a TCP proxy the test cuts mid-transaction, on
  PostgreSQL 15 to 19, with the race detector: that test found pgterm
  writing to a connection pgconn was already closing, now refused up front.

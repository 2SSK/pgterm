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

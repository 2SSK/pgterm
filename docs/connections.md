# pgterm: Connections

Named connections, SSL, SSH tunnels, groups, switching, and where passwords live.

## Connections

- **Named connections live in `config.toml`**, pgcli-style, so they can be
  read, diffed and copied; `pgterm <name>` or `pgterm <url>` opens one.
- **Managed in pgterm too** (`space ee`): a form with fields (name, host,
  port, user, password, database), a read-only switch, and two folding
  sections, **SSL** and **SSH tunnel**, the shape of Beekeeper's and
  TablePlus's forms. Pasting a `postgres://` URL into host fills every field.
- **SSL is libpq's URL parameters** (`sslmode`, `sslrootcert`, `sslcert`,
  `sslkey`), stored in the URL, so the URL alone describes the connection.
- **SSH tunnels run inside pgterm** (`golang.org/x/crypto/ssh`), not by
  starting `ssh -L`: no extra process, the same behaviour everywhere. Keys
  come from the ssh-agent or a key file; **the bastion's host key must
  already be in `~/.ssh/known_hosts`**: an unknown or changed key is
  refused, never accepted on its own. Database host names are resolved by
  the bastion. Trade-off: `~/.ssh/config` aliases and `ProxyJump` are not
  read.
- **Groups** (`group = "production"`), like TablePlus's groups and
  DBeaver's folders: the connections window lists ungrouped connections
  first, then each group under a `── group` heading, names in order. The
  form has a group field. Marking production itself is `read_only`; a
  per-connection colour (TablePlus's tags, DBeaver's connection types) is
  not added until it is missed.
- **Switching**: `\c dbname` (same server) and the window. Each named
  connection has its own tabs and history; switching saves the open tabs and
  brings the other connection's. A switch is refused while a query runs or a
  transaction is open.

## Passwords

- **Never in `config.toml`.** A URL with a password is refused at load, so
  the file is safe to share or keep in git.
- **Order**: `PGPASSWORD`, then `~/.pgpass` (libpq's rules, applied by pgx),
  then the **system keyring**, then a prompt.
- **The keyring** (`zalando/go-keyring`: Secret Service on Linux, Keychain
  on macOS, Credential Manager on Windows), service `pgterm`, account = the
  connection's name. Written from the form or the password window; renamed
  and deleted with the connection. A missing or locked keyring is not fatal:
  the next source is tried.
- **The password window** opens when a switch is refused with 28P01 (wrong
  or missing password): `ctrl+r` shows what you type, and it can save to the
  keyring. A typed password is kept in memory for the session, so `\c` to
  another database does not ask again.
- **`password_command` was removed**: the keyring covers the need with less
  configuration.

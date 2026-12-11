# Connections

Named connections, SSL, SSH tunnels, groups, switching, and passwords.

## Named connections

Connections live in `config.toml`, so they can be read, diffed and copied:

```toml
[connections.local]
url = "postgres://me@localhost:5432/app"

[connections.prod]
url = "postgres://readonly@db.internal:5432/app?sslmode=require"
group = "work"          # listed under "work" in the connections window
read_only = true        # refuses :rw

[connections.prod.ssh]
host = "bastion.example.com"
user = "me"
key = "~/.ssh/id_ed25519"
```

`pgterm --example-config` prints a full example. Or manage them inside
pgterm: `space ee` opens the connections window, `ctrl+n`/`ctrl+e`/`ctrl+x`
add, edit and delete. Pasting a `postgres://` URL into the form's **host**
field fills every field.

- **SSL** uses libpq's URL parameters: `sslmode`, `sslrootcert`, `sslcert`,
  `sslkey`.
- **SSH tunnels** run inside pgterm, with keys from the ssh-agent or a key
  file. The bastion's host key **must already be in
  `~/.ssh/known_hosts`**; an unknown or changed key is refused.
  `~/.ssh/config` aliases and `ProxyJump` are not read.
- **Groups** (`group = "production"`) gather connections under a heading in
  the window.
- **`read_only = true`** refuses WRITE; the bar shows `READ ONLY`.

## Switching

`space ee` and `⏎` on a connection, or `tab` for this server's databases.
`\c dbname` switches database on the same server. Each connection keeps its
own tabs and history. A switch is refused while a query runs or a
transaction is open.

## Passwords

Never in `config.toml`: a URL with a password is refused, so the file is
safe to keep in git. pgterm tries, in order:

1. `PGPASSWORD`
2. `~/.pgpass`
3. the system keyring (Secret Service on Linux, Keychain on macOS), service
   `pgterm`, one entry per connection, written from the form
4. a prompt

When a password is wrong or missing during a switch, a password window
asks; it can save to the keyring. A typed password is kept in memory for
the session, so `\c` and live queries don't ask again.

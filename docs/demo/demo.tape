# The README demo. Re-render it after a UI change, from the repo root:
#
#   docker run -d --name pgterm-demo -e POSTGRES_USER=demo -e POSTGRES_PASSWORD=demo \
#     -e POSTGRES_DB=shop -p 127.0.0.1:55432:5432 postgres:18-alpine
#   docker exec -i pgterm-demo psql -q -U demo -d shop < docs/demo/seed.sql
#   vhs docs/demo/demo.tape
#
# It installs the latest release with the real installer, into a throwaway
# HOME, with XDG_CONFIG_HOME and XDG_STATE_HOME moved there too, so your own
# config, connections and tabs never show up in the recording.

Output docs/demo/pgterm.gif

Set Shell bash
Set FontSize 16
Set Width 1280
Set Height 720
Set Padding 20
Set Theme "TokyoNight"
Set WindowBar Colorful
Set TypingSpeed 45ms

Env PGPASSWORD "demo"

Hide
Type 'export HOME=$(mktemp -d) PS1="$ " && export XDG_CONFIG_HOME=$HOME/.config XDG_STATE_HOME=$HOME/.local/state PATH=$HOME/.local/bin:$PATH && mkdir -p $XDG_CONFIG_HOME/pgterm && cp docs/demo/config.toml $XDG_CONFIG_HOME/pgterm/ && clear'
Enter
Sleep 500ms
Show

# Install
Type "curl -fsSL https://raw.githubusercontent.com/2SSK/pgterm/main/scripts/install.sh | sh"
Sleep 400ms
Enter
Wait+Screen /Installed pgterm/
Sleep 1.5s

# Start: every session is READ
Type "pgterm"
Enter
Sleep 1.5s

# Completion, then run the statement under the cursor
Type "i"
Type "select name, country, plan from cust"
Sleep 1s
Tab
Type " where country is null;"
Sleep 300ms
Escape
Sleep 300ms
Enter
Sleep 2.5s

# A write in READ: the server refuses it
Type "o"
Type "update customers set country = 'US' where country is null;"
Sleep 300ms
Escape
Sleep 300ms
Enter
Sleep 2.5s

# space m: WRITE. The update runs inside a transaction you end yourself
Space
Sleep 600ms
Type "m"
Sleep 800ms
Enter
Sleep 2.5s
Type ":rollback"
Sleep 400ms
Enter
Sleep 2s

# Live queries: the server's processes
Space
Sleep 400ms
Type "a"
Sleep 3.5s
Escape
Sleep 800ms

Type ":qa"
Sleep 400ms
Enter
Sleep 1s

package tui

import tea "charm.land/bubbletea/v2"

// binding is one row of the keys window, which is the reference for every
// key pgterm binds; a test checks the important ones are in it.
type binding struct {
	group, keys, what, more string
}

var bindings = []binding{
	{"Run", "⏎", "Run the statement under the cursor", "In normal mode. The statement under the cursor is bold, the others dim. With a selection, the selection runs."},
	{"Run", "ctrl+enter", "Run, from any mode", "ctrl+r where the terminal cannot tell ctrl+enter from ⏎."},
	{"Run", "ctrl+c", "Cancel the running query", "The server stops it with 57014 and the session stays usable. When nothing runs, ctrl+c is :q."},
	{"Run", ":all", "Run again without the row limit", "Results stop at row_limit (1000) rows: the server stops producing them, so a huge SELECT stays quick. The footer then says more were not loaded; :all runs the statement under the cursor with no limit."},
	{"Run", "space ff", "Format the statement", "Also = and :fmt. Left as it was if formatting would change the query; u undoes it."},
	{"Run", `\dt \d name`, "psql meta-commands", `Also \l \dv \dm \di \ds \dn \df \du, with psql patterns such as \dt public.ord*.`},
	{"Run", `\x`, "Toggle the record view", "One row at a time, one column per line."},
	{"Run", ":export f.csv", "Export the result shown", "Also .json, .md and .xlsx. Writes the rows in the grid, as shown: a result cut at row_limit is exported cut, and the message says so. Never replaces a file; :export! does. Files are private (0600)."},
	{"Run", ":sh", "A shell on this connection", "Your $SHELL, full screen, in ~/.config/pgterm/scripts with PGHOST, PGPORT, PGUSER, PGDATABASE and the password set (a private file, removed when it exits), through this connection's SSH tunnel: psql just works. Read-only while the session is READ. exit returns to pgterm."},
	{"Run", ":sh command", "Run one command in the output pane", "Same connection as :sh; its output streams into this tab's results area while pgterm stays usable. ctrl+c stops it."},
	{"Run", ":copy", "Copy the result shown", "To the terminal clipboard (OSC 52): :copy asks c CSV · j JSON · m Markdown; :copy csv, :copy json and :copy md skip the question. Encoded as :export writes it. A result cut at row_limit is copied cut, and the message says so: :all first for every row."},
	{"Run", `\copy`, "Stream rows to or from a file", `As in psql. \copy (select …) to 'out.csv' csv header streams every row into the file (never replaces one). \copy table from 'in.csv' csv header loads a file: refused in READ; in WRITE it runs in a transaction, so :commit keeps it and :rollback undoes it. Neither holds the rows in memory; ctrl+c cancels.`},

	{"Session", "space m", "Toggle READ / WRITE", "Also :rw (allow writes) and :ro (read-only). Every session starts READ: the server refuses writes. Only with no transaction open. A connection marked read-only (READ ONLY in the bar) refuses."},
	{"Session", ":commit", "Commit the transaction", "In WRITE, the first statement opens a transaction; the bar shows TRANSACTION until you commit or roll back."},
	{"Session", ":rollback", "Roll back the transaction", "The only way out of a FAILED TRANSACTION."},
	{"Session", "space ee", "Connections", `Also :conn or a bare \c. Tab shows this server's databases.`},
	{"Session", "ctrl+r", "Show / hide the password", "In the connection form and the password window. Passwords are saved to the system keyring, never to config.toml."},
	{"Session", "space a", "Live queries", "Also :activity. A live sheet of the server's processes (pid, type, state, duration, query, …) from a second connection, refreshing itself every 2 s; this pgterm is marked ●. Every column fits the window; hjkl move, ⏎ views a cell, x shows the whole process and its full query, y copies, t copies the query into a tab, c cancels a query, K ends a session (both ask y/n), / filters, tab shows every process."},
	{"Session", "space s", "Scripts", "Also :scripts. Bash scripts and their SQL in ~/.config/pgterm/scripts: ⏎ runs a script, or opens a .sql; ctrl+e edits, ctrl+n creates one (also :script name, from a template: every-database, dump, empty), ctrl+x deletes. In a script tab, space w saves and checks it (bash -n); ⏎ saves and runs it, asking y/n in WRITE."},
	{"Session", "space r", "Runbooks", "Also :runbook. In the list, ⏎ starts one, ctrl+e edits it in a tab (space w saves and checks it), ctrl+n creates one (also :runbook name), ctrl+x deletes it. Runs a .sql file from ~/.config/pgterm/runbooks step by step in one transaction (:rw first): n runs the next step, u undoes the last, C commits after you type commit, A or q aborts. A failing step is rolled back on its own; earlier steps stay. Logged in ~/.local/state/pgterm/runbooks."},
	{"Session", `\c name`, "Switch database", "Same server and user; your tabs stay. Refused during a transaction."},

	{"Queries", "space fq", "Saved queries", "Also :queries. ⏎ opens one in a tab (or goes to its tab); ctrl+x deletes the file. They are .sql files in ~/.config/pgterm/queries, shared by every connection."},
	{"Queries", "space w", "Save as a query", "The whole tab (also :w [name] and ctrl+s; :w! replaces). In visual mode, the selection, as vim's :'<,'>w; :ws name saves the statement under the cursor. Saved queries are .sql files shared by every connection; ● means not saved."},
	{"Queries", "space fh", "History", "Also :history. Every statement run on this connection, newest first; ⏎ opens it in a tab. Kept in ~/.local/state/pgterm/history, the newest history_size (10000)."},

	{"Tabs", "space to", "New tab", "Also ctrl+t and :tabnew [name]. Tabs are kept per connection."},
	{"Tabs", "space q", "Close the tab", "Also space tx, ctrl+w and :q, which quits on the last tab. A tab with ● asks first; :q! does not. In insert mode ctrl+t and ctrl+w are vim's: ctrl+w deletes the word before the cursor."},
	{"Tabs", "H / L", "Previous / next tab", "In normal mode and in the results, as shift+h/l in a Neovim config. Also alt+h alt+l (any mode), alt+← alt+→, gT and gt."},
	{"Tabs", "alt+1 … alt+9", "Go to tab n", "Also {n}gt."},
	{"Tabs", ":tabname", "Rename the tab", ""},

	{"Results", "ctrl+j", "Go to the results", "ctrl+k or esc goes back to the editor."},
	{"Results", "hjkl", "Move between cells", "Also the arrows, 0 $ gg G, ctrl+d ctrl+u."},
	{"Results", "⏎", "Open the cell", "The whole value; JSON indented."},
	{"Results", "i", "Answer a script", "In a running script's output: type a line for its stdin (yes, a name); ⏎ sends it, esc leaves. The hint says when it waits."},
	{"Results", "tab", "Output or summary", "In a script's output: switch to the summary sheet (one row a database, from $PGTERM_RESULT) and back; o on a row jumps to that database's lines."},
	{"Results", "c", "Edit the cell", "Also from the open cell (⏎). Writes an UPDATE into the edits tab, never runs it: read it, :rw, ⏎, then :commit. Only when the result proves the row: one table, its whole primary key in the result. ctrl+n in the edit box sets NULL. On a jsonb cell, pick one key first: it is changed with jsonb_set (ctrl+x removes it), so other keys changed meanwhile are kept; (new key) adds one, name then value."},
	{"Results", "x", "Record view", ""},
	{"Results", "y", "Copy the cell", "To the terminal clipboard (OSC 52)."},
	{"Results", "Y", "Copy the row", "Then c for CSV (with its header line) or j for JSON (one object), encoded as :export writes them. Also in live queries."},
	{"Results", "f", "Full-size results", ""},

	{"Editor", "i a o", "Insert", "Also I A O. esc, or insert_escape such as jk, returns to normal. In insert mode ctrl+w deletes the word before the cursor, ctrl+u to the line's start."},
	{"Editor", "ctrl+space", "Completion", "Opens by itself as you type a word or after a dot in insert mode (ctrl+space opens it on nothing): tables after FROM and JOIN, columns of the statement's tables after SELECT, WHERE, ON, SET, a table's columns after its alias and a dot, a schema's tables after schema-dot, keywords elsewhere. ctrl+j/ctrl+k move, ⏎ or tab accepts, ctrl+e hides it for that word. The catalog is read on a second session, again after DDL is committed."},
	{"Editor", "v V", "Select characters / lines", ""},
	{"Editor", "d c y", "Delete, change, yank", "With a motion or text object: dw, ci(, yy, 2d3w. A yank also goes to the terminal clipboard (OSC 52), so SQL pastes anywhere; deletes and changes do not."},
	{"Editor", "p P", "Paste after / before", ""},
	{"Editor", "u .", "Undo / repeat", ""},
	{"Editor", "w b e", "Word motions", "Also W B E 0 ^ $ gg G f t F T ; , with counts."},
	{"Editor", "x r ~ J", "Small edits", "Also X D C s S Y."},
	{"Editor", "gc", "Comment / uncomment lines", "gcc the line (3gcc three), gc{motion} such as gcj or gcip, gc in visual mode. Lines all commented are uncommented."},
	{"Editor", "ctrl+e ctrl+y", "Scroll a line down / up", "With a count. The cursor moves only if it would leave the screen."},

	{"App", "?", "Keybindings", "Also :help. After space, a box lists the keys that can follow."},
	{"App", "alt+backspace", "Delete a word in a text box", "Also ctrl+w; alt+d deletes the next word. A word is letters, digits and _, so in a URL or path it stops at : / @ ."},
	{"App", ":qa", "Quit", "Refused during a transaction; :qa! quits anyway and the server rolls back."},
}

func helpItems() []pickItem {
	items := make([]pickItem, len(bindings))
	for i, b := range bindings {
		detail := b.more
		if detail == "" {
			detail = b.what + "."
		}
		items[i] = pickItem{id: b.keys, group: b.group, label: b.keys, note: b.what, detail: detail}
	}
	return items
}

func newHelpWindow() picker {
	p := newPicker("esc close", "Keybindings")
	p.alignRight, p.details = true, true
	return p
}

func (m *Model) openHelp() tea.Cmd {
	m.helpOpen = true
	return m.help.open(helpItems())
}

func (m *Model) helpKey(k tea.KeyPressMsg) tea.Cmd {
	if cmd, used := m.help.key(k); used {
		return cmd
	}
	switch k.String() {
	case "esc", "enter", "ctrl+c":
		m.helpOpen = false
		m.help.close()
	}
	return nil
}

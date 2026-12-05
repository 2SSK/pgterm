package tui

import (
	"context"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/workspace"
)

// Switcher opens another database on the same server (\c dbname) or another
// named connection from config.toml.
type Switcher interface {
	Database(ctx context.Context, dbname string) (Session, error)
	Connection(ctx context.Context, name string) (Session, error)
}

// ConnectionStore adds, edits and deletes named connections in config.toml
// and returns the connections as they are afterwards.
type ConnectionStore interface {
	Save(old string, c ConnectionInfo) ([]ConnectionInfo, error)
	Delete(name string) ([]ConnectionInfo, error)
}

// Session is a newly opened session. Store is set when switching to another
// named connection: that connection's saved tabs replace the open ones.
type Session struct {
	DB        database
	Name      string // connection name; "" for a URL
	Label     string
	Store     saver
	Workspace workspace.Workspace
}

// ConnectionInfo is a named connection from config.toml.
type ConnectionInfo struct {
	Name            string
	URL             string
	PasswordCommand string
	Detail          string // user@host:port/db, for the list
	Default         bool
}

type switchedMsg struct {
	what string // for messages: the database or connection
	sess Session
	err  error
}

type dbListMsg struct {
	dbs []db.DatabaseInfo
	err error
}

// connsChangedMsg ends a save or delete in the connections window.
type connsChangedMsg struct {
	conns      []ConnectionInfo
	selectName string // the connection to select afterwards
	note       string
	err        error
}

// connWindow is the connections window: a picker, plus a form for adding
// and editing, and a y/n question for deleting.
type connWindow struct {
	open     bool
	pick     picker
	dbs      []db.DatabaseInfo
	form     *connForm
	deleting string // a connection waiting for y/n
	err      string
}

type connForm struct {
	old    string // "" when adding
	fields []textinput.Model
	focus  int
	err    string
}

var formLabels = []string{"name", "url", "password_command"}

const (
	connHint = "⏎ connect · ctrl+n new · ctrl+e edit · ctrl+x delete · tab databases"
	dbHint   = "⏎ connect · tab connections"
)

func newConnWindow() connWindow {
	p := newPicker(connHint, "Connections", "Databases")
	p.details = true
	return connWindow{pick: p}
}

// currentDB is the database of the open session, from its label.
func (m Model) currentDB() string {
	return m.label[strings.LastIndex(m.label, "/")+1:]
}

func passwordSource(c ConnectionInfo) string {
	if c.PasswordCommand != "" {
		return "password from: " + c.PasswordCommand
	}
	return "password from PGPASSWORD or ~/.pgpass"
}

// connItems are the rows of the window's page: named connections, or every
// database on this server, templates last.
func (m Model) connItems() []pickItem {
	var out []pickItem
	if m.win.pick.page == 0 {
		for _, c := range m.conns {
			detail := c.URL + " · " + passwordSource(c)
			if c.Default {
				detail += " · default"
			}
			out = append(out, pickItem{id: "conn:" + c.Name, label: c.Name, note: c.Detail,
				current: c.Name == m.connName, detail: detail})
		}
		return out
	}
	for _, d := range m.win.dbs {
		detail := "owner " + d.Owner + " · " + d.Encoding
		if d.Template {
			detail += " · template"
		}
		if !d.AllowConn {
			detail += " · the server allows no connections to it (datallowconn = false)"
		}
		out = append(out, pickItem{id: "db:" + d.Name, label: d.Name, note: d.Size,
			current: d.Name == m.currentDB(), dim: !d.AllowConn, detail: detail})
	}
	return out
}

// setConnPage shows connections (0) or databases (1).
func (m *Model) setConnPage(page int) tea.Cmd {
	m.win.pick.page = page
	m.win.pick.hint = connHint
	if page == 1 {
		m.win.pick.hint = dbHint
	}
	cmd := m.win.pick.open(m.connItems())
	for i, it := range m.win.pick.items {
		if it.current {
			m.win.pick.sel = i
		}
	}
	return cmd
}

// openConnWindow shows the window and fetches this server's databases.
func (m *Model) openConnWindow() tea.Cmd {
	m.win.open, m.win.err, m.win.form, m.win.deleting = true, "", nil, ""
	focus := m.setConnPage(0)
	if m.running {
		return focus // the connection is busy; named connections still show
	}
	m.running, m.runningTab = true, 0
	d := m.db
	return tea.Batch(focus, func() tea.Msg {
		dbs, err := d.Databases(context.Background())
		return dbListMsg{dbs: dbs, err: err}
	})
}

func (m *Model) closeConnWindow() {
	m.win.open, m.win.form, m.win.deleting = false, nil, ""
	m.win.pick.close()
}

func (m *Model) connKey(k tea.KeyPressMsg) tea.Cmd {
	if m.win.form != nil {
		return m.formKey(k)
	}
	if name := m.win.deleting; name != "" {
		m.win.deleting, m.win.err = "", ""
		if k.String() == "y" {
			return m.deleteConnection(name)
		}
		return nil
	}
	m.win.err = ""
	if cmd, used := m.win.pick.key(k); used {
		return cmd
	}
	it, ok := m.win.pick.selected()
	isConn := ok && strings.HasPrefix(it.id, "conn:")
	switch k.String() {
	case "esc", "ctrl+c":
		m.closeConnWindow()
	case "tab", "shift+tab":
		return m.setConnPage(1 - m.win.pick.page)
	case "enter":
		switch {
		case !ok:
		case it.dim:
			m.win.err = it.label + " allows no connections."
		case it.current:
			m.closeConnWindow()
			m.message = "Already connected to " + it.label + "."
		case isConn:
			m.closeConnWindow()
			return m.switchConnection(it.label)
		default:
			m.closeConnWindow()
			return m.switchDatabase(it.label)
		}
	case "ctrl+n":
		if m.win.pick.page != 0 {
			return nil
		}
		return m.openForm("", ConnectionInfo{})
	case "ctrl+e":
		if !isConn {
			m.win.err = "Only named connections can be edited."
			return nil
		}
		for _, c := range m.conns {
			if c.Name == it.label {
				return m.openForm(c.Name, c)
			}
		}
	case "ctrl+x":
		switch {
		case !isConn:
			m.win.err = "Only named connections can be deleted."
		case it.current:
			m.win.err = "You are connected to " + it.label + ": switch to another first."
		default:
			m.win.deleting = it.label
		}
	}
	return nil
}

func (m *Model) openForm(old string, c ConnectionInfo) tea.Cmd {
	if m.connStore == nil {
		m.win.err = "Editing connections is not available."
		return nil
	}
	f := &connForm{old: old}
	values := []string{c.Name, c.URL, c.PasswordCommand}
	placeholders := []string{"letters, digits, - and _", "postgres://user@host:5432/db (no password)", "optional, e.g. pass show db/prod"}
	for i := range formLabels {
		ti := textinput.New()
		ti.Prompt = ""
		ti.Placeholder = placeholders[i]
		ti.SetVirtualCursor(false)
		ti.SetValue(values[i])
		f.fields = append(f.fields, ti)
	}
	m.win.form = f
	return f.fields[0].Focus()
}

func (m *Model) formKey(k tea.KeyPressMsg) tea.Cmd {
	f := m.win.form
	move := func(d int) tea.Cmd {
		f.fields[f.focus].Blur()
		f.focus = (f.focus + d + len(f.fields)) % len(f.fields)
		return f.fields[f.focus].Focus()
	}
	switch k.String() {
	case "esc":
		m.win.form = nil
		return nil
	case "tab", "down":
		return move(1)
	case "shift+tab", "up":
		return move(-1)
	case "enter", "ctrl+s":
		return m.saveConnection()
	}
	var cmd tea.Cmd
	f.fields[f.focus], cmd = f.fields[f.focus].Update(k)
	f.err = ""
	return cmd
}

func (m *Model) saveConnection() tea.Cmd {
	f := m.win.form
	c := ConnectionInfo{
		Name:            strings.TrimSpace(f.fields[0].Value()),
		URL:             strings.TrimSpace(f.fields[1].Value()),
		PasswordCommand: strings.TrimSpace(f.fields[2].Value()),
	}
	if f.old != "" && f.old == m.connName && c.Name != f.old {
		f.err = "You are connected to " + f.old + ": rename it while connected to another."
		return nil
	}
	store, old := m.connStore, f.old
	return func() tea.Msg {
		conns, err := store.Save(old, c)
		note := "Saved " + c.Name + " to config.toml."
		if old == m.connName && old != "" {
			note += " Changes apply the next time you connect."
		}
		return connsChangedMsg{conns: conns, selectName: c.Name, note: note, err: err}
	}
}

func (m *Model) deleteConnection(name string) tea.Cmd {
	store := m.connStore
	return func() tea.Msg {
		conns, err := store.Delete(name)
		return connsChangedMsg{conns: conns, note: "Deleted " + name + " from config.toml.", err: err}
	}
}

// connsChanged applies a save or delete: the list reloads; a failed save
// keeps the form open with the reason.
func (m *Model) connsChanged(msg connsChangedMsg) {
	if msg.err != nil {
		if m.win.form != nil {
			m.win.form.err = msg.err.Error()
		} else {
			m.win.err = msg.err.Error()
		}
		return
	}
	m.conns = msg.conns
	m.win.form = nil
	m.setConnPage(0)
	for i, it := range m.win.pick.matches() {
		if it.id == "conn:"+msg.selectName {
			m.win.pick.sel = i
		}
	}
	m.message = msg.note
}

// canSwitch refuses while the connection is busy or holds a transaction:
// switching would close it.
func (m *Model) canSwitch() bool {
	switch {
	case m.sw == nil:
		m.message = m.st.err.Render("Switching is not available.")
	case m.running:
		m.message = m.st.err.Render("A query is running: wait or Ctrl+C, then switch.")
	case m.tx != db.TxIdle:
		m.message = m.st.err.Render("Open transaction: :commit or :rollback before switching.")
	default:
		return true
	}
	return false
}

// switchDatabase is \c dbname: same server and user, another database. The
// open tabs stay.
func (m *Model) switchDatabase(name string) tea.Cmd {
	if !m.canSwitch() {
		return nil
	}
	m.running, m.runningTab = true, 0
	m.message = "Connecting to " + name + "…"
	sw, old := m.sw, m.db
	return func() tea.Msg {
		sess, err := sw.Database(context.Background(), name)
		if err == nil {
			_ = old.Close(context.Background()) // the new session is up; the old one goes
		}
		return switchedMsg{what: name, sess: sess, err: err}
	}
}

// switchConnection opens a named connection; its saved tabs replace the
// open ones, which are saved first.
func (m *Model) switchConnection(name string) tea.Cmd {
	if !m.canSwitch() {
		return nil
	}
	m.running, m.runningTab = true, 0
	m.message = "Connecting to " + name + "…"
	sw, old, store, ws := m.sw, m.db, m.store, m.Workspace()
	return func() tea.Msg {
		sess, err := sw.Connection(context.Background(), name)
		if err != nil {
			return switchedMsg{what: name, err: err}
		}
		if store != nil {
			_ = store.Save(ws) // best effort: the new tabs are about to replace these
		}
		_ = old.Close(context.Background())
		return switchedMsg{what: name, sess: sess}
	}
}

// switched installs a new session. It starts read-only with no transaction,
// like any new session.
func (m *Model) switched(msg switchedMsg) {
	m.running = false
	if msg.err != nil {
		m.message = m.st.err.Render("Not switched: " + msg.err.Error())
		return
	}
	m.db, m.label = msg.sess.DB, msg.sess.Label
	m.write, m.tx = false, db.TxIdle
	if msg.sess.Store != nil {
		m.store, m.connName = msg.sess.Store, msg.sess.Name
		m.tabs = nil
		m.restore(msg.sess.Workspace)
	}
	m.message = "Connected to " + msg.what + " · read-only session · :rw allows writes"
}

// connBox draws the window: the list, or the form in the same frame. cx is
// -1 when there is no text cursor to show.
func (m Model) connBox() (box string, cx, cy int) {
	if f := m.win.form; f != nil {
		return m.formBox(f)
	}
	p := m.win.pick
	switch {
	case m.win.deleting != "":
		p.hint = m.st.warn.Render("Delete " + m.win.deleting + "? y deletes · any other key keeps it")
	case m.win.err != "":
		p.hint = m.st.err.Render(m.win.err)
	default:
		p.hint = m.st.dim.Render(p.hint)
	}
	return m.st.pickerView(p, m.width, m.height), -1, 0
}

func (m Model) formBox(f *connForm) (box string, cx, cy int) {
	w, h := pickerSize(m.width, m.height)
	iw := w - 4
	title := "New connection"
	if f.old != "" {
		title = "Edit " + f.old
	}
	const labelW = 18
	var lines []string
	fieldY := make([]int, len(f.fields))
	for i, ti := range f.fields {
		ti.SetWidth(max(iw-labelW-1, 10))
		fieldY[i] = len(lines)
		label := fit(formLabels[i], labelW, false)
		if i == f.focus {
			label = m.st.header.Render(label)
		} else {
			label = m.st.dim.Render(label)
		}
		lines = append(lines, label+" "+ti.View(), "")
	}
	lines = append(lines, m.st.dim.Render("No passwords here: ~/.pgpass, PGPASSWORD or password_command."))
	if f.err != "" {
		lines = append(lines, "", m.st.err.Render(f.err))
	}
	box = m.st.frame(w, h, m.st.header.Render(title), "", m.st.dim.Render("tab next · ⏎ save · esc back"), "", lines)
	cx, cy = 2+labelW+1, 1+fieldY[f.focus]
	if c := f.fields[f.focus].Cursor(); c != nil {
		cx += c.X
	}
	return box, cx, cy
}

// centre places a window in the middle of the screen.
func (m Model) centre(box string) (x, y int) {
	return max((m.width-lipgloss.Width(box))/2, 0), max((m.height-lipgloss.Height(box))/2, 0)
}

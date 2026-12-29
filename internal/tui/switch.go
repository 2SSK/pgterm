package tui

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/workspace"
)

// Switcher opens another database on the same server (\c dbname) or another
// named connection from config.toml.
// A password, when not empty, was typed in the password window. An error
// wrapping ErrPasswordRejected opens that window.
type Switcher interface {
	Database(ctx context.Context, dbname, password string) (Session, error)
	Connection(ctx context.Context, name, password string) (Session, error)
	// Monitor opens a second session on the current database, for the
	// activity window.
	Monitor(ctx context.Context) (Monitor, error)
	// Shell is the environment for a shell on the current session:
	// read-only when readOnly.
	Shell(ctx context.Context, readOnly bool) (Shell, error)
}

// ErrPasswordRejected is a password the server refused, or none where it
// wants one.
var ErrPasswordRejected = errors.New("password rejected")

// ConnectionStore adds, edits and deletes named connections in config.toml
// and returns the connections as they are afterwards.
type ConnectionStore interface {
	// Save writes c. password nil leaves the saved password as it is;
	// pointing to "" forgets it; anything else saves it to the keyring. When
	// the connection was saved but something after it failed, it returns
	// the connections and the error.
	Save(old string, c ConnectionInfo, password *string) ([]ConnectionInfo, error)
	Delete(name string) ([]ConnectionInfo, error)
	// Password is the one saved for a connection, "" when there is none.
	Password(name string) (string, error)
	// SavePassword keeps a password typed in the password window.
	SavePassword(name, password string) error
}

// Session is a newly opened session. Store is set when switching to another
// named connection: that connection's saved tabs replace the open ones.
type Session struct {
	DB        database
	Name      string // connection name; "" for a URL
	Label     string
	Store     saver
	Workspace workspace.Workspace
	History   recorder // the connection's history, with Store
}

// ConnectionInfo is a named connection from config.toml.
type ConnectionInfo struct {
	Name     string
	URL      string
	Group    string   // a heading in the window; "" for none
	ReadOnly bool     // :rw is refused
	SSH      *SSHInfo // nil: no tunnel
	Detail   string   // user@host:port/db, for the list
	Default  bool
}

// SSHInfo is the tunnel through a bastion. Port 0 means 22.
type SSHInfo struct {
	Host string
	Port int
	User string
	Key  string
}

type switchedMsg struct {
	what string // the database or connection
	conn bool   // a named connection, not a database on this server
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

// connItems are the rows of the window's page: named connections, or every
// database on this server, templates last.
func (m Model) connItems() []pickItem {
	var out []pickItem
	if m.win.pick.page == 0 {
		// Ungrouped connections first, then each group under its heading,
		// names in order within.
		conns := slices.Clone(m.conns)
		slices.SortStableFunc(conns, func(a, b ConnectionInfo) int {
			return cmp.Or(cmp.Compare(a.Group, b.Group), cmp.Compare(a.Name, b.Name))
		})
		for _, c := range conns {
			detail := c.URL
			if s := c.SSH; s != nil {
				detail += " · through ssh " + s.User + "@" + s.Host
			}
			if c.ReadOnly {
				detail += " · read-only"
			}
			if c.Default {
				detail += " · default"
			}
			out = append(out, pickItem{id: "conn:" + c.Name, group: c.Group, label: c.Name, note: c.Detail,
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
			return m.switchConnection(it.label, "")
		default:
			m.closeConnWindow()
			return m.switchDatabase(it.label, "")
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
	if msg.err != nil && msg.conns == nil {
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
	if msg.err != nil {
		m.message = m.st.err.Render(msg.err.Error())
	}
}

// canSwitch refuses while the connection is busy or holds a transaction:
// switching would close it.
func (m *Model) canSwitch() bool {
	switch {
	case m.sw == nil:
		m.message = m.st.err.Render("Switching is not available.")
	case m.running:
		m.message = m.st.err.Render("A query is running: wait or Ctrl+C, then switch.")
	case m.bashRunning():
		m.message = m.st.err.Render("Stop the bash run first (ctrl+c): it uses this session's connection.")
	case m.tx != db.TxIdle:
		m.message = m.st.err.Render("Open transaction: :commit or :rollback before switching.")
	default:
		return true
	}
	return false
}

// switchDatabase is \c dbname: same server and user, another database. The
// open tabs stay.
func (m *Model) switchDatabase(name, password string) tea.Cmd {
	if !m.canSwitch() {
		return nil
	}
	m.running, m.runningTab = true, 0
	m.message = "Connecting to " + name + "…"
	sw, old := m.sw, m.db
	return func() tea.Msg {
		sess, err := sw.Database(context.Background(), name, password)
		if err == nil {
			_ = old.Close(context.Background()) // the new session is up; the old one goes
		}
		return switchedMsg{what: name, sess: sess, err: err}
	}
}

// switchConnection opens a named connection; its saved tabs replace the
// open ones, which are saved first.
func (m *Model) switchConnection(name, password string) tea.Cmd {
	if !m.canSwitch() {
		return nil
	}
	m.running, m.runningTab = true, 0
	m.message = "Connecting to " + name + "…"
	sw, old, store, ws := m.sw, m.db, m.store, m.Workspace()
	return func() tea.Msg {
		sess, err := sw.Connection(context.Background(), name, password)
		if err != nil {
			return switchedMsg{what: name, conn: true, err: err}
		}
		if store != nil {
			_ = store.Save(ws) // best effort: the new tabs are about to replace these
		}
		_ = old.Close(context.Background())
		return switchedMsg{what: name, conn: true, sess: sess}
	}
}

// switched installs a new session. It starts read-only with no transaction,
// like any new session. A refused password opens the password window; a
// password typed there is saved to the keyring when asked.
func (m *Model) switched(msg switchedMsg) tea.Cmd {
	m.running = false
	ask := m.ask
	m.ask = nil
	if errors.Is(msg.err, ErrPasswordRejected) {
		m.message = ""
		return m.askPassword(msg.what, msg.conn, ask != nil)
	}
	if msg.err != nil {
		m.message = m.st.err.Render("Not switched: " + msg.err.Error())
		return nil
	}
	m.db, m.label = msg.sess.DB, msg.sess.Label
	m.write, m.tx = false, db.TxIdle
	if msg.sess.Store != nil {
		m.store, m.connName, m.hist = msg.sess.Store, msg.sess.Name, msg.sess.History
		m.tabs = nil
		m.restore(msg.sess.Workspace)
	}
	m.message = "Connected to " + msg.what + " · read-only session · :rw allows writes"
	m.index, m.comp, m.ddlPending = nil, nil, false
	catalog := m.loadCatalog()
	if ask == nil || !ask.save || ask.saveAs == "" || m.connStore == nil {
		return catalog
	}
	store, name, password := m.connStore, ask.saveAs, ask.input.Value()
	return tea.Batch(catalog, func() tea.Msg {
		if err := store.SavePassword(name, password); err != nil {
			return noteMsg{m.st.err.Render("Connected, but the password was not saved: " + err.Error())}
		}
		return noteMsg{"Connected to " + name + " · password saved to the keyring · :rw allows writes"}
	})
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

// centre places a window in the middle of the screen.
func (m Model) centre(box string) (x, y int) {
	return max((m.width-lipgloss.Width(box))/2, 0), max((m.height-lipgloss.Height(box))/2, 0)
}

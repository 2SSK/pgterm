// Package tui is pgterm's screen: a SQL editor on top, output below, tabs of
// both, and a vim-style command line. It composes no SQL; it only hands the
// editor's text to the database.
package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/2SSK/pgterm/internal/complete"
	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/edit"
	"github.com/2SSK/pgterm/internal/editor"
	"github.com/2SSK/pgterm/internal/history"
	"github.com/2SSK/pgterm/internal/library"
	"github.com/2SSK/pgterm/internal/meta"
	"github.com/2SSK/pgterm/internal/sqltext"
	"github.com/2SSK/pgterm/internal/theme"
	"github.com/2SSK/pgterm/internal/workspace"
)

type database interface {
	Query(ctx context.Context, sql string, limit int) (db.Result, error)
	Batch(ctx context.Context, sql string, limit int) (db.Result, error)
	CopyTo(ctx context.Context, sql string, w io.Writer) (string, error)
	CopyFrom(ctx context.Context, sql string, r io.Reader) (string, error)
	PID() int // the server process, to mark this session in the activity window
	Tables(ctx context.Context, oids []uint32) (map[uint32]db.Table, error)
	Cancel(ctx context.Context) error
	SetWrite(ctx context.Context, write bool) error
	Begin(ctx context.Context) error
	Commit(ctx context.Context) (string, error)
	Rollback(ctx context.Context) error
	TxStatus() db.TxStatus
	Databases(ctx context.Context) ([]db.DatabaseInfo, error)
	Close(ctx context.Context) error
}

// saver keeps a connection's tabs between runs.
type saver interface {
	Save(workspace.Workspace) error
}

// queries is the saved-query library: named .sql files.
type queries interface {
	Save(slug, sql string) error
	Load(slug string) (string, error)
	Exists(slug string) bool
	File(slug string) string
	List() ([]library.Entry, error)
	Delete(slug string) error
}

type pane int

const (
	paneEditor pane = iota
	paneOutput
)

// tab is one editor and the last result run from it.
type tab struct {
	id       int
	name     string
	saved    string // slug of the saved query this tab is linked to
	runbook  string // or the path of the runbook file it edits
	script   string // or the path of the script (.sh) or SQL file it edits
	savedSQL string // its text as last saved

	hl      *sqltext.Highlighter
	hlSrc   string // the text the tokens were made from
	tokens  []editor.Token
	ed      editor.Editor
	result  db.Result
	widths  []int
	err     error
	elapsed time.Duration
	grid    gridCursor
}

type queryDoneMsg struct {
	tab     int // tab id
	result  db.Result
	err     error
	elapsed time.Duration
	note    string
	tx      db.TxStatus
}

// ThemeMsg recolours the open screen: the program sends it when the desktop's
// theme changes (SIGUSR1).
type ThemeMsg struct{ Theme theme.Theme }

// controlMsg ends a session command (:rw, :ro, :commit, :rollback).
type controlMsg struct {
	note  string
	write bool // the access mode after it
	tx    db.TxStatus
	err   error
}

type cancelSentMsg struct{ err error }

type txTickMsg struct{}

type tickMsg struct{}

type flashEndMsg struct{ tab, seq int }

// saveTickMsg fires saveDelay after a change; only the latest one saves.
type saveTickMsg struct{ gen int }

type savedMsg struct{ err error }

// querySavedMsg ends a :w.
type querySavedMsg struct {
	tab        int
	name, slug string
	sql        string
	close      bool // :wq — close the tab once saved
	err        error
}

// chrome is the lines outside the panes: tab bar, status bar, message line.
const chrome = 3

const (
	flashTime = 150 * time.Millisecond
	saveDelay = time.Second
)

type Model struct {
	db        database
	label     string
	st        styles
	store     saver   // nil: tabs are not saved
	lib       queries // nil: no saved queries
	closing   int     // id of a tab waiting for y/n before it closes
	saveGen   int
	saveAfter time.Duration // quiet time before saving

	relative bool   // editor option: relative line numbers
	escape   string // editor option: insert-mode escape keys

	sw        Switcher
	connStore ConnectionStore
	conns     []ConnectionInfo
	connName  string
	win       connWindow
	ask       *passwordPrompt // the password window, when a switch needs one
	help      picker          // the ? window
	qwin      listWindow      // saved queries
	hwin      listWindow      // history
	act       activityWindow  // live queries
	rbwin     listWindow      // runbook files
	rb        *runbookView    // the runbook in progress
	rbDir     string          // runbook files; "" for none
	scripts   string          // :sh's folder; "" for none
	shell     *Shell          // :sh has the terminal; closed when it exits
	script    *scriptRun      // the script or :sh command in an output pane
	swin      listWindow      // the scripts window (space s)
	tplwin    listWindow      // :script name asks which template
	tplName   string          // the name :script was given
	scriptAsk *scriptSpec     // in WRITE, a script waits for y/n
	rbLogDir  string          // where runbook logs go

	index      *complete.Index // the catalog for completion; nil until read
	comp       *completion     // the suggestion list, when open
	compHidden int             // ctrl+e hid the list for the word starting here; -1 none
	ddlPending bool            // a statement changed the catalog; reload when it is visible
	cedit      *cellEdit       // the edit window, when open
	copyAsk    *copyAsk        // Y or :copy asked for a format; the next key answers
	jpick      *jsonPicker     // which place of a jsonb value to edit
	hist       recorder        // nil: history is off
	hentries   []history.Entry // what the history window lists
	runSQL     string          // the text of the run in progress, for history
	stmt       *statement      // captured by space w in visual mode, for :ws
	rowLimit   int             // rows kept per result; 0: all
	helpOpen   bool
	leader     string // keys typed after space so far; " " right after space, "" when no leader sequence waits

	tabs   []tab
	cur    int // index into tabs
	nextID int

	focus  pane
	full   bool // output covers the editor
	record bool // output shows one row at a time (psql's \x)

	cellOpen bool // the selected cell is open in full
	cellTop  int  // first line of the open cell shown

	running    bool
	runningTab int // tab id; 0 while a session command runs
	started    time.Time

	write   bool        // the session allows writes (:rw)
	tx      db.TxStatus // after the last statement
	txStart time.Time

	cmdline   textinput.Model
	cmdActive bool

	outKey  string // pending first key of "gg" in the output
	message string

	width, height int

	// ctrlEnter is true once the terminal reports key disambiguation (kitty
	// keyboard protocol). Without it, Ctrl+Enter arrives as a plain Enter.
	ctrlEnter bool
}

// Options configure the screen for one session.
type Options struct {
	Label     string              // names the session in the status bar
	Workspace workspace.Workspace // saved tabs to restore
	Store     saver               // saves tabs; nil: not saved
	Library   queries             // saved queries; nil: none
	History   recorder            // this connection's history; nil: off
	RowLimit  int                 // rows kept per result; 0: all
	Theme     theme.Theme         // zero value: tokyonight

	NullString     string // how NULL reads in results; "" is "NULL"
	RelativeNumber bool
	InsertEscape   string // e.g. "jk"

	Switch         Switcher         // \c and the connections window; nil: not available
	ConnStore      ConnectionStore  // adds, edits, deletes connections; nil: read-only list
	Connections    []ConnectionInfo // named connections, for the window
	ConnectionName string           // the open one; "" for a URL

	Runbooks    string // the runbook files' folder; "" turns runbooks off
	RunbookLogs string // where each run's log goes
	Scripts     string // :sh starts here; "" turns :sh off
}

// New builds the screen for one session.
func New(d database, o Options) Model {
	if o.Theme.Name == "" {
		o.Theme = theme.TokyoNight()
	}
	if o.NullString == "" {
		o.NullString = "NULL"
	}
	ti := textinput.New()
	ti.Prompt = ":"
	ti.SetVirtualCursor(false) // the terminal's own cursor, like the editor
	m := Model{
		db: d, label: o.Label, st: newStyles(o.Theme, o.NullString), cmdline: ti,
		store: o.Store, lib: o.Library, saveAfter: saveDelay, tx: db.TxIdle,
		relative: o.RelativeNumber, escape: o.InsertEscape,
		sw: o.Switch, conns: o.Connections, connName: o.ConnectionName, win: newConnWindow(), help: newHelpWindow(), qwin: newQueriesWindow(), rowLimit: o.RowLimit, hwin: newHistoryWindow(), act: newActivityWindow(), hist: o.History,
		rbwin: newRunbooksWindow(), rbDir: o.Runbooks, rbLogDir: o.RunbookLogs, scripts: o.Scripts, swin: newScriptsWindow(), tplwin: newTemplatesWindow(), compHidden: -1,
		connStore: o.ConnStore,
	}
	m.restore(o.Workspace)
	return m
}

// restore opens the tabs of a saved workspace, or one empty tab.
func (m *Model) restore(ws workspace.Workspace) {
	lib := m.lib
	for i, t := range ws.Tabs {
		m.openTab(i, t.Name)
		m.tab().ed.SetValue(t.SQL)
		if t.Saved != "" && lib != nil {
			// A saved query deleted or edited outside pgterm shows the dot.
			if sql, err := lib.Load(t.Saved); err == nil {
				m.tab().saved, m.tab().savedSQL = t.Saved, sql
			}
		}
		if t.Runbook != "" {
			if data, err := os.ReadFile(t.Runbook); err == nil {
				m.tab().runbook, m.tab().savedSQL = t.Runbook, string(data)
			}
		}
		if t.Script != "" {
			if data, err := os.ReadFile(t.Script); err == nil {
				m.tab().script, m.tab().savedSQL = t.Script, string(data)
				if m.tab().bash() {
					m.tab().ed.SetComment("#")
				}
			}
		}
	}
	if len(m.tabs) == 0 {
		m.openTab(0, "")
	}
	m.cur = min(max(ws.Current, 0), len(m.tabs)-1)
}

// Workspace is the tabs to save: their names and SQL, and which is current.
func (m Model) Workspace() workspace.Workspace {
	ws := workspace.Workspace{Current: m.cur}
	for _, t := range m.tabs {
		ws.Tabs = append(ws.Tabs, workspace.Tab{Name: t.name, SQL: t.ed.Value(), Saved: t.saved, Runbook: t.runbook, Script: t.script})
	}
	return ws
}

// SaveTabs saves the open tabs to the current connection's store. After a
// switch that is the new connection's, so callers must not keep their own.
func (m Model) SaveTabs() error {
	if m.store == nil {
		return nil
	}
	return m.store.Save(m.Workspace())
}

func sameWorkspace(a, b workspace.Workspace) bool {
	if a.Current != b.Current || len(a.Tabs) != len(b.Tabs) {
		return false
	}
	for i := range a.Tabs {
		if a.Tabs[i] != b.Tabs[i] {
			return false
		}
	}
	return true
}

// openTab inserts a new empty tab at index i and makes it current. An empty
// name becomes "Query N".
func (m *Model) openTab(i int, name string) {
	ed := editor.New()
	ed.SetStyles(m.st.editor)
	ed.SetRelativeNumber(m.relative)
	ed.SetInsertEscape(m.escape)
	m.nextID++
	if name == "" {
		name = fmt.Sprintf("Query %d", m.nextID)
	}
	t := tab{id: m.nextID, name: name, ed: ed, hl: sqltext.NewHighlighter()}
	m.tabs = append(m.tabs[:i], append([]tab{t}, m.tabs[i:]...)...)
	m.cur = i
}

func (m *Model) tab() *tab { return &m.tabs[m.cur] }

func (m *Model) tabByID(id int) *tab {
	for i := range m.tabs {
		if m.tabs[i].id == id {
			return &m.tabs[i]
		}
	}
	return nil
}

func (m Model) Init() tea.Cmd {
	return m.loadCatalog()
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var before workspace.Workspace
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg:
		before = m.Workspace()
	}

	cmd := m.update(msg)
	m.layout()

	if before.Tabs != nil && m.store != nil && !sameWorkspace(before, m.Workspace()) {
		m.saveGen++
		gen := m.saveGen
		cmd = tea.Batch(cmd, tea.Tick(m.saveAfter, func(time.Time) tea.Msg { return saveTickMsg{gen} }))
	}
	return m, cmd
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case ThemeMsg:
		m.st = newStyles(msg.Theme, m.st.nullText)
		for i := range m.tabs {
			m.tabs[i].ed.SetStyles(m.st.editor)
		}

	case tea.KeyPressMsg:
		cmd = m.key(msg)

	case tea.PasteMsg:
		switch {
		case m.ask != nil:
			cmd = m.askPaste(msg)
		case m.cedit != nil:
			m.cedit.null = false
			cmd = updateInput(&m.cedit.input, msg)
		case m.jpick != nil:
			cmd = m.jpick.pick.paste(msg)
		case m.win.open && m.win.form != nil:
			cmd = m.formPaste(msg)
		case m.win.open:
			cmd = m.win.pick.paste(msg)
		case m.helpOpen:
			cmd = m.help.paste(msg)
		case m.qwin.open:
			cmd = m.qwin.pick.paste(msg)
		case m.hwin.open:
			cmd = m.hwin.pick.paste(msg)
		case m.rbwin.open:
			cmd = m.rbwin.pick.paste(msg)
		case m.rb != nil && m.rb.confirm == "commit":
			cmd = updateInput(&m.rb.typed, msg)
		case m.rb != nil: // nothing is typed into a runbook
		case m.act.open && m.act.filtering:
			cmd = updateInput(&m.act.filter, msg)
			m.activityRows()
		case m.cmdActive:
			cmd = updateInput(&m.cmdline, msg)
		case m.focus == paneEditor:
			m.tab().ed.Paste(msg.Content)
		}

	case queryDoneMsg:
		m.running = false
		if t := m.tabByID(msg.tab); t != nil {
			t.result, t.err, t.elapsed = msg.result, msg.err, msg.elapsed
			t.widths = m.st.colWidths(t.result)
			t.grid = gridCursor{}
			m.cellOpen = false
		}
		m.message = msg.note
		var pgErr *pgconn.PgError
		if errors.As(msg.err, &pgErr) {
			switch pgErr.Code {
			case "25006":
				m.message = "Write refused: this session is read-only. :rw allows writes."
			case "57014":
				m.message = "Query cancelled."
			}
		}
		if msg.err == nil {
			m.checkEdit(m.runSQL, msg.result)
		}
		cmd = tea.Batch(m.setTx(msg.tx), m.remember(msg), m.catalogChanged(msg.result.Tag, msg.tx))

	case controlMsg:
		m.running = false
		m.write = msg.write
		m.message = msg.note
		if msg.err != nil {
			m.message = m.st.err.Render(errorText(msg.err))
		}
		cmd = tea.Batch(m.setTx(msg.tx), m.catalogChanged("", msg.tx))

	case cancelSentMsg:
		if msg.err != nil {
			m.message = m.st.err.Render(msg.err.Error())
		}

	case txTickMsg:
		if m.tx != db.TxIdle {
			cmd = txTick()
		}

	case shellReadyMsg:
		cmd = m.shellReady(msg)

	case scriptStartMsg:
		cmd = m.scriptStart(msg)

	case scriptOutputMsg:
		cmd = m.scriptOutput(msg)

	case shellDoneMsg:
		m.shellDone(msg)

	case scriptSavedMsg:
		cmd = m.scriptSaved(msg)

	case switchedMsg:
		cmd = m.switched(msg)

	case noteMsg:
		m.message = msg.text

	case exportedMsg:
		m.exported(msg)

	case editCheckedMsg:
		cmd = m.editChecked(msg)

	case runbookMsg:
		cmd = m.runbookDone(msg)

	case runbookSavedMsg:
		cmd = m.runbookSaved(msg)

	case runbookCreatedMsg:
		m.runbookCreated(msg)

	case catalogMsg:
		m.catalogLoaded(msg)

	case monitorOpenedMsg, activityMsg, activityTickMsg, signalledMsg:
		cmd = m.activityUpdate(msg)

	case dbListMsg:
		m.running = false
		m.win.dbs = msg.dbs
		m.win.pick.items = m.connItems()
		if msg.err != nil {
			m.win.err = "Databases not listed: " + msg.err.Error()
		}

	case connsChangedMsg:
		m.connsChanged(msg)

	case passwordLoadedMsg:
		m.passwordLoaded(msg)

	case querySavedMsg:
		if msg.err != nil {
			m.message = m.st.err.Render("Not saved: " + msg.err.Error())
			break
		}
		if t := m.tabByID(msg.tab); t != nil {
			t.saved, t.savedSQL, t.name = msg.slug, msg.sql, msg.name
			m.message = "Saved " + m.lib.File(msg.slug)
			if msg.close && m.tab().id == msg.tab {
				cmd = m.closeOrQuit(false)
			}
		}

	case flashEndMsg:
		if t := m.tabByID(msg.tab); t != nil {
			t.ed.EndFlash(msg.seq)
		}

	case tickMsg:
		if m.running {
			cmd = tick()
		}

	case tea.KeyboardEnhancementsMsg:
		m.ctrlEnter = msg.SupportsKeyDisambiguation()

	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.cmdline.SetWidth(max(msg.Width-2, 1))

	case saveTickMsg:
		if msg.gen == m.saveGen && m.store != nil {
			store, ws := m.store, m.Workspace()
			cmd = func() tea.Msg { return savedMsg{err: store.Save(ws)} }
		}

	case savedMsg:
		if msg.err != nil {
			m.message = m.st.err.Render("Tabs not saved: " + msg.err.Error())
		}
	}
	return cmd
}

func (m *Model) key(k tea.KeyPressMsg) tea.Cmd {
	if m.cmdActive {
		return m.cmdKey(k)
	}
	if m.script != nil && m.script.answering {
		return m.answerKey(k)
	}
	if m.copyAsk != nil {
		return m.copyAskKey(k.String())
	}
	if m.scriptAsk != nil {
		return m.scriptAskKey(k)
	}
	if m.tplwin.open {
		return m.templatesKey(k)
	}
	if m.swin.open {
		return m.scriptsKey(k)
	}
	if m.ask != nil {
		return m.askKey(k)
	}
	if m.cedit != nil {
		return m.cellEditKey(k)
	}
	if m.jpick != nil {
		return m.jsonPickerKey(k)
	}
	if m.win.open {
		return m.connKey(k)
	}
	if m.helpOpen {
		return m.helpKey(k)
	}
	if m.qwin.open {
		return m.queriesKey(k)
	}
	if m.hwin.open {
		return m.historyKey(k)
	}
	if m.act.open {
		return m.activityKey(k)
	}
	if m.rbwin.open {
		return m.runbooksKey(k)
	}
	if m.rb != nil {
		return m.runbookKey(k)
	}
	if m.comp != nil && m.focus == paneEditor && m.tab().ed.Mode() == editor.Insert {
		if cmd, used := m.completionKey(k); used {
			return cmd
		}
	}
	if m.leader != "" {
		return m.leaderKey(k)
	}
	if m.cellOpen {
		return m.cellKey(k.String())
	}
	if m.closing != 0 {
		return m.confirmClose(k.String())
	}
	typing := m.focus == paneEditor && m.tab().ed.Mode() == editor.Insert
	if m.tabKey(k.String(), typing) {
		return nil
	}
	// H and L switch tabs, as shift+h/l in a Neovim config: in the results,
	// and in the editor's normal mode when no command is half typed.
	if key := k.String(); key == "H" || key == "L" || key == "shift+h" || key == "shift+l" {
		ed := m.tab().ed
		if m.focus == paneOutput || ed.Mode() == editor.Normal && ed.Pending() == "" {
			step := 1
			if key == "H" || key == "shift+h" {
				step = len(m.tabs) - 1
			}
			m.cur = (m.cur + step) % len(m.tabs)
			return nil
		}
	}
	switch k.String() {
	case "ctrl+s":
		return m.ctrlS()
	case "ctrl+c":
		return m.interrupt()
	case "ctrl+enter", "ctrl+r":
		return m.run()
	}
	if m.focus == paneOutput {
		if m.scriptShown() {
			if !m.script.summary {
				return m.scriptKey(k.String())
			}
			if cmd, used := m.summaryKey(k.String()); used {
				return cmd
			}
		}
		return m.outputKey(k.String())
	}
	if k.String() == "ctrl+j" {
		m.focus = paneOutput
		return nil
	}
	m.message = ""
	t := m.tab()
	if t.ed.Pending() == "" {
		mode := t.ed.Mode()
		switch {
		case k.String() == "space" && (mode == editor.Normal || mode == editor.Visual || mode == editor.VisualLine):
			m.leader = " " // in visual mode, space w saves the selection
			return nil
		case k.String() == "?" && mode == editor.Normal:
			return m.openHelp()
		}
	}
	act := t.ed.Key(k)
	m.suggest(k)
	switch act {
	case editor.Run:
		return m.run()
	case editor.Command:
		if mode := t.ed.Mode(); mode == editor.Visual || mode == editor.VisualLine {
			t.ed.Key(tea.KeyPressMsg{Code: tea.KeyEscape})
		}
		m.cmdActive = true
		m.cmdline.SetValue("")
		return m.cmdline.Focus()
	case editor.TabNext:
		m.cur = (m.cur + 1) % len(m.tabs)
	case editor.TabPrev:
		m.cur = (m.cur + len(m.tabs) - 1) % len(m.tabs)
	case editor.TabGoto:
		if n := t.ed.Count(); n >= 1 && n <= len(m.tabs) {
			m.cur = n - 1
		}
	case editor.Format:
		m.format()
	case editor.Yanked:
		// A yank also goes to the terminal clipboard (OSC 52), as with
		// Neovim's clipboard=unnamedplus, so SQL can be pasted elsewhere.
		// Deletes and changes stay in the editor's register.
		id, seq := t.id, t.ed.FlashSeq()
		return tea.Batch(
			tea.Tick(flashTime, func(time.Time) tea.Msg { return flashEndMsg{tab: id, seq: seq} }),
			tea.SetClipboard(t.ed.Register()),
		)
	}
	return nil
}

// confirmClose answers "close this unsaved tab?".
func (m *Model) confirmClose(key string) tea.Cmd {
	id := m.closing
	m.closing = 0
	m.message = ""
	if m.tab().id != id {
		return nil
	}
	switch key {
	case "y":
		m.closeTab(true)
	case "ctrl+s":
		return m.ctrlS()
	}
	return nil
}

// ctrlS saves a tab that is already a saved query; a new one first asks for
// a name on the command line, suggesting the tab's own.
func (m *Model) ctrlS() tea.Cmd {
	if m.tab().script != "" {
		return m.saveScript(false)
	}
	if m.tab().runbook != "" {
		return m.saveRunbook(false)
	}
	if m.tab().saved != "" {
		return m.saveQuery("", false, false)
	}
	m.cmdActive = true
	m.cmdline.SetValue("w " + m.tab().name)
	m.cmdline.CursorEnd()
	return m.cmdline.Focus()
}

// saveQuery saves the current tab as a named query (:w [name], Ctrl+S).
// With no name it reuses the tab's saved query, else the tab's own name.
// Saving under a name that already belongs to another file needs force.
func (m *Model) saveQuery(name string, force, closeAfter bool) tea.Cmd {
	t := m.tab()
	if m.lib == nil {
		m.message = m.st.err.Render("Saved queries are not available.")
		return nil
	}
	slug := t.saved
	switch {
	case name != "":
		slug = library.Slug(name)
	case slug == "":
		name = t.name
		slug = library.Slug(name)
	default:
		name = t.name
	}
	switch {
	case slug == "":
		m.message = m.st.err.Render(":w needs a name with letters or digits")
		return nil
	case slug != t.saved && m.lib.Exists(slug) && !force:
		m.message = m.st.err.Render(m.lib.File(slug) + " exists: :w! " + name + " replaces it")
		return nil
	}
	lib, id, sql := m.lib, t.id, t.ed.Value()
	return func() tea.Msg {
		return querySavedMsg{tab: id, name: name, slug: slug, sql: sql, close: closeAfter, err: lib.Save(slug, sql)}
	}
}

// tabKey handles the tab keys, which work in every pane and mode, except
// that while typing ctrl+t and ctrl+w are vim's insert-mode keys.
func (m *Model) tabKey(key string, typing bool) bool {
	if typing && (key == "ctrl+t" || key == "ctrl+w") {
		return false
	}
	switch key {
	case "ctrl+t":
		m.openTab(m.cur+1, "")
		m.focus = paneEditor
	case "ctrl+w":
		m.closeTab(false)
	case "alt+right", "alt+l":
		m.cur = (m.cur + 1) % len(m.tabs)
	case "alt+left", "alt+h":
		m.cur = (m.cur + len(m.tabs) - 1) % len(m.tabs)
	case "alt+1", "alt+2", "alt+3", "alt+4", "alt+5", "alt+6", "alt+7", "alt+8", "alt+9":
		if n := int(key[len(key)-1] - '0'); n <= len(m.tabs) {
			m.cur = n - 1
		}
	default:
		return false
	}
	return true
}

// interrupt is Ctrl+C: cancel the running query, else quit as :q does.
func (m *Model) interrupt() tea.Cmd {
	switch {
	case m.scriptRunning() && (!m.running || m.runningTab != m.tab().id):
		m.stopScript()
		return nil
	case m.running && m.runningTab != 0:
		m.message = "Cancelling…"
		d := m.db
		return func() tea.Msg { return cancelSentMsg{err: d.Cancel(context.Background())} }
	case m.running:
		return nil // a :commit or :rollback is in flight; let it finish
	}
	return m.quit(false)
}

// quit leaves pgterm unless a transaction is open; force discards it (the
// server rolls back when the connection closes).
// closeOrQuit is :q — vim's tab behaviour: close the current tab, and quit
// pgterm when it is the last one. Quitting keeps every tab (they are saved),
// so only closing a tab asks about unsaved SQL.
func (m *Model) closeOrQuit(force bool) tea.Cmd {
	if len(m.tabs) == 1 {
		return m.quit(force)
	}
	m.closeTab(force)
	return nil
}

func (m *Model) quit(force bool) tea.Cmd {
	if m.tx != db.TxIdle && m.tx != db.TxLost && !force {
		m.message = m.st.err.Render("Open transaction: :commit or :rollback first (:qa! quits anyway).")
		return nil
	}
	if m.scriptRunning() && !force {
		m.message = m.st.err.Render("A script is running: ctrl+c stops it (:qa! stops it and quits).")
		return nil
	}
	m.endScript()
	return tea.Quit
}

func (m *Model) cmdKey(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc", "ctrl+c":
		m.closeCmdline()
		m.stmt = nil
		return nil
	case "enter":
		line := strings.TrimSpace(m.cmdline.Value())
		m.closeCmdline()
		return m.execute(line)
	case "backspace":
		if m.cmdline.Value() == "" { // vim leaves the command line
			m.closeCmdline()
			return nil
		}
	}
	cmd := updateInput(&m.cmdline, k)
	return cmd
}

func (m *Model) closeCmdline() {
	m.cmdActive = false
	m.cmdline.Blur()
}

// execute runs an ex command. Names follow vim, with its abbreviations;
// :tabname is pgterm's own.
func (m *Model) execute(line string) tea.Cmd {
	name, arg, _ := strings.Cut(line, " ")
	arg = strings.TrimSpace(arg)
	switch name {
	case "":
		return nil
	case "q", "quit":
		return m.closeOrQuit(false)
	case "q!", "quit!":
		return m.closeOrQuit(true)
	case "qa", "qall":
		return m.quit(false)
	case "qa!", "qall!":
		return m.quit(true)
	case "wq", "x":
		if m.tab().script != "" {
			return m.saveScript(true)
		}
		if m.tab().runbook != "" {
			return m.saveRunbook(true)
		}
		return m.saveQuery(arg, false, true)
	case "rw", "ro":
		return m.setAccess(name == "rw")
	case "commit", "rollback":
		return m.endTransaction(name == "commit")
	case "tabnew", "tabe", "tabedit":
		m.openTab(m.cur+1, arg)
		m.focus = paneEditor
	case "tabname":
		if arg == "" {
			m.message = m.st.err.Render(":tabname needs a name")
			return nil
		}
		m.tab().name = arg
	case "tabc", "tabclose":
		m.closeTab(false)
	case "tabc!", "tabclose!":
		m.closeTab(true)
	case "w", "w!":
		if p := m.tab().script; p != "" {
			if arg != "" {
				m.message = m.st.err.Render("This tab is " + p + ": :w saves it there")
				return nil
			}
			return m.saveScript(false)
		}
		if m.tab().runbook != "" {
			if arg != "" {
				m.message = m.st.err.Render("This tab is the runbook " + m.tab().runbook + ": :w saves it there")
				return nil
			}
			return m.saveRunbook(false)
		}
		return m.saveQuery(arg, name == "w!", false)
	case "all":
		m.focus = paneEditor
		return m.runLimit(0)
	case "export", "export!":
		return m.exportResult(arg, name == "export!")
	case "copy":
		return m.copyCommand(arg)
	case "script":
		return m.newScript(arg)
	case "scripts":
		return m.openScripts()
	case "sh":
		if arg != "" {
			return m.runScript(scriptSpec{title: ansi.Truncate(arg, 30, "…"), name: "/bin/sh", args: []string{"-c", arg}})
		}
		return m.openShell()
	case "ws", "ws!":
		return m.saveStatement(arg, name == "ws!")
	case "fmt", "format":
		m.format()
	case "conn", "connections":
		return m.openConnWindow()
	case "help", "h":
		return m.openHelp()
	case "queries":
		return m.openQueries()
	case "history":
		return m.openHistory()
	case "activity":
		return m.openActivity()
	case "runbook", "runbooks":
		if arg != "" {
			return m.newRunbook(arg)
		}
		return m.openRunbooks()
	case "tabn", "tabnext":
		m.cur = (m.cur + 1) % len(m.tabs)
	case "tabp", "tabprevious", "tabN", "tabNext":
		m.cur = (m.cur + len(m.tabs) - 1) % len(m.tabs)
	case "tabo", "tabonly":
		if m.running && m.runningTab != m.tab().id {
			m.message = m.st.err.Render("A query is running in another tab.")
			return nil
		}
		m.tabs = []tab{*m.tab()}
		m.cur = 0
	default:
		m.message = m.st.err.Render("Not a command: " + line)
	}
	return nil
}

// control runs a session command off the event loop. Like a query it holds
// the one connection, so nothing else may run meanwhile.
func (m *Model) control(f func(d database) controlMsg) tea.Cmd {
	if m.running {
		m.message = m.st.err.Render("A query is running: wait or Ctrl+C.")
		return nil
	}
	m.running, m.runningTab = true, 0
	d := m.db
	return func() tea.Msg { return f(d) }
}

// locked reports a connection marked read_only: writes cannot be allowed.
func (m Model) locked() bool {
	for _, c := range m.conns {
		if c.Name == m.connName {
			return c.ReadOnly
		}
	}
	return false
}

func (m *Model) setAccess(write bool) tea.Cmd {
	if m.tx == db.TxLost {
		m.message = m.lostText()
		return nil
	}
	if write && m.locked() {
		m.message = m.st.err.Render(m.connName + " is read-only (read_only in config.toml): writes cannot be allowed.")
		return nil
	}
	if m.tx != db.TxIdle {
		m.message = m.st.err.Render("Access mode needs an idle session: :commit or :rollback first.")
		return nil
	}
	return m.control(func(d database) controlMsg {
		ctx := context.Background()
		if err := d.SetWrite(ctx, write); err != nil {
			return controlMsg{write: !write, tx: d.TxStatus(), err: err}
		}
		note := "Read-only session."
		if write {
			note = "Writes allowed. Each change runs in a transaction: :commit or :rollback."
		}
		return controlMsg{note: note, write: write, tx: d.TxStatus()}
	})
}

func (m *Model) endTransaction(commit bool) tea.Cmd {
	switch {
	case m.tx == db.TxLost:
		m.message = m.lostText()
		return nil
	case m.tx == db.TxIdle:
		m.message = "No transaction is open."
		return nil
	case commit && m.tx == db.TxFailed:
		m.message = m.st.err.Render("Failed transaction: only :rollback works now.")
		return nil
	}
	write := m.write
	return m.control(func(d database) controlMsg {
		ctx := context.Background()
		if !commit {
			err := d.Rollback(ctx)
			return controlMsg{note: "Rolled back. Nothing was saved.", write: write, tx: d.TxStatus(), err: err}
		}
		tag, err := d.Commit(ctx)
		note := "Committed."
		if tag == "ROLLBACK" {
			note = "Rolled back: the transaction had failed."
		}
		return controlMsg{note: note, write: write, tx: d.TxStatus(), err: err}
	})
}

// setTx records the server's transaction state and starts the header timer
// when a transaction opens.
func (m *Model) setTx(s db.TxStatus) tea.Cmd {
	opened := m.tx == db.TxIdle && (s == db.TxOpen || s == db.TxFailed)
	if s == db.TxLost && m.tx != db.TxLost {
		m.message = m.lostText()
	}
	m.tx = s
	if !opened {
		return nil
	}
	m.txStart = time.Now()
	return txTick()
}

// lostText says what a lost connection means and what to do.
func (m Model) lostText() string {
	return m.st.err.Render("Connection lost: the server rolled back any open transaction, so nothing of it was saved.") +
		" Reconnect: space ee, ⏎ on the connection (or \\c database)."
}

func txTick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return txTickMsg{} })
}

// dirty reports a tab whose SQL is not saved as a query, or has changed
// since: the dot in the tab bar. Empty tabs are never dirty.
// bash reports a tab that holds a shell script, not SQL.
func (t tab) bash() bool { return strings.HasSuffix(t.script, ".sh") }

func (t tab) dirty() bool {
	v := t.ed.Value()
	return strings.TrimSpace(v) != "" && (t.saved == "" && t.runbook == "" && t.script == "" || v != t.savedSQL)
}

// closeTab closes the current tab; a dirty one asks first unless forced.
func (m *Model) closeTab(force bool) {
	switch {
	case len(m.tabs) == 1:
		m.message = m.st.err.Render("Cannot close the last tab. :q quits.")
	case m.running && m.runningTab == m.tab().id:
		m.message = m.st.err.Render("A query is running in this tab.")
	case m.tab().dirty() && !force:
		m.closing = m.tab().id
		m.message = m.st.warn.Render(m.tab().name+" is not saved as a query.") + " y close · n keep · ctrl+s save"
	default:
		m.tabs = append(m.tabs[:m.cur], m.tabs[m.cur+1:]...)
		m.cur = min(m.cur, len(m.tabs)-1)
	}
}

// cellKey handles the open cell: scroll, copy, close.
func (m *Model) cellKey(key string) tea.Cmd {
	switch key {
	case "esc", "q", "enter":
		m.cellOpen = false
	case "j", "down":
		m.cellTop++
	case "k", "up":
		m.cellTop--
	case "y":
		return m.copyCell()
	case "c":
		m.cellOpen = false
		return m.startEdit()
	}
	return nil
}

// copyCell sends the selected cell to the terminal's clipboard (OSC 52).
// Delivery cannot be confirmed, so the message says "sent".
func (m *Model) copyCell() tea.Cmd {
	v, ok := cellValue(m.tab().result, m.tab().grid)
	switch {
	case !ok:
		return nil
	case v == nil:
		m.message = "The cell is NULL: nothing to copy."
		return nil
	}
	m.message = "Sent the cell to the terminal clipboard."
	return tea.SetClipboard(string(v))
}

// outputKey moves the grid's cell cursor; layout() then scrolls to it.
func (m *Model) outputKey(key string) tea.Cmd {
	pending := m.outKey
	m.outKey = ""
	_, out := m.split()
	page := max(visibleRows(out)/2, 1)
	g := &m.tab().grid

	switch key {
	case "ctrl+k", "esc":
		m.focus, m.full = paneEditor, false
	case "f":
		m.full = !m.full
	case "enter":
		if _, ok := cellValue(m.tab().result, *g); ok {
			m.cellOpen, m.cellTop = true, 0
		}
	case "?":
		return m.openHelp()
	case "c":
		return m.startEdit()
	case "x":
		m.record = !m.record
	case "y":
		return m.copyCell()
	case "Y":
		m.askRowCopy(m.tab().result, g.row)
	case "j", "down":
		g.row++
	case "k", "up":
		g.row--
	case "h", "left":
		g.col--
	case "l", "right":
		g.col++
	case "0", "home":
		g.col = 0
	case "$", "end":
		g.col = len(m.tab().result.Columns) - 1
	case "ctrl+d":
		g.row += page
	case "ctrl+u":
		g.row -= page
	case "G":
		g.row = len(m.tab().result.Rows) - 1
	case "g":
		if pending == "g" {
			g.row = 0
		} else {
			m.outKey = "g"
		}
	}
	return nil
}

// layout pushes sizes and focus into every tab's editor and keeps the output
// scroll in range.
func (m *Model) layout() {
	ed, out := m.split()
	for i := range m.tabs {
		t := &m.tabs[i]
		if ed > 0 { // a hidden editor keeps its size and scroll
			t.ed.SetSize(m.width, ed)
		}
		t.ed.SetFocused(i == m.cur && m.focus == paneEditor && !m.cmdActive)
		if v := t.ed.Value(); i == m.cur && v != t.hlSrc {
			t.hlSrc, t.tokens = v, nil
			spans := t.hl.Spans
			if t.bash() {
				spans = sqltext.HighlightBash
			}
			for _, s := range spans(v) {
				t.tokens = append(t.tokens, editor.Token{Start: s.Start, End: s.End, Kind: int(s.Kind)})
			}
		}
		t.grid = fitCursor(t.grid, len(t.result.Rows), t.widths, m.width, out)
	}
	m.sizeInputs()
}

// sizeInputs gives the open windows' text fields the width they are drawn
// at. bubbles scrolls a field only within the width it was given, so a field
// drawn narrower than it knows lets a long value, and the cursor, run out of
// the window.
func (m *Model) sizeInputs() {
	if f := m.win.form; f != nil {
		w := formInputWidth(m.width, m.height)
		for i := range f.fields {
			f.fields[i].SetWidth(w)
		}
	}
	if a := m.ask; a != nil {
		a.input.SetWidth(askInputWidth(m.width))
	}
	if c := m.cedit; c != nil {
		c.input.SetWidth(cellInputWidth(m.width))
	}
}

// format lays out the selection, or the statement under the cursor, in
// place as one undo step. When the formatter would change the query itself,
// the text stays as it was.
func (m *Model) format() {
	ed := &m.tab().ed
	value := ed.Value()
	start, end, ok := ed.Selection()
	if !ok {
		st, found := sqltext.At(sqltext.Split(value), ed.Offset())
		if !found {
			m.message = "Nothing to format."
			return
		}
		start, end = st.Start, st.End
	}
	out, err := sqltext.Format(value[start:end])
	switch {
	case err != nil:
		m.message = m.st.err.Render("Not formatted: " + err.Error() + ". The SQL is unchanged.")
	case out == value[start:end]:
		m.message = "Already formatted."
	default:
		ed.ReplaceRange(start, end, out)
		m.message = "Formatted. u undoes it."
	}
}

// target returns the SQL a run key would send: the visual selection when
// there is one, else the statement under the cursor.
func (m Model) target() (sql string, statements int) {
	ed := m.tabs[m.cur].ed
	value := ed.Value()
	if s, e, ok := ed.Selection(); ok {
		sel := value[s:e]
		return sel, len(sqltext.Split(sel))
	}
	st, ok := sqltext.At(sqltext.Split(value), ed.Offset())
	if !ok {
		return "", 0
	}
	return value[st.Start:st.End], 1
}

// metaCommand turns a psql backslash line into its catalog query. done
// means it was handled here (a display toggle or an error) and nothing runs.
func (m *Model) metaCommand(sql string, statements int) (query string, isMeta bool, run tea.Cmd, done bool) {
	if !strings.HasPrefix(strings.TrimSpace(sql), `\`) && !strings.Contains(sql, "\n\\") {
		return sql, false, nil, false
	}
	if statements > 1 {
		m.message = m.st.err.Render("A meta-command runs on its own: put the cursor on it, without a selection.")
		return "", true, nil, true
	}
	cmd, err := meta.Parse(sql)
	switch {
	case err != nil:
		m.message = m.st.err.Render(err.Error())
		return "", true, nil, true
	case cmd.Connect && cmd.Database == "":
		return "", true, m.openConnWindow(), true
	case cmd.Connect:
		return "", true, m.switchDatabase(cmd.Database, ""), true
	case cmd.Copy != nil && cmd.Copy.From:
		return "", true, m.copyIn(*cmd.Copy, strings.TrimSpace(sql)), true
	case cmd.Copy != nil:
		return "", true, m.copyOut(*cmd.Copy, strings.TrimSpace(sql)), true
	case cmd.Record:
		m.record = !m.record
		m.message = "Record view off."
		if m.record {
			m.message = "Record view on: one row at a time. \\x again for the sheet."
		}
		return "", true, nil, true
	}
	return cmd.SQL, true, nil, false
}

// run starts the target SQL off the event loop. One connection means one
// query at a time, across all tabs.
func (m *Model) run() tea.Cmd {
	if strings.HasSuffix(m.tab().script, ".sh") {
		return m.runScriptTab()
	}
	return m.runLimit(m.rowLimit)
}

// runLimit runs the statement under the cursor (or the selection), keeping
// at most limit rows; :all runs it with no limit.
func (m *Model) runLimit(limit int) tea.Cmd {
	if m.running {
		if m.runningTab != m.tab().id {
			m.message = "A query is still running in another tab."
		}
		return nil
	}
	sql, n := m.target()
	if n == 0 {
		return nil
	}
	if m.scriptShown() {
		if m.scriptRunning() {
			m.message = m.st.err.Render("A script runs in this tab's results: run queries in another tab (space to).")
			return nil
		}
		m.script = nil
	}
	typed := strings.TrimSpace(sql)
	sql, isMeta, metaCmd, done := m.metaCommand(sql, n)
	if done {
		return metaCmd // \c still works: it is how a lost session reconnects
	}
	if m.tx == db.TxLost {
		m.message = m.lostText()
		return nil
	}
	// Q1: VACUUM and friends cannot run in a transaction block, so they never
	// get pgterm's BEGIN and are refused while one is open.
	noTx := n == 1 && sqltext.NoTransaction(sql)
	if noTx && m.tx != db.TxIdle {
		m.message = m.st.err.Render("This statement cannot run inside a transaction: :commit or :rollback first.")
		return nil
	}
	// D1: in write mode the first statement opens a transaction, unless the
	// SQL manages transactions itself.
	begin := m.write && m.tx == db.TxIdle && !noTx && !isMeta && !sqltext.TransactionControl(sql)

	m.running, m.runningTab = true, m.tab().id
	m.started = time.Now()
	m.runSQL = typed
	m.message = ""

	d, id := m.db, m.tab().id
	query := func() tea.Msg {
		ctx := context.Background()
		start := time.Now()
		done := queryDoneMsg{tab: id}
		if begin {
			if err := d.Begin(ctx); err != nil {
				done.err, done.tx = err, d.TxStatus()
				return done
			}
		}
		if n > 1 {
			done.result, done.err = d.Batch(ctx, sql, limit)
			done.note = fmt.Sprintf("%d statements ran · last result shown", n)
		} else {
			done.result, done.err = d.Query(ctx, sql, limit)
		}
		done.elapsed, done.tx = time.Since(start), d.TxStatus()
		return done
	}
	return tea.Batch(query, tick())
}

func tick() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
}

// split returns the editor and output heights: 70/30 of what the chrome
// leaves, or everything for the output when it is full size.
func (m Model) split() (editor, output int) {
	if m.full {
		return 0, max(m.height-chrome, 1)
	}
	body := max(m.height-chrome, 2)
	editor = max(body*70/100, 1)
	return editor, body - editor
}

func (m Model) hint() string {
	run := "ctrl+r"
	if m.ctrlEnter {
		run = "ctrl+enter"
	}
	t := m.tabs[m.cur]
	switch mode := t.ed.Mode(); {
	case m.scriptShown() && m.scriptRunning() && m.script.partial != "" && !m.script.answering:
		return "the script waits for input: ctrl+j, then i answers · ctrl+c stops it"
	case m.scriptShown() && m.focus == paneOutput && !m.script.summary && m.scriptRunning():
		return "j k scroll · G follow · tab summary · i answers · ctrl+c stops · esc editor"
	case m.scriptShown() && m.focus == paneOutput && !m.script.summary:
		return "j k scroll · G follow · tab summary · esc editor"
	case m.scriptShown() && m.focus == paneOutput:
		return "hjkl move · tab output · o its lines · y copy · Y row · :export · esc editor"
	case m.rb != nil && m.focus == paneEditor:
		return "n next step · u undo the last · C commit · A abort · ctrl+j results · ctrl+c cancels a step"
	case m.focus == paneOutput:
		return "hjkl move · c edit · ⏎ view · x record · y copy · Y row · f full · esc editor"
	case mode == editor.Insert:
		return "esc normal · " + run + " run"
	case mode == editor.Normal && m.tx == db.TxFailed:
		return "the transaction failed: :rollback ends it · ? keys"
	case mode == editor.Normal && m.tx == db.TxOpen:
		return ":commit keeps it · :rollback undoes it · ⏎ run · ctrl+j results · ? keys"
	case mode == editor.Normal && t.name == editTab && strings.Contains(t.ed.Value(), edit.ExpectOneRow) && !m.write:
		return "⏎ runs this UPDATE once :rw allows writes · ? keys"
	case mode == editor.Normal && t.name == editTab && strings.Contains(t.ed.Value(), edit.ExpectOneRow):
		return "⏎ runs this UPDATE · then :commit or :rollback · ? keys"
	case mode == editor.Normal:
		return "? keys · i insert · ⏎ run · ctrl+j results · space ee connections · :rw writes · H/L tabs"
	default:
		return run + " run selection · y yank · d delete · esc cancel"
	}
}

// output is what the lower pane shows for the current tab.
func (m Model) output(width, height int) string {
	t := m.tabs[m.cur]
	switch {
	case m.running && m.runningTab == t.id:
		return m.st.dim.Render(fmt.Sprintf("running… %.1fs", time.Since(m.started).Seconds()))
	case t.err != nil:
		return m.st.err.Render(errorText(t.err))
	case m.scriptShown() && !m.script.summary:
		return m.scriptPane(width, height)
	case len(t.result.Columns) > 0 && m.record:
		return m.st.recordView(t.result, t.grid, width, height)
	case len(t.result.Columns) > 0:
		return m.st.grid(gridView{
			res: t.result, widths: t.widths, width: width, height: height,
			cur: t.grid, focused: m.focus == paneOutput, elapsed: t.elapsed,
		})
	default:
		return t.result.Tag
	}
}

// cellLine is the selected cell in full, for the message line: the grid
// cuts long values.
func (m Model) cellLine() string {
	t := m.tabs[m.cur]
	g := t.grid
	var v []byte
	if row := t.result.Rows[g.row]; g.col < len(row) {
		v = row[g.col]
	}
	text := m.st.null.Render(m.st.nullText)
	if v != nil {
		text = strings.NewReplacer("\r\n", "↵", "\n", "↵", "\r", "↵", "\t", " ").Replace(string(v))
	}
	return m.st.header.Render(t.result.Columns[g.col]+": ") + text
}

func errorText(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return fmt.Sprintf("%s %s %s", pgErr.Severity, pgErr.Code, pgErr.Message)
	}
	return "error: " + err.Error()
}

func (m Model) highlight() editor.Highlight {
	ed := m.tabs[m.cur].ed
	tokens := m.tabs[m.cur].tokens
	if _, _, sel := ed.Selection(); sel || m.tabs[m.cur].bash() {
		return editor.Highlight{Tokens: tokens}
	}
	stmts := sqltext.Split(ed.Value())
	st, ok := sqltext.At(stmts, ed.Offset())
	return editor.Highlight{Start: st.Start, End: st.End, On: ok, DimOthers: len(stmts) > 1, Tokens: tokens}
}

// tabBar draws the tabs as pages across the top. When they overflow, tabs
// are dropped from the side away from the current one.
func (m Model) tabBar() string {
	labels := make([]string, len(m.tabs))
	for i, t := range m.tabs {
		style := m.st.tabOther
		if i == m.cur {
			style = m.st.tabCurrent
		}
		labels[i] = style.Render(" " + t.name + " ")
		if t.dirty() {
			labels[i] += style.Foreground(m.st.theme.CursorLineNr).Render("● ")
		}
	}
	sep := m.st.border.Render("│")
	width := func(from, to int) int {
		w := 0
		for _, l := range labels[from:to] {
			w += ansi.StringWidth(l) + 1
		}
		return w
	}
	from, to := 0, len(labels)
	for width(from, to) > m.width && to-from > 1 {
		if m.cur-from > to-1-m.cur {
			from++
		} else {
			to--
		}
	}
	bar := strings.Join(labels[from:to], sep) + sep
	if from > 0 {
		bar = m.st.dim.Render("‹") + bar
	}
	if to < len(labels) {
		bar += m.st.dim.Render("›")
	}
	return ansi.Truncate(bar, m.width, "")
}

// statusLine is the band between editor and output, one tone as in vim:
// the mode word in its colour, the
// tabs, the session, a half-typed command and the access mode.
func (m Model) statusLine() string {
	ed := m.tabs[m.cur].ed
	word, fg := ed.Mode().String(), m.st.theme.Normal
	switch {
	case m.cmdActive:
		word = "COMMAND"
	case m.focus == paneOutput:
		word, fg = "OUTPUT", m.st.theme.Output
	case ed.Mode() == editor.Insert:
		fg = m.st.theme.Insert
	case ed.Mode() == editor.Visual || ed.Mode() == editor.VisualLine:
		fg = m.st.theme.Visual
	}
	left := m.st.mode.Foreground(fg).Render(word)
	right := m.st.status.Render(ed.Pending()+" ") + m.accessText()

	room := max(m.width-ansi.StringWidth(left)-ansi.StringWidth(right), 0)
	mid := ansi.Truncate(" "+m.label, room, "…")
	mid += strings.Repeat(" ", room-ansi.StringWidth(mid))
	return ansi.Truncate(left+m.st.status.Render(mid)+right, m.width, "")
}

// accessText is the right end of the status bar: the transaction, if any,
// then the access mode. Each state is a word, never colour alone.
func (m Model) accessText() string {
	s := ""
	if m.scriptRunning() {
		s = m.st.write.Render("▶ "+m.script.spec.title) + " "
	}
	switch m.tx {
	case db.TxOpen:
		d := time.Since(m.txStart).Truncate(time.Second)
		s = m.st.write.Render(fmt.Sprintf("TRANSACTION %02d:%02d", int(d.Minutes()), int(d.Seconds())%60))
	case db.TxFailed:
		s = m.st.failed.Render("FAILED TRANSACTION")
	case db.TxLost:
		return m.st.failed.Render("CONNECTION LOST")
	}
	if m.write {
		return s + m.st.write.Render("WRITE")
	}
	if m.locked() {
		return s + m.st.read.Render("READ ONLY")
	}
	return s + m.st.read.Render("READ")
}

func (m Model) View() tea.View {
	ed, out := m.split()
	pane := lipgloss.NewStyle().Width(m.width).Height(out).MaxHeight(out)
	t := m.tabs[m.cur]

	parts := []string{m.tabBar()}
	switch {
	case m.full:
	case m.rb != nil:
		parts = append(parts, m.runbookPane(m.width, ed))
	default:
		parts = append(parts, t.ed.View(m.highlight()))
	}
	parts = append(parts, m.statusLine(), pane.Render(m.output(m.width, out)))

	switch {
	case m.cmdActive:
		parts = append(parts, m.cmdline.View())
	case m.leader != "":
		parts = append(parts, m.st.dim.Render(strings.TrimSpace("space "+strings.TrimPrefix(m.leader, " "))+" …  esc cancels"))
	case m.message != "":
		parts = append(parts, ansi.Truncate(m.message, m.width, "…"))
	case m.focus == paneOutput && len(t.result.Columns) > 0 && len(t.result.Rows) > 0 && (!m.scriptShown() || m.script.summary):
		parts = append(parts, ansi.Truncate(m.cellLine(), m.width, "…"))
	default:
		parts = append(parts, ansi.Truncate(m.st.dim.Render(m.hint()), m.width, "…"))
	}

	content := lipgloss.JoinVertical(lipgloss.Left, parts...)
	var winCursor *tea.Cursor
	overlay := func(box string, cx, cy int) {
		x, y := m.centre(box)
		content = lipgloss.NewCompositor(
			lipgloss.NewLayer(content),
			lipgloss.NewLayer(box).X(x).Y(y).Z(1),
		).Render()
		if cx >= 0 {
			winCursor = tea.NewCursor(x+cx, y+cy)
			winCursor.Shape = tea.CursorBar
		}
	}
	if m.win.open {
		overlay(m.connBox())
	}
	if m.qwin.open {
		overlay(m.listBox(m.qwin, "Delete "+m.qwin.deleting+".sql?"), -1, 0)
	}
	if m.hwin.open {
		overlay(m.listBox(m.hwin, ""), -1, 0)
	}
	if m.rbwin.open {
		overlay(m.listBox(m.rbwin, "Delete "+filepath.Base(m.rbwin.deleting)+"?"), -1, 0)
	}
	if m.swin.open {
		overlay(m.listBox(m.swin, "Delete "+filepath.Base(m.swin.deleting)+"?"), -1, 0)
	}
	if m.tplwin.open {
		overlay(m.listBox(m.tplwin, ""), -1, 0)
	}
	if m.act.open {
		overlay(m.activityBox())
		switch m.act.view {
		case viewCell:
			overlay(m.st.cellBox(m.act.res, m.act.cur, "y copy · esc close", m.width, m.height, m.act.viewTop), -1, 0)
		case viewProcess:
			title, text := m.processText()
			overlay(m.st.textBox(title, text, false, "y copy · esc close", m.width, m.height, m.act.viewTop), -1, 0)
		}
	}
	if m.ask != nil {
		overlay(m.askBox())
	}
	if m.jpick != nil {
		p := m.jpick.pick
		p.hint = m.st.dim.Render(p.hint)
		overlay(m.st.pickerView(p, m.width, m.height), -1, 0)
	}
	if m.cedit != nil {
		overlay(m.cellEditBox())
	}
	if m.helpOpen {
		p := m.help
		p.hint = m.st.dim.Render(p.hint)
		overlay(m.st.pickerView(p, m.width, m.height), -1, 0)
	}
	if m.leader != "" {
		box := m.whichKeyBox()
		content = lipgloss.NewCompositor(
			lipgloss.NewLayer(content),
			lipgloss.NewLayer(box).X(0).Y(max(m.height-1-lipgloss.Height(box), 0)).Z(1),
		).Render()
	}
	if m.comp != nil && !m.full {
		box, x, y := m.completionBox()
		content = lipgloss.NewCompositor(
			lipgloss.NewLayer(content),
			lipgloss.NewLayer(box).X(x).Y(y).Z(1),
		).Render()
	}
	if m.cellOpen {
		box := m.st.cellBox(t.result, t.grid, "c edit · y copy · esc close", m.width, m.height, m.cellTop)
		x := max((m.width-lipgloss.Width(box))/2, 0)
		y := max((m.height-lipgloss.Height(box))/2, 0)
		content = lipgloss.NewCompositor(
			lipgloss.NewLayer(content),
			lipgloss.NewLayer(box).X(x).Y(y).Z(1),
		).Render()
	}
	v := tea.NewView(content)
	v.AltScreen = true
	v.BackgroundColor = m.st.theme.Bg
	v.ForegroundColor = m.st.theme.Fg
	switch {
	case m.win.open || m.helpOpen || m.ask != nil || m.act.open || m.cedit != nil:
		v.Cursor = winCursor
	case m.cmdActive:
		if c := m.cmdline.Cursor(); c != nil {
			c.Y = m.height - 1 // the message line
			c.Shape = tea.CursorBar
			v.Cursor = c
		}
	case m.cellOpen, m.rb != nil:
	case m.focus == paneEditor && !m.full && ed > 0:
		x, y := t.ed.ScreenCursor()
		c := tea.NewCursor(x, y+1) // below the tab bar
		if t.ed.Mode() == editor.Insert {
			c.Shape = tea.CursorBar
		}
		v.Cursor = c
	}
	return v
}

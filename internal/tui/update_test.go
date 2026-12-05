package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/editor"
	"github.com/2SSK/pgterm/internal/theme"
	"github.com/2SSK/pgterm/internal/workspace"
)

// fakeDB stands in for a session and mimics the server's transaction state.
type fakeDB struct {
	result   db.Result
	queryErr error
	query    string
	batch    string
	calls    int
	log      []string // Begin, Commit, Rollback, SetWrite, Cancel, Query
	tx       db.TxStatus
}

func (f *fakeDB) status() db.TxStatus {
	if f.tx == 0 {
		return db.TxIdle
	}
	return f.tx
}

func (f *fakeDB) ran(sql string) (db.Result, error) {
	f.calls++
	f.log = append(f.log, "Query")
	if f.queryErr != nil && f.status() == db.TxOpen {
		f.tx = db.TxFailed
	}
	return f.result, f.queryErr
}

func (f *fakeDB) Query(_ context.Context, sql string) (db.Result, error) {
	f.query = sql
	return f.ran(sql)
}

func (f *fakeDB) Batch(_ context.Context, sql string) (db.Result, error) {
	f.batch = sql
	return f.ran(sql)
}

func (f *fakeDB) Cancel(context.Context) error { f.log = append(f.log, "Cancel"); return nil }

func (f *fakeDB) SetWrite(_ context.Context, write bool) error {
	f.log = append(f.log, fmt.Sprintf("SetWrite(%v)", write))
	return nil
}

func (f *fakeDB) Begin(context.Context) error {
	f.log = append(f.log, "Begin")
	f.tx = db.TxOpen
	return nil
}

func (f *fakeDB) Commit(context.Context) (string, error) {
	f.log = append(f.log, "Commit")
	tag := "COMMIT"
	if f.status() == db.TxFailed {
		tag = "ROLLBACK"
	}
	f.tx = db.TxIdle
	return tag, nil
}

func (f *fakeDB) Rollback(context.Context) error {
	f.log = append(f.log, "Rollback")
	f.tx = db.TxIdle
	return nil
}

func (f *fakeDB) TxStatus() db.TxStatus { return f.status() }

var (
	ctrlEnter = tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl}
	ctrlR     = tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}
	ctrlC     = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	ctrlJ     = tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl}
	ctrlK     = tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl}
	enter     = tea.KeyPressMsg{Code: tea.KeyEnter}
	esc       = tea.KeyPressMsg{Code: tea.KeyEscape}
)

func char(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Text: string(r)} }

func update(t *testing.T, m Model, msgs ...tea.Msg) (Model, tea.Cmd) {
	t.Helper()
	var cmd tea.Cmd
	for _, msg := range msgs {
		next, c := m.Update(msg)
		got, ok := next.(Model)
		if !ok {
			t.Fatalf("Update returned %T, want Model", next)
		}
		m, cmd = got, c
	}
	return m, cmd
}

func typeKeys(t *testing.T, m Model, s string) Model {
	t.Helper()
	for _, r := range s {
		m, _ = update(t, m, char(r))
	}
	return m
}

func withSQL(f *fakeDB, sql string) Model {
	m := New(f, Options{Label: "u@h:5432/app"})
	m, _ = updateNoT(m, tea.WindowSizeMsg{Width: 80, Height: 30})
	m.tab().ed.SetValue(sql)
	return m
}

func updateNoT(m Model, msg tea.Msg) (Model, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}

// done runs a command and returns the queryDoneMsg it produced, looking
// inside batches; ticks are skipped.
func done(t *testing.T, cmd tea.Cmd) queryDoneMsg {
	t.Helper()
	if cmd == nil {
		t.Fatal("want a command")
	}
	switch msg := cmd().(type) {
	case queryDoneMsg:
		return msg
	case tea.BatchMsg:
		for _, c := range msg {
			if c == nil {
				continue
			}
			if d, ok := c().(queryDoneMsg); ok {
				return d
			}
		}
	}
	t.Fatal("command produced no queryDoneMsg")
	return queryDoneMsg{}
}

func TestRunKeys(t *testing.T) {
	for name, key := range map[string]tea.KeyPressMsg{"ctrl+enter": ctrlEnter, "ctrl+r": ctrlR, "enter in normal": enter} {
		t.Run(name, func(t *testing.T) {
			f := &fakeDB{result: db.Result{Tag: "SELECT 0"}}
			m, cmd := update(t, withSQL(f, "SELECT 1"), key)

			if !m.running {
				t.Fatal("want running=true")
			}
			if f.calls != 0 {
				t.Fatal("query must run inside the command, not in Update")
			}
			done(t, cmd)
			if f.query != "SELECT 1" {
				t.Errorf("query = %q, want SELECT 1", f.query)
			}
			if m.tab().ed.Value() != "SELECT 1" {
				t.Errorf("run key changed the editor to %q", m.tab().ed.Value())
			}
		})
	}
}

func TestRunsStatementUnderCursor(t *testing.T) {
	f := &fakeDB{}
	m := withSQL(f, "select 1;\nselect 2;\nselect 3;")
	_, cmd := update(t, m, char('j'), ctrlR)
	done(t, cmd)
	if f.query != "select 2;" {
		t.Errorf("ran %q, want the statement under the cursor", f.query)
	}
}

func TestRunsSelection(t *testing.T) {
	t.Run("one statement goes through Query", func(t *testing.T) {
		f := &fakeDB{}
		m := withSQL(f, "select 1 + 2;")
		_, cmd := update(t, m, char('v'), char('e'), ctrlR)
		d := done(t, cmd)
		if f.query != "select" || d.note != "" {
			t.Errorf("query %q note %q", f.query, d.note)
		}
	})
	t.Run("several statements go through Batch", func(t *testing.T) {
		f := &fakeDB{}
		m := withSQL(f, "select 1;\nselect 2;")
		_, cmd := update(t, m, char('V'), char('j'), ctrlR)
		d := done(t, cmd)
		if f.batch != "select 1;\nselect 2;" {
			t.Errorf("batch = %q", f.batch)
		}
		if !strings.Contains(d.note, "2 statements") {
			t.Errorf("note = %q, want the statement count", d.note)
		}
	})
}

func TestRunIgnored(t *testing.T) {
	t.Run("while running", func(t *testing.T) {
		m := withSQL(&fakeDB{}, "SELECT 1")
		m.running = true
		if _, cmd := update(t, m, ctrlEnter); cmd != nil {
			t.Fatal("want no command while a query runs")
		}
	})
	t.Run("only comments and blanks", func(t *testing.T) {
		m, cmd := update(t, withSQL(&fakeDB{}, "  -- nothing\n "), ctrlEnter)
		if cmd != nil || m.running {
			t.Fatal("want nothing to run")
		}
	})
}

func TestQueryDone(t *testing.T) {
	t.Run("rows are stored", func(t *testing.T) {
		m := withSQL(&fakeDB{}, "")
		m.running = true
		res := db.Result{Columns: []string{"n"}, Rows: [][][]byte{{[]byte("1")}}, Tag: "SELECT 1"}

		m, _ = update(t, m, queryDoneMsg{tab: m.tab().id, result: res})
		if m.running || m.tab().result.Tag != "SELECT 1" || m.tab().err != nil {
			t.Errorf("running=%v result=%+v err=%v", m.running, m.tab().result, m.tab().err)
		}
	})

	t.Run("error replaces the old result and the next run works", func(t *testing.T) {
		m := withSQL(&fakeDB{}, "SELECT 1")
		m.tab().result = db.Result{Tag: "SELECT 1"}
		m.running = true

		m, _ = update(t, m, queryDoneMsg{tab: m.tab().id, err: &pgconn.PgError{Code: "42P01"}})
		if m.running || m.tab().err == nil || m.tab().result.Tag != "" {
			t.Fatalf("running=%v err=%v result=%+v", m.running, m.tab().err, m.tab().result)
		}
		if _, cmd := update(t, m, ctrlEnter); cmd == nil {
			t.Fatal("want the session usable after an error")
		}
	})

	t.Run("read-only refusal says so", func(t *testing.T) {
		m, _ := update(t, withSQL(&fakeDB{}, ""), queryDoneMsg{tab: 1, err: &pgconn.PgError{Code: "25006"}})
		if !strings.Contains(m.message, "read-only") {
			t.Errorf("message = %q", m.message)
		}
	})
}

func TestEditorKeysOnlyEdit(t *testing.T) {
	m := withSQL(&fakeDB{}, "")
	m = typeKeys(t, m, "iq select 1")
	m, cmd := update(t, m, enter)
	if m.running || m.tab().ed.Value() != "q select 1\n" {
		t.Fatalf("running=%v value=%q", m.running, m.tab().ed.Value())
	}
	if cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatal("must not quit")
		}
	}
}

func TestPaste(t *testing.T) {
	m, _ := update(t, withSQL(&fakeDB{}, ""), tea.PasteMsg{Content: "select 1;\nselect 2;"})
	if m.tab().ed.Value() != "select 1;\nselect 2;" {
		t.Errorf("value = %q", m.tab().ed.Value())
	}
}

func TestCtrlCQuits(t *testing.T) {
	_, cmd := update(t, withSQL(&fakeDB{}, ""), ctrlC)
	if cmd == nil {
		t.Fatal("want tea.Quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("want tea.Quit")
	}
}

func TestPanes(t *testing.T) {
	m := withSQL(&fakeDB{}, "select 1")
	res := sheet(100, 3)
	res.Rows[1][2] = []byte("line1\nline2")
	m, _ = update(t, m, queryDoneMsg{tab: m.tab().id, result: res}, ctrlJ)
	if m.focus != paneOutput {
		t.Fatal("ctrl+j must focus the output")
	}

	m, _ = update(t, m, char('j'), char('l'), char('l'))
	if g := m.tab().grid; g.row != 1 || g.col != 2 {
		t.Fatalf("cursor = %d,%d after jll, want 1,2", g.row, g.col)
	}
	if got := ansi.Strip(m.View().Content); !strings.Contains(got, "col3: line1↵line2") {
		t.Error("the message line must show the selected cell in full")
	}
	m, _ = update(t, m, char('l'), char('0'))
	if g := m.tab().grid; g.col != 0 {
		t.Errorf("l past the last column clamps, 0 goes to the first: col=%d", g.col)
	}
	m, _ = update(t, m, char('$'))
	if g := m.tab().grid; g.col != 2 {
		t.Errorf("$ goes to the last column: col=%d", g.col)
	}

	m, _ = update(t, m, char('G'))
	_, out := m.split()
	if g := m.tab().grid; g.row != 99 || g.top != 100-visibleRows(out) {
		t.Errorf("G: row=%d top=%d", g.row, g.top)
	}
	m, _ = update(t, m, char('g'), char('g'))
	if g := m.tab().grid; g.row != 0 || g.top != 0 {
		t.Errorf("gg: row=%d top=%d", g.row, g.top)
	}
	m, _ = update(t, m, char('k'))
	if g := m.tab().grid; g.row != 0 {
		t.Errorf("k above the first row clamps, row=%d", g.row)
	}

	m, _ = update(t, m, char('f'))
	if ed, _ := m.split(); !m.full || ed != 0 {
		t.Fatalf("f must make the output full size, full=%v editor=%d", m.full, ed)
	}
	m, _ = update(t, m, esc)
	if m.full || m.focus != paneEditor {
		t.Errorf("esc must leave full size and return to the editor")
	}

	m, _ = update(t, m, ctrlJ, char('x'))
	if m.tab().ed.Value() != "select 1" {
		t.Error("keys in the output must not edit the SQL")
	}
	m, _ = update(t, m, ctrlK)
	if m.focus != paneEditor {
		t.Error("ctrl+k must focus the editor")
	}

	m, _ = update(t, m, queryDoneMsg{tab: m.tab().id, result: sheet(2, 1)})
	if g := m.tab().grid; g.row != 0 || g.col != 0 {
		t.Errorf("a new result starts at the first cell, got %d,%d", g.row, g.col)
	}
}

func TestWindowSize(t *testing.T) {
	m, _ := update(t, New(&fakeDB{}, Options{Label: "x"}), tea.WindowSizeMsg{Width: 100, Height: 43})
	editorRows, output := m.split()
	if editorRows+output != 40 {
		t.Errorf("editor %d + output %d, want 40 (three lines of chrome)", editorRows, output)
	}
	if editorRows != 28 {
		t.Errorf("editor = %d rows, want 28 (70%% of 40)", editorRows)
	}
	if lines := strings.Count(m.View().Content, "\n") + 1; lines != 43 {
		t.Errorf("view has %d lines, want 43", lines)
	}
}

func TestHint(t *testing.T) {
	m := withSQL(&fakeDB{}, "")
	m, _ = update(t, m, char('i'))
	if !strings.Contains(m.hint(), "ctrl+r") {
		t.Errorf("before the terminal reports support, hint = %q, want ctrl+r", m.hint())
	}
	m, _ = update(t, m, tea.KeyboardEnhancementsMsg{Flags: 1})
	if !strings.Contains(m.hint(), "ctrl+enter") {
		t.Errorf("with key disambiguation, hint = %q, want ctrl+enter", m.hint())
	}
	if m.tab().ed.Mode() != editor.Insert {
		t.Fatal("setup: want insert mode")
	}
}

func TestCursorShape(t *testing.T) {
	m := withSQL(&fakeDB{}, "abc")
	if c := m.View().Cursor; c == nil || c.Shape != tea.CursorBlock || c.Y != 1 {
		t.Fatalf("normal mode: want a block cursor on screen row 1, below the tab bar, got %+v", c)
	}
	m, _ = update(t, m, char('A'))
	if c := m.View().Cursor; c == nil || c.Shape != tea.CursorBar {
		t.Errorf("insert mode: want a bar cursor, got %+v", c)
	}
	m, _ = update(t, m, ctrlJ)
	if m.View().Cursor != nil {
		t.Error("no editor cursor while the output has focus")
	}
}

func TestOutputText(t *testing.T) {
	tests := []struct {
		name string
		set  func(m *Model)
		want string
	}{
		{"server error shows SQLSTATE", func(m *Model) {
			m.tab().err = &pgconn.PgError{Severity: "ERROR", Code: "42P01", Message: "relation \"x\" does not exist"}
		}, `ERROR 42P01 relation "x" does not exist`},
		{"other error", func(m *Model) { m.tab().err = errors.New("conn closed") }, "conn closed"},
		{"no rows shows the command tag", func(m *Model) { m.tab().result = db.Result{Tag: "SET"} }, "SET"},
		{"running", func(m *Model) { m.running, m.runningTab = true, m.tab().id }, "running"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := New(&fakeDB{}, Options{Label: "x"})
			tt.set(&m)
			if got := m.output(80, 10); !strings.Contains(got, tt.want) {
				t.Errorf("output %q does not contain %q", got, tt.want)
			}
		})
	}
}

func TestStatusLine(t *testing.T) {
	m := withSQL(&fakeDB{}, "select 1")
	line := ansi.Strip(m.statusLine())
	if w := ansi.StringWidth(m.statusLine()); w != 80 {
		t.Errorf("status bar is %d cells wide, want the full 80", w)
	}
	for _, want := range []string{"NORMAL", "u@h:5432/app", "READ"} {
		if !strings.Contains(line, want) {
			t.Errorf("status bar %q lacks %q", line, want)
		}
	}
	m, _ = update(t, m, char('i'))
	if !strings.Contains(ansi.Strip(m.statusLine()), "INSERT") {
		t.Error("status bar must show INSERT")
	}
	m, _ = update(t, m, esc, ctrlJ)
	if !strings.Contains(ansi.Strip(m.statusLine()), "OUTPUT") {
		t.Error("status bar must show OUTPUT when the output has focus")
	}

	narrow, _ := update(t, m, tea.WindowSizeMsg{Width: 20, Height: 10})
	if w := ansi.StringWidth(narrow.statusLine()); w > 20 {
		t.Errorf("narrow status bar is %d cells, want at most 20", w)
	}
}

func ex(t *testing.T, m Model, line string) (Model, tea.Cmd) {
	t.Helper()
	m = typeKeys(t, m, ":"+line)
	return update(t, m, enter)
}

func TestTabs(t *testing.T) {
	m := withSQL(&fakeDB{}, "select 1")
	m, _ = ex(t, m, "tabnew")
	if len(m.tabs) != 2 || m.cur != 1 || m.tab().ed.Value() != "" {
		t.Fatalf("tabs=%d cur=%d value=%q, want a new empty second tab", len(m.tabs), m.cur, m.tab().ed.Value())
	}
	m = typeKeys(t, m, "iselect 2")
	m, _ = update(t, m, esc)

	m = typeKeys(t, m, "gt")
	if m.cur != 0 || m.tab().ed.Value() != "select 1" {
		t.Fatalf("gt: cur=%d value=%q", m.cur, m.tab().ed.Value())
	}
	m = typeKeys(t, m, "gT")
	if m.cur != 1 {
		t.Fatalf("gT wraps to the last tab, cur=%d", m.cur)
	}
	m = typeKeys(t, m, "1gt")
	if m.cur != 0 {
		t.Fatalf("1gt: cur=%d", m.cur)
	}

	m, _ = ex(t, m, "tabc")
	m, _ = update(t, m, char('y')) // the tab has SQL that is not saved: confirm
	if len(m.tabs) != 1 || m.tab().ed.Value() != "select 2" {
		t.Fatalf("tabc closed the wrong tab: %d left, value %q", len(m.tabs), m.tab().ed.Value())
	}
	m, _ = ex(t, m, "tabclose")
	if len(m.tabs) != 1 || !strings.Contains(m.message, "last tab") {
		t.Fatalf("closing the last tab must be refused, message %q", m.message)
	}
}

func TestResultsBelongToTheirTab(t *testing.T) {
	f := &fakeDB{result: db.Result{Tag: "SELECT 7"}}
	m := withSQL(f, "select 7")
	m, cmd := update(t, m, ctrlR)
	d := done(t, cmd)

	m, _ = ex(t, m, "tabnew") // the result arrives after switching tabs
	m, _ = update(t, m, d)
	if m.tab().result.Tag != "" {
		t.Error("the result must not land in the new tab")
	}
	if m.tabs[0].result.Tag != "SELECT 7" {
		t.Errorf("first tab result = %q", m.tabs[0].result.Tag)
	}
}

func TestOneQueryAcrossTabs(t *testing.T) {
	m := withSQL(&fakeDB{}, "select 1")
	m, _ = update(t, m, ctrlR)
	m, _ = ex(t, m, "tabnew")
	m = typeKeys(t, m, "iselect 2")
	m, cmd := update(t, m, ctrlR)
	if cmd != nil || !strings.Contains(m.message, "another tab") {
		t.Fatalf("a second query must wait, message %q", m.message)
	}
	m = typeKeys(t, m, "")
	m, _ = update(t, m, esc)
	m, _ = ex(t, m, "tabp")
	m, _ = ex(t, m, "tabc")
	if len(m.tabs) != 2 || !strings.Contains(m.message, "running") {
		t.Fatalf("closing the running tab must be refused, message %q", m.message)
	}
}

func TestCommandLine(t *testing.T) {
	t.Run("unknown command", func(t *testing.T) {
		m, _ := ex(t, withSQL(&fakeDB{}, ""), "frobnicate")
		if !strings.Contains(ansi.Strip(m.message), "Not a command: frobnicate") {
			t.Errorf("message = %q", m.message)
		}
	})
	t.Run(":q quits", func(t *testing.T) {
		_, cmd := ex(t, withSQL(&fakeDB{}, ""), "q")
		if cmd == nil {
			t.Fatal("want tea.Quit")
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatal("want tea.Quit")
		}
	})
	t.Run("esc cancels", func(t *testing.T) {
		m := typeKeys(t, withSQL(&fakeDB{}, ""), ":tabnew")
		m, _ = update(t, m, esc)
		if m.cmdActive || len(m.tabs) != 1 {
			t.Fatalf("cmdActive=%v tabs=%d", m.cmdActive, len(m.tabs))
		}
	})
	t.Run("backspace on an empty line leaves", func(t *testing.T) {
		m := typeKeys(t, withSQL(&fakeDB{}, ""), ":")
		m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace})
		if m.cmdActive {
			t.Fatal("still in the command line")
		}
	})
	t.Run("keys go to the command line, not the editor", func(t *testing.T) {
		m := typeKeys(t, withSQL(&fakeDB{}, "abc"), ":dd")
		if m.tab().ed.Value() != "abc" {
			t.Fatalf("editor changed to %q", m.tab().ed.Value())
		}
		if !strings.Contains(ansi.Strip(m.statusLine()), "COMMAND") {
			t.Error("status bar must say COMMAND")
		}
	})
	t.Run("from visual mode", func(t *testing.T) {
		m := typeKeys(t, withSQL(&fakeDB{}, "abc"), "v:")
		if !m.cmdActive || m.tab().ed.Mode() != editor.Normal {
			t.Fatalf("cmdActive=%v mode=%v", m.cmdActive, m.tab().ed.Mode())
		}
	})
}

func TestYankFlashEnds(t *testing.T) {
	m := typeKeys(t, withSQL(&fakeDB{}, "abc"), "y")
	m, cmd := update(t, m, char('y'))
	if cmd == nil {
		t.Fatal("a yank must schedule the end of its flash")
	}
	msg, ok := cmd().(flashEndMsg)
	if !ok {
		t.Fatalf("got %T, want flashEndMsg", cmd())
	}
	flashing := m.tab().ed.View(editor.Highlight{})
	m, _ = update(t, m, msg)
	if m.tab().ed.View(editor.Highlight{}) == flashing {
		t.Error("the flash must end")
	}
}

func TestPendingInStatusBar(t *testing.T) {
	m := typeKeys(t, withSQL(&fakeDB{}, "abc"), "2d")
	if !strings.Contains(ansi.Strip(m.statusLine()), "2d") {
		t.Errorf("status bar %q must show the half-typed command", ansi.Strip(m.statusLine()))
	}
}

func TestCommandLineCursor(t *testing.T) {
	m := typeKeys(t, withSQL(&fakeDB{}, ""), ":tab")
	c := m.View().Cursor
	if c == nil || c.Y != 29 || c.X != 4 {
		t.Fatalf("cursor = %+v, want the real cursor after \":tab\" on the last line (4,29)", c)
	}
}

func TestTabBar(t *testing.T) {
	m := withSQL(&fakeDB{}, "")
	if bar := ansi.Strip(m.tabBar()); !strings.Contains(bar, "Query 1") {
		t.Fatalf("tab bar = %q, want Query 1", bar)
	}
	m, _ = ex(t, m, "tabnew List DBs")
	m, _ = ex(t, m, "tabnew")
	bar := ansi.Strip(m.tabBar())
	for _, want := range []string{"Query 1", "List DBs", "Query 3"} {
		if !strings.Contains(bar, want) {
			t.Errorf("tab bar %q lacks %q", bar, want)
		}
	}
	m, _ = ex(t, m, "tabname orders by day")
	if m.tab().name != "orders by day" {
		t.Errorf("name = %q", m.tab().name)
	}
	m, _ = ex(t, m, "tabname")
	if !strings.Contains(ansi.Strip(m.message), "tabname needs a name") {
		t.Errorf("message = %q", m.message)
	}

	t.Run("the current tab stays visible when tabs overflow", func(t *testing.T) {
		m := withSQL(&fakeDB{}, "")
		for i := range 20 {
			m, _ = ex(t, m, fmt.Sprintf("tabnew tab-%02d", i))
		}
		m, _ = update(t, m, tea.WindowSizeMsg{Width: 60, Height: 30})
		bar := ansi.Strip(m.tabBar())
		if w := ansi.StringWidth(bar); w > 60 {
			t.Errorf("tab bar is %d cells, want at most 60", w)
		}
		if !strings.Contains(bar, "tab-19") {
			t.Errorf("current tab missing from %q", bar)
		}
		m = typeKeys(t, m, "1gt")
		if bar := ansi.Strip(m.tabBar()); !strings.Contains(bar, "Query 1") {
			t.Errorf("current tab missing from %q", bar)
		}
	})
}

type fakeStore struct {
	saved []workspace.Workspace
	err   error
}

func (s *fakeStore) Save(ws workspace.Workspace) error {
	s.saved = append(s.saved, ws)
	return s.err
}

func TestRestoreTabs(t *testing.T) {
	ws := workspace.Workspace{Tabs: []workspace.Tab{{Name: "a", SQL: "select 1"}, {Name: "b", SQL: "select 2"}}, Current: 1}
	m := New(&fakeDB{}, Options{Label: "x", Workspace: ws})
	if len(m.tabs) != 2 || m.cur != 1 || m.tab().name != "b" || m.tab().ed.Value() != "select 2" {
		t.Fatalf("restored tabs=%d cur=%d name=%q sql=%q", len(m.tabs), m.cur, m.tab().name, m.tab().ed.Value())
	}
	if got := m.Workspace(); !sameWorkspace(got, ws) {
		t.Errorf("Workspace() = %+v, want %+v", got, ws)
	}

	bad := New(&fakeDB{}, Options{Label: "x", Workspace: workspace.Workspace{Tabs: ws.Tabs, Current: 9}})
	if bad.cur != 1 {
		t.Errorf("an out-of-range current tab must clamp, got %d", bad.cur)
	}
}

// saveTick runs cmd and returns the saveTickMsg it scheduled, if any.
func saveTick(cmd tea.Cmd) (saveTickMsg, bool) {
	if cmd == nil {
		return saveTickMsg{}, false
	}
	msgs := []tea.Msg{cmd()}
	if b, ok := msgs[0].(tea.BatchMsg); ok {
		msgs = nil
		for _, c := range b {
			if c != nil {
				msgs = append(msgs, c())
			}
		}
	}
	for _, msg := range msgs {
		if s, ok := msg.(saveTickMsg); ok {
			return s, true
		}
	}
	return saveTickMsg{}, false
}

func TestSaveAfterChanges(t *testing.T) {
	store := &fakeStore{}
	m := New(&fakeDB{}, Options{Label: "x", Store: store})
	m.saveAfter = time.Millisecond
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 30})

	m, cmd := update(t, m, char('j'))
	if _, ok := saveTick(cmd); ok {
		t.Error("a key that changes nothing must not schedule a save")
	}

	m, cmd1 := update(t, m, char('i'))
	if _, ok := saveTick(cmd1); ok {
		t.Error("entering insert mode changes nothing")
	}
	m, cmd1 = update(t, m, char('a'))
	first, ok := saveTick(cmd1)
	if !ok {
		t.Fatal("typing must schedule a save")
	}
	m, cmd2 := update(t, m, char('b'))
	second, _ := saveTick(cmd2)

	m, cmd = update(t, m, first)
	if cmd != nil {
		t.Error("a stale save tick must not save: a newer change is pending")
	}
	m, cmd = update(t, m, second)
	if cmd == nil {
		t.Fatal("the latest tick must save")
	}
	m, _ = update(t, m, cmd())
	if len(store.saved) != 1 || store.saved[0].Tabs[0].SQL != "ab" {
		t.Fatalf("saved %+v", store.saved)
	}

	store.err = errors.New("disk full")
	m, _ = update(t, m, char('c'))
	m, cmd = update(t, m, saveTickMsg{gen: m.saveGen})
	m, _ = update(t, m, cmd())
	if !strings.Contains(ansi.Strip(m.message), "Tabs not saved: disk full") {
		t.Errorf("message = %q", m.message)
	}

	_, cmd = ex(t, m, "tabnew")
	if _, ok := saveTick(cmd); !ok {
		t.Error("opening a tab must schedule a save")
	}
}

func TestRestoredTabsRenderBeforeSize(t *testing.T) {
	ws := workspace.Workspace{Tabs: []workspace.Tab{{Name: "a", SQL: "select 1"}, {Name: "b", SQL: "x\ny"}}, Current: 1}
	m := New(&fakeDB{}, Options{Label: "x", Workspace: ws})
	_ = m.View() // Bubble Tea renders once before the first WindowSizeMsg
}

// control runs an ex command that talks to the session and applies the
// reply, as Bubble Tea would.
func control(t *testing.T, m Model, line string) Model {
	t.Helper()
	m, cmd := ex(t, m, line)
	if cmd == nil {
		return m
	}
	m, _ = update(t, m, cmd())
	return m
}

// runSQL runs the statement under the cursor and applies the result.
func runSQL(t *testing.T, m Model) Model {
	t.Helper()
	m, cmd := update(t, m, ctrlR)
	if cmd == nil {
		return m
	}
	m, _ = update(t, m, done(t, cmd))
	return m
}

func TestInterrupt(t *testing.T) {
	t.Run("cancels a running query", func(t *testing.T) {
		f := &fakeDB{}
		m := withSQL(f, "select pg_sleep(10)")
		m, _ = update(t, m, ctrlR)
		m, cmd := update(t, m, ctrlC)
		if cmd == nil {
			t.Fatal("want a cancel command")
		}
		if _, ok := cmd().(cancelSentMsg); !ok || f.log[len(f.log)-1] != "Cancel" {
			t.Fatalf("log = %v", f.log)
		}
		m, _ = update(t, m, queryDoneMsg{tab: m.tab().id, err: &pgconn.PgError{Code: "57014"}, tx: db.TxIdle})
		if !strings.Contains(m.message, "cancelled") || m.running {
			t.Errorf("message = %q running = %v", m.message, m.running)
		}
	})
	t.Run("idle with an open transaction does not quit", func(t *testing.T) {
		m := withSQL(&fakeDB{}, "")
		m.tx = db.TxOpen
		m, cmd := update(t, m, ctrlC)
		if cmd != nil || !strings.Contains(ansi.Strip(m.message), "Open transaction") {
			t.Fatalf("message = %q", m.message)
		}
		_, cmd = ex(t, m, "q")
		if cmd != nil {
			t.Error(":q must refuse too")
		}
		_, cmd = ex(t, m, "q!")
		if cmd == nil {
			t.Fatal(":q! must quit")
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Error(":q! must quit")
		}
	})
}

func TestReadMode(t *testing.T) {
	f := &fakeDB{}
	m := runSQL(t, withSQL(f, "update t set a = 1"))
	if len(f.log) != 1 || f.log[0] != "Query" {
		t.Errorf("read mode must not open a transaction: log = %v", f.log)
	}
	if !strings.Contains(ansi.Strip(m.statusLine()), "READ") {
		t.Error("status bar must say READ")
	}
}

func TestWriteModeTransactions(t *testing.T) {
	f := &fakeDB{}
	m := withSQL(f, "update t set a = 1")
	m = control(t, m, "rw")
	if !m.write || !strings.Contains(ansi.Strip(m.statusLine()), "WRITE") {
		t.Fatalf("write=%v status=%q", m.write, ansi.Strip(m.statusLine()))
	}

	m = runSQL(t, m)
	if strings.Join(f.log, ",") != "SetWrite(true),Begin,Query" {
		t.Fatalf("log = %v, want BEGIN before the first statement", f.log)
	}
	if !strings.Contains(ansi.Strip(m.statusLine()), "TRANSACTION 00:00") {
		t.Errorf("status = %q", ansi.Strip(m.statusLine()))
	}
	m = runSQL(t, m)
	if strings.Count(strings.Join(f.log, ","), "Begin") != 1 {
		t.Errorf("only the first statement opens the transaction: %v", f.log)
	}

	m = control(t, m, "ro")
	if !m.write || !strings.Contains(ansi.Strip(m.message), "idle session") {
		t.Errorf(":ro inside a transaction must be refused: %q", m.message)
	}

	m = control(t, m, "commit")
	if m.tx != db.TxIdle || m.message != "Committed." {
		t.Fatalf("tx=%c message=%q", m.tx, m.message)
	}
	if strings.Contains(ansi.Strip(m.statusLine()), "TRANSACTION") {
		t.Error("the timer must go after commit")
	}

	t.Run("a failed transaction", func(t *testing.T) {
		f.queryErr = &pgconn.PgError{Code: "42P01"}
		m := runSQL(t, m)
		if m.tx != db.TxFailed || !strings.Contains(ansi.Strip(m.statusLine()), "FAILED TRANSACTION") {
			t.Fatalf("tx=%c status=%q", m.tx, ansi.Strip(m.statusLine()))
		}
		m = control(t, m, "commit")
		if m.tx != db.TxFailed || !strings.Contains(ansi.Strip(m.message), "only :rollback") {
			t.Errorf(":commit must be refused: %q", m.message)
		}
		m = control(t, m, "rollback")
		if m.tx != db.TxIdle || !strings.Contains(m.message, "Rolled back") {
			t.Errorf("tx=%c message=%q", m.tx, m.message)
		}
		f.queryErr = nil
	})

	t.Run("nothing to end", func(t *testing.T) {
		m := control(t, m, "commit")
		if m.message != "No transaction is open." {
			t.Errorf("message = %q", m.message)
		}
	})

	t.Run("SQL that manages its own transaction gets no BEGIN", func(t *testing.T) {
		f.log = nil
		m.tab().ed.SetValue("begin")
		m := runSQL(t, m)
		_ = m
		if strings.Join(f.log, ",") != "Query" {
			t.Errorf("log = %v", f.log)
		}
		f.tx = db.TxIdle
	})
}

func TestNoTransactionStatements(t *testing.T) {
	f := &fakeDB{}
	m := control(t, withSQL(f, "vacuum t"), "rw")
	f.log = nil
	m = runSQL(t, m)
	if strings.Join(f.log, ",") != "Query" {
		t.Errorf("VACUUM must run without BEGIN: %v", f.log)
	}

	m.tx, f.tx = db.TxOpen, db.TxOpen
	f.log = nil
	m, cmd := update(t, m, ctrlR)
	if cmd != nil || len(f.log) != 0 || !strings.Contains(ansi.Strip(m.message), "cannot run inside a transaction") {
		t.Errorf("VACUUM inside a transaction must be refused: log=%v message=%q", f.log, m.message)
	}
}

func TestOneSessionCommandAtATime(t *testing.T) {
	m := withSQL(&fakeDB{}, "select 1")
	m, _ = update(t, m, ctrlR)
	m, cmd := ex(t, m, "rw")
	if cmd != nil || !strings.Contains(ansi.Strip(m.message), "query is running") {
		t.Errorf(":rw while a query runs must wait: %q", m.message)
	}
}

func TestPrettyValue(t *testing.T) {
	got, null := newStyles(theme.TokyoNight(), "NULL").prettyValue([]byte(`{"a":{"b":[1,2]}}`), "jsonb")
	if null || got != "{\n  \"a\": {\n    \"b\": [\n      1,\n      2\n    ]\n  }\n}" {
		t.Errorf("jsonb not indented: %q", got)
	}
	if got, _ := newStyles(theme.TokyoNight(), "NULL").prettyValue([]byte("{not json"), "text"); got != "{not json" {
		t.Errorf("invalid JSON must stay as is: %q", got)
	}
	if got, null := newStyles(theme.TokyoNight(), "NULL").prettyValue(nil, "jsonb"); !null || got != "NULL" {
		t.Errorf("NULL = %q, %v", got, null)
	}
}

func TestCellViewRecordViewCopy(t *testing.T) {
	m := withSQL(&fakeDB{}, "select 1")
	res := db.Result{
		Columns: []string{"key", "value"}, Types: []string{"text", "jsonb"},
		Rows: [][][]byte{{[]byte("sso"), []byte(`{"google":true}`)}, {[]byte("theme"), nil}},
	}
	m, _ = update(t, m, queryDoneMsg{tab: m.tab().id, result: res}, ctrlJ, char('l'))

	m, _ = update(t, m, enter)
	if !m.cellOpen {
		t.Fatal("enter must open the cell")
	}
	if got := ansi.Strip(m.View().Content); !strings.Contains(got, `"google": true`) {
		t.Errorf("the open cell must show pretty JSON:\n%s", got)
	}
	m, _ = update(t, m, char('x'))
	if m.record {
		t.Error("keys go to the open cell, not the sheet")
	}
	m, _ = update(t, m, esc)
	if m.cellOpen || m.focus != paneOutput {
		t.Fatal("esc closes the cell and stays in the output")
	}

	m, cmd := update(t, m, char('y'))
	if cmd == nil || !strings.Contains(m.message, "Sent the cell") {
		t.Errorf("y must send the cell: message %q", m.message)
	}
	m, _ = update(t, m, char('j'), char('y'))
	if !strings.Contains(m.message, "NULL") {
		t.Errorf("copying NULL must say so: %q", m.message)
	}

	m, _ = update(t, m, char('x'))
	got := ansi.Strip(m.output(80, 10))
	if !m.record || !strings.Contains(got, "row 2 of 2") || !strings.Contains(got, "value") {
		t.Errorf("record view:\n%s", got)
	}
	m, _ = update(t, m, char('k'))
	if got := ansi.Strip(m.output(80, 10)); !strings.Contains(got, `{"google":true}`) {
		t.Errorf("k moves to the previous row in the record view:\n%s", got)
	}
}

func TestTabKeys(t *testing.T) {
	alt := func(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code, Mod: tea.ModAlt} }
	ctrl := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }

	m := withSQL(&fakeDB{}, "")
	m, _ = update(t, m, ctrl('t'), ctrl('t'))
	if len(m.tabs) != 3 || m.cur != 2 {
		t.Fatalf("ctrl+t twice: tabs=%d cur=%d", len(m.tabs), m.cur)
	}
	m, _ = update(t, m, alt(tea.KeyLeft))
	if m.cur != 1 {
		t.Errorf("alt+left: cur=%d", m.cur)
	}
	m, _ = update(t, m, alt(tea.KeyRight), alt(tea.KeyRight))
	if m.cur != 0 {
		t.Errorf("alt+right wraps: cur=%d", m.cur)
	}
	m, _ = update(t, m, alt('h'))
	if m.cur != 2 {
		t.Errorf("alt+h wraps back: cur=%d", m.cur)
	}
	m, _ = update(t, m, alt('l'))
	if m.cur != 0 {
		t.Errorf("alt+l wraps forward: cur=%d", m.cur)
	}
	m, _ = update(t, m, alt('3'))
	if m.cur != 2 {
		t.Errorf("alt+3: cur=%d", m.cur)
	}
	m, _ = update(t, m, alt('9'))
	if m.cur != 2 {
		t.Errorf("alt+9 without a 9th tab does nothing: cur=%d", m.cur)
	}
	m, _ = update(t, m, ctrl('w'))
	if len(m.tabs) != 2 {
		t.Errorf("ctrl+w: tabs=%d", len(m.tabs))
	}

	t.Run("in insert mode and in the output too", func(t *testing.T) {
		m := typeKeys(t, withSQL(&fakeDB{}, ""), "i")
		m, _ = update(t, m, ctrl('t'))
		if len(m.tabs) != 2 {
			t.Error("ctrl+t in insert mode")
		}
		m, _ = update(t, m, ctrlJ, alt(tea.KeyLeft))
		if m.cur != 0 {
			t.Error("alt+left from the output")
		}
	})
}

// fakeLib is a saved-query library in memory.
type fakeLib map[string]string

func (l fakeLib) Save(slug, sql string) error { l[slug] = sql; return nil }
func (l fakeLib) Load(slug string) (string, error) {
	if sql, ok := l[slug]; ok {
		return sql, nil
	}
	return "", errors.New("missing")
}
func (l fakeLib) Exists(slug string) bool { _, ok := l[slug]; return ok }
func (l fakeLib) File(slug string) string { return "queries/" + slug + ".sql" }

// apply runs cmd and feeds its message back, as Bubble Tea would.
func apply(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd != nil {
		m, _ = update(t, m, cmd())
	}
	return m
}

func TestSavedQueriesAndTheDot(t *testing.T) {
	lib := fakeLib{}
	m := New(&fakeDB{}, Options{Label: "x", Library: lib})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 30})
	ctrl := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }

	if strings.Contains(ansi.Strip(m.tabBar()), "●") {
		t.Error("an empty tab has no dot")
	}
	m = typeKeys(t, m, "iselect 1")
	if !strings.Contains(ansi.Strip(m.tabBar()), "Query 1 ●") {
		t.Fatalf("an unsaved tab shows the dot: %q", ansi.Strip(m.tabBar()))
	}

	m, _ = update(t, m, ctrl('s'))
	if !m.cmdActive || m.cmdline.Value() != "w Query 1" {
		t.Fatalf("ctrl+s on a new query asks for a name: active=%v value=%q", m.cmdActive, m.cmdline.Value())
	}
	m, cmd := update(t, m, enter)
	m = apply(t, m, cmd)
	if lib["query-1"] != "select 1" || strings.Contains(ansi.Strip(m.tabBar()), "●") {
		t.Fatalf("ctrl+s saves under the tab name and clears the dot: lib=%v bar=%q", lib, ansi.Strip(m.tabBar()))
	}
	if !strings.Contains(m.message, "queries/query-1.sql") {
		t.Errorf("message = %q", m.message)
	}

	m = typeKeys(t, m, "0")
	if !strings.Contains(ansi.Strip(m.tabBar()), "●") {
		t.Error("editing a saved query brings the dot back")
	}
	m, cmd = update(t, m, ctrl('s'))
	m = apply(t, m, cmd)
	if lib["query-1"] != "select 10" || m.cmdActive {
		t.Fatalf("ctrl+s on a saved query saves at once: lib=%v", lib)
	}
	m, _ = update(t, m, esc)

	m, cmd = ex(t, m, "w orders by day")
	m = apply(t, m, cmd)
	if m.tab().name != "orders by day" || lib["orders-by-day"] != "select 10" {
		t.Fatalf(":w name saves and renames: name=%q lib=%v", m.tab().name, lib)
	}

	t.Run("the link survives a restart", func(t *testing.T) {
		ws := m.Workspace()
		if ws.Tabs[0].Saved != "orders-by-day" {
			t.Fatalf("workspace = %+v", ws)
		}
		again := New(&fakeDB{}, Options{Label: "x", Workspace: ws, Library: lib})
		if again.tab().dirty() {
			t.Error("a restored saved tab has no dot")
		}
		lib["orders-by-day"] = "changed elsewhere"
		again = New(&fakeDB{}, Options{Label: "x", Workspace: ws, Library: lib})
		if !again.tab().dirty() {
			t.Error("a file changed outside pgterm shows the dot")
		}
	})
	t.Run("an existing name needs :w!", func(t *testing.T) {
		lib["query-1"] = "kept"
		m, _ = ex(t, m, "w query 1")
		if !strings.Contains(ansi.Strip(m.message), ":w! query 1 replaces it") || lib["query-1"] != "kept" {
			t.Fatalf("message = %q lib = %v", m.message, lib)
		}
		m, cmd := ex(t, m, "w! query 1")
		apply(t, m, cmd)
		if lib["query-1"] != "select 10" {
			t.Errorf(":w! must replace: %v", lib)
		}
	})

}

func TestCloseAsksForUnsavedTabs(t *testing.T) {
	ctrl := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }
	m := New(&fakeDB{}, Options{Label: "x", Library: fakeLib{}})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 30}, ctrl('t'))
	m = typeKeys(t, m, "iselect 2")
	m, _ = update(t, m, esc, ctrl('w'))
	if len(m.tabs) != 2 || !strings.Contains(ansi.Strip(m.message), "not saved") {
		t.Fatalf("ctrl+w on a dotted tab asks: tabs=%d message=%q", len(m.tabs), m.message)
	}
	m, _ = update(t, m, char('n'))
	if len(m.tabs) != 2 || m.closing != 0 {
		t.Fatal("n keeps the tab")
	}
	m, _ = update(t, m, ctrl('w'), char('y'))
	if len(m.tabs) != 1 {
		t.Fatal("y closes the tab")
	}

	m, _ = update(t, m, ctrl('t'))
	m, _ = update(t, m, ctrl('w'))
	if len(m.tabs) != 1 {
		t.Error("an empty tab closes without asking")
	}

	m, _ = update(t, m, ctrl('t'))
	m = typeKeys(t, m, "ix")
	m, _ = update(t, m, esc)
	m, _ = ex(t, m, "tabclose!")
	if len(m.tabs) != 1 {
		t.Error(":tabclose! closes without asking")
	}
}

func TestFormatStatement(t *testing.T) {
	m := withSQL(&fakeDB{}, "select 1;\nselect a,b from t where x=1;")
	m = typeKeys(t, m, "j=")
	if want := "select 1;\nselect a, b\n  from t\n where x = 1;"; m.tab().ed.Value() != want {
		t.Fatalf("= formats the statement under the cursor:\n%s", m.tab().ed.Value())
	}
	if !strings.Contains(m.message, "Formatted") {
		t.Errorf("message = %q", m.message)
	}
	m = typeKeys(t, m, "u")
	if m.tab().ed.Value() != "select 1;\nselect a,b from t where x=1;" {
		t.Errorf("u undoes the format: %q", m.tab().ed.Value())
	}
	m, _ = ex(t, m, "fmt")
	if !strings.Contains(m.tab().ed.Value(), "\n  from t") {
		t.Error(":fmt formats too")
	}
	m, _ = ex(t, m, "fmt")
	if m.message != "Already formatted." {
		t.Errorf("message = %q", m.message)
	}
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestQuitClosesTabsLikeVim(t *testing.T) {
	ctrl := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }
	m := New(&fakeDB{}, Options{Label: "x", Library: fakeLib{}})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 30}, ctrl('t'), ctrl('t'))

	m, cmd := ex(t, m, "q")
	if len(m.tabs) != 2 || isQuit(cmd) {
		t.Fatalf(":q closes the current tab: tabs=%d", len(m.tabs))
	}

	m = typeKeys(t, m, "iselect 1")
	m, _ = update(t, m, esc)
	m, _ = ex(t, m, "q")
	if len(m.tabs) != 2 || m.closing == 0 {
		t.Fatalf(":q on a tab with unsaved SQL asks: tabs=%d", len(m.tabs))
	}
	m, _ = update(t, m, char('n'))
	m, _ = ex(t, m, "q!")
	if len(m.tabs) != 1 {
		t.Fatalf(":q! closes without asking: tabs=%d", len(m.tabs))
	}

	m = typeKeys(t, m, "iselect 2")
	m, _ = update(t, m, esc)
	if _, cmd := ex(t, m, "q"); !isQuit(cmd) {
		t.Error(":q on the last tab quits, even with unsaved SQL: tabs are kept")
	}

	t.Run(":qa quits from any tab", func(t *testing.T) {
		m, _ := update(t, m, ctrl('t'))
		if _, cmd := ex(t, m, "qa"); !isQuit(cmd) {
			t.Error(":qa must quit")
		}
	})

	t.Run("an open transaction blocks :q on the last tab and :qa", func(t *testing.T) {
		m := m
		m.tx = db.TxOpen
		if _, cmd := ex(t, m, "q"); cmd != nil {
			t.Error(":q must refuse")
		}
		if _, cmd := ex(t, m, "qa"); cmd != nil {
			t.Error(":qa must refuse")
		}
		if _, cmd := ex(t, m, "qa!"); !isQuit(cmd) {
			t.Error(":qa! quits anyway")
		}
	})
}

func TestWriteQuit(t *testing.T) {
	ctrl := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }
	lib := fakeLib{}
	m := New(&fakeDB{}, Options{Label: "x", Library: lib})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 30}, ctrl('t'))
	m = typeKeys(t, m, "iselect 9")
	m, _ = update(t, m, esc)
	m, cmd := ex(t, m, "wq nine")
	m, cmd = update(t, m, cmd())
	if lib["nine"] != "select 9" || len(m.tabs) != 1 || cmd != nil {
		t.Fatalf(":wq saves then closes the tab: lib=%v tabs=%d", lib, len(m.tabs))
	}
	m = typeKeys(t, m, "iselect 1")
	m, _ = update(t, m, esc)
	m, cmd = ex(t, m, "x one")
	if _, cmd = update(t, m, cmd()); !isQuit(cmd) {
		t.Error(":x on the last tab saves then quits")
	}
}

func TestOptions(t *testing.T) {
	th := theme.Terminal()
	m := New(&fakeDB{}, Options{Label: "x", Theme: th, NullString: "∅", RelativeNumber: true, InsertEscape: "jk"})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 30})
	if m.st.theme.Name != "terminal" {
		t.Errorf("theme = %q", m.st.theme.Name)
	}
	res := db.Result{Columns: []string{"a"}, Types: []string{"text"}, Rows: [][][]byte{{nil}}}
	m, _ = update(t, m, queryDoneMsg{tab: m.tab().id, result: res})
	if !strings.Contains(ansi.Strip(m.output(40, 5)), "∅") {
		t.Errorf("null_string must show:\n%s", ansi.Strip(m.output(40, 5)))
	}
	m, _ = update(t, m, tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})
	m.tab().ed.SetValue("a\nb\nc")
	if lines := strings.Split(ansi.Strip(m.tab().ed.View(editor.Highlight{})), "\n"); strings.Fields(lines[1])[0] != "1" {
		t.Errorf("new tabs get relative numbers too: %q", lines[1])
	}
	m = typeKeys(t, m, "ixy")
	m, _ = update(t, m, char('j'), char('k'))
	if m.tab().ed.Mode() != editor.Normal {
		t.Error("new tabs get insert_escape too")
	}
}

func TestMetaCommands(t *testing.T) {
	f := &fakeDB{result: db.Result{Columns: []string{"Name"}, Rows: [][][]byte{{[]byte("t")}}}}
	m := withSQL(f, "\\dt\nselect 1;")
	_, cmd := update(t, m, ctrlR)
	done(t, cmd)
	if !strings.Contains(f.query, "pg_class") || !strings.Contains(f.query, "('r', 'p')") {
		t.Fatalf("\\dt runs its catalog query, got %q", f.query)
	}

	t.Run("no BEGIN in write mode", func(t *testing.T) {
		f := &fakeDB{}
		m := control(t, withSQL(f, "\\l"), "rw")
		f.log = nil
		runSQL(t, m)
		if strings.Join(f.log, ",") != "Query" {
			t.Errorf("log = %v", f.log)
		}
	})

	t.Run("\\x toggles the record view", func(t *testing.T) {
		m, cmd := update(t, withSQL(&fakeDB{}, "\\x"), ctrlR)
		if cmd != nil || !m.record || !strings.Contains(m.message, "Record view on") {
			t.Fatalf("record=%v message=%q", m.record, m.message)
		}
		m, _ = update(t, m, ctrlR)
		if m.record {
			t.Error("\\x again turns it off")
		}
	})

	t.Run("errors are messages", func(t *testing.T) {
		m, cmd := update(t, withSQL(&fakeDB{}, "\\zz"), ctrlR)
		if cmd != nil || !strings.Contains(ansi.Strip(m.message), "not supported") {
			t.Errorf("message = %q", m.message)
		}
	})

	t.Run("not inside a multi-statement selection", func(t *testing.T) {
		f := &fakeDB{}
		m := withSQL(f, "select 1;\n\\dt")
		m, cmd := update(t, m, char('V'), char('j'), ctrlR)
		if cmd != nil || f.calls != 0 || !strings.Contains(ansi.Strip(m.message), "on its own") {
			t.Errorf("calls=%d message=%q", f.calls, m.message)
		}
	})
}

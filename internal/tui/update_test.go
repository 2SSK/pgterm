package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/edit"
	"github.com/2SSK/pgterm/internal/editor"
	"github.com/2SSK/pgterm/internal/history"
	"github.com/2SSK/pgterm/internal/library"
	"github.com/2SSK/pgterm/internal/theme"
	"github.com/2SSK/pgterm/internal/workspace"
)

// fakeDB stands in for a session and mimics the server's transaction state.
type fakeDB struct {
	result   db.Result
	queryErr error
	query    string
	batch    string
	limit    int // the row limit of the last run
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

func (f *fakeDB) Query(_ context.Context, sql string, limit int) (db.Result, error) {
	f.query, f.limit = sql, limit
	return f.ran(sql)
}

func (f *fakeDB) Batch(_ context.Context, sql string, limit int) (db.Result, error) {
	f.batch, f.limit = sql, limit
	return f.ran(sql)
}

func (f *fakeDB) CopyTo(_ context.Context, sql string, w io.Writer) (string, error) {
	f.query = sql
	if f.queryErr != nil {
		return "", f.queryErr
	}
	_, err := io.WriteString(w, "1\n2\n3\n")
	return "COPY 3", err
}

func (f *fakeDB) CopyFrom(_ context.Context, sql string, r io.Reader) (string, error) {
	f.query = sql
	f.log = append(f.log, "CopyFrom")
	data, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("COPY %d", strings.Count(string(data), "\n")), nil
}

func (f *fakeDB) PID() int { return 4242 }

// fakeDB's catalog: table 100 is public.orders (id primary key, status).
func (f *fakeDB) Tables(context.Context, []uint32) (map[uint32]db.Table, error) {
	return map[uint32]db.Table{100: {Name: "public.orders", Kind: 'r', Key: []int16{1},
		Columns: map[int16]db.Column{1: {Name: "id"}, 2: {Name: "status"}, 3: {Name: "meta"}}}}, nil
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

func (f *fakeDB) Databases(context.Context) ([]db.DatabaseInfo, error) {
	f.log = append(f.log, "Databases")
	return []db.DatabaseInfo{
		{Name: "other", AllowConn: true}, {Name: "postgres", AllowConn: true, Size: "8 MB"}, {Name: "testdb", AllowConn: true},
		{Name: "template0", Template: true}, {Name: "template1", Template: true, AllowConn: true},
	}, nil
}

func (f *fakeDB) Close(context.Context) error {
	f.log = append(f.log, "Close")
	return nil
}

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
	var msg flashEndMsg
	found := false
	for _, c := range cmd().(tea.BatchMsg) { // the flash's end, and the clipboard
		if fm, ok := c().(flashEndMsg); ok {
			msg, found = fm, true
		}
	}
	if !found {
		t.Fatal("a yank must schedule the end of its flash")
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

	t.Run("in insert mode alt keys switch, and in the output too", func(t *testing.T) {
		m := typeKeys(t, withSQL(&fakeDB{}, ""), "i")
		m, _ = update(t, m, ctrl('t'))
		if len(m.tabs) != 1 {
			t.Error("ctrl+t in insert mode is vim's, not a new tab")
		}
		m, _ = update(t, m, esc, ctrl('t'), char('i'), alt(tea.KeyLeft))
		if m.cur != 0 {
			t.Error("alt+left in insert mode")
		}
		m, _ = update(t, m, esc, ctrlJ, alt(tea.KeyRight), alt(tea.KeyLeft))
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
func (l fakeLib) Exists(slug string) bool  { _, ok := l[slug]; return ok }
func (l fakeLib) File(slug string) string  { return "queries/" + slug + ".sql" }
func (l fakeLib) Delete(slug string) error { delete(l, slug); return nil }
func (l fakeLib) List() ([]library.Entry, error) {
	var out []library.Entry
	for slug := range l {
		out = append(out, library.Entry{Slug: slug, Modified: time.Now()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out, nil
}

// apply runs cmd and feeds its message back, as Bubble Tea would.
func apply(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd != nil {
		m, _ = update(t, m, cmd())
	}
	return m
}

// applyAll runs a command, every command of a batch, and feeds their
// messages back in order.
func applyAll(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			m = applyAll(t, m, c)
		}
		return m
	}
	if _, ok := msg.(tickMsg); ok {
		return m
	}
	m, _ = update(t, m, msg)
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

// fakeSwitcher opens fake sessions and records what was asked.
type fakeSwitcher struct {
	asked    []string
	err      error
	tabs     workspace.Workspace
	next     *fakeDB
	password string // the server wants this one; "" wants none
	typed    []string
	monitor  *fakeMonitor

	shellReadOnly bool
	shellClosed   bool
}

func (s *fakeSwitcher) Shell(_ context.Context, readOnly bool) (Shell, error) {
	s.shellReadOnly = readOnly
	return Shell{Env: []string{"PGDATABASE=testdb"}, Close: func() error { s.shellClosed = true; return nil }}, nil
}

// fakeMonitor serves a fixed pg_stat_activity and records signals.
type fakeMonitor struct {
	list    []db.Backend
	signals []string
	closed  bool
}

func (f *fakeMonitor) Activity(context.Context) ([]db.Backend, error) { return f.list, nil }
func (f *fakeMonitor) CancelBackend(_ context.Context, pid int) (bool, error) {
	f.signals = append(f.signals, fmt.Sprintf("cancel %d", pid))
	return true, nil
}
func (f *fakeMonitor) TerminateBackend(_ context.Context, pid int) (bool, error) {
	f.signals = append(f.signals, fmt.Sprintf("terminate %d", pid))
	return true, nil
}
func (f *fakeMonitor) Close(context.Context) error { f.closed = true; return nil }
func (f *fakeMonitor) Catalog(context.Context) (db.Catalog, error) {
	return db.Catalog{SearchPath: []string{"pg_catalog", "public"}, Relations: []db.Relation{
		{Schema: "public", Name: "orders", Quoted: "orders", Kind: 'r', Columns: []db.CatalogColumn{{Name: "id", Quoted: "id", Type: "integer"}, {Name: "status", Quoted: "status", Type: "text"}}},
		{Schema: "public", Name: "order_items", Quoted: "order_items", Kind: 'r'},
	}}, nil
}

func (s *fakeSwitcher) check(password string) error {
	s.typed = append(s.typed, password)
	if s.password != "" && password != s.password {
		return fmt.Errorf("%w: 28P01", ErrPasswordRejected)
	}
	return s.err
}

func (s *fakeSwitcher) Monitor(context.Context) (Monitor, error) {
	if s.monitor == nil {
		return nil, errors.New("no second session")
	}
	return s.monitor, nil
}

func (s *fakeSwitcher) Database(_ context.Context, name, password string) (Session, error) {
	s.asked = append(s.asked, "db:"+name)
	if err := s.check(password); err != nil {
		return Session{}, err
	}
	return Session{DB: s.next, Label: "me@h:5432/" + name}, nil
}

func (s *fakeSwitcher) Connection(_ context.Context, name, password string) (Session, error) {
	s.asked = append(s.asked, "conn:"+name)
	if err := s.check(password); err != nil {
		return Session{}, err
	}
	return Session{DB: s.next, Name: name, Label: name + " · me@other:5432/app", Store: &fakeStore{}, Workspace: s.tabs}, nil
}

func switchModel(t *testing.T, sw *fakeSwitcher) (Model, *fakeDB) {
	t.Helper()
	old := &fakeDB{}
	m := New(old, Options{
		Label: "local · me@h:5432/testdb", Switch: sw, ConnectionName: "local", Store: &fakeStore{},
		Connections: []ConnectionInfo{{Name: "local", Detail: "me@h:5432/testdb"}, {Name: "prod", Detail: "app@db:5432/app"}},
	})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m.tab().ed.SetValue("select 1")
	return m, old
}

func TestBackslashC(t *testing.T) {
	sw := &fakeSwitcher{next: &fakeDB{}}
	m, old := switchModel(t, sw)
	m.write = true
	m.tab().ed.SetValue("\\c other")
	m, cmd := update(t, m, ctrlR)
	if !m.running || cmd == nil {
		t.Fatal("\\c dbname switches off the event loop")
	}
	m, _ = update(t, m, cmd())
	if sw.asked[0] != "db:other" || m.db != sw.next || m.label != "me@h:5432/other" {
		t.Fatalf("asked=%v label=%q", sw.asked, m.label)
	}
	if old.log[len(old.log)-1] != "Close" {
		t.Error("the old session is closed")
	}
	if m.write || m.running || !strings.Contains(m.message, "read-only session") {
		t.Errorf("a new session is read-only: write=%v message=%q", m.write, m.message)
	}
	if len(m.tabs) != 1 || m.tab().ed.Value() != "\\c other" {
		t.Error("\\c keeps the open tabs")
	}

	t.Run("refused with an open transaction", func(t *testing.T) {
		sw := &fakeSwitcher{next: &fakeDB{}}
		m, _ := switchModel(t, sw)
		m.tx = db.TxOpen
		m.tab().ed.SetValue("\\c other")
		m, cmd := update(t, m, ctrlR)
		if cmd != nil || len(sw.asked) != 0 || !strings.Contains(ansi.Strip(m.message), ":commit or :rollback") {
			t.Errorf("asked=%v message=%q", sw.asked, m.message)
		}
	})

	t.Run("a failed switch keeps the session", func(t *testing.T) {
		sw := &fakeSwitcher{err: errors.New("password authentication failed")}
		m, old := switchModel(t, sw)
		m.tab().ed.SetValue("\\c other")
		m, cmd := update(t, m, ctrlR)
		m, _ = update(t, m, cmd())
		if m.db != old || !strings.Contains(ansi.Strip(m.message), "Not switched: password authentication failed") {
			t.Errorf("message = %q", m.message)
		}
		if len(old.log) != 0 {
			t.Error("the old session is not closed when the switch fails")
		}
	})
}

// fakeConnStore keeps connections in memory.
type fakeConnStore struct {
	conns     []ConnectionInfo
	passwords map[string]string
	err       error
}

func (f *fakeConnStore) Password(name string) (string, error) { return f.passwords[name], nil }

func (f *fakeConnStore) SavePassword(name, password string) error {
	if f.passwords == nil {
		f.passwords = map[string]string{}
	}
	f.passwords[name] = password
	return nil
}

func (f *fakeConnStore) Save(old string, c ConnectionInfo, password *string) ([]ConnectionInfo, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.passwords == nil {
		f.passwords = map[string]string{}
	}
	switch {
	case password == nil:
	case *password == "":
		delete(f.passwords, c.Name)
	default:
		f.passwords[c.Name] = *password
	}
	out := []ConnectionInfo{}
	for _, x := range f.conns {
		if x.Name != old {
			out = append(out, x)
		}
	}
	f.conns = append(out, c)
	return f.conns, nil
}

func (f *fakeConnStore) Delete(name string) ([]ConnectionInfo, error) {
	out := []ConnectionInfo{}
	for _, x := range f.conns {
		if x.Name != name {
			out = append(out, x)
		}
	}
	f.conns = out
	return out, nil
}

// openWindow opens the connections window and delivers the database list.
func openWindow(t *testing.T, m Model) Model {
	t.Helper()
	m, cmd := update(t, m, char(' '), char('e'), char('e'))
	if !m.win.open {
		t.Fatal("space c opens the window")
	}
	return apply(t, m, func() tea.Msg { // the Databases call, alone or in a batch
		msg := cmd()
		batch, ok := msg.(tea.BatchMsg)
		if !ok {
			return msg
		}
		for _, c := range batch {
			if c == nil {
				continue
			}
			if msg, ok := c().(dbListMsg); ok {
				return msg
			}
		}
		return nil
	})
}

func boxText(m Model) string {
	box, _, _ := m.connBox()
	return ansi.Strip(box)
}

func TestConnectionsWindow(t *testing.T) {
	sw := &fakeSwitcher{next: &fakeDB{}, tabs: workspace.Workspace{Tabs: []workspace.Tab{{Name: "prod work", SQL: "select 2"}}}}
	m, _ := switchModel(t, sw)
	m = openWindow(t, m)

	box := boxText(m)
	for _, want := range []string{"Connections ─ Databases", "● local", "prod", "ctrl+n new", "1 of 2"} {
		if !strings.Contains(box, want) {
			t.Errorf("connections page lacks %q:\n%s", want, box)
		}
	}
	if strings.Contains(box, "template1") {
		t.Errorf("databases are on their own page:\n%s", box)
	}

	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	box = boxText(m)
	for _, want := range []string{"● testdb", "other", "template0", "template1", "tab connections", "of 5"} {
		if !strings.Contains(box, want) {
			t.Errorf("databases page lacks %q:\n%s", want, box)
		}
	}
	if it, _ := m.win.pick.selected(); it.label != "testdb" {
		t.Errorf("the open database is selected, got %q", it.label)
	}
	m = typeKeys(t, m, "oth")
	if items := m.win.pick.matches(); len(items) != 1 || items[0].label != "other" {
		t.Fatalf("typing filters: %+v", items)
	}
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace}, tea.KeyPressMsg{Code: tea.KeyBackspace}, tea.KeyPressMsg{Code: tea.KeyBackspace})

	t.Run("template0 refuses, with the reason", func(t *testing.T) {
		m := typeKeys(t, m, "template0")
		m, cmd := update(t, m, enter)
		if cmd != nil || !m.win.open || !strings.Contains(m.win.err, "allows no connections") {
			t.Errorf("err = %q", m.win.err)
		}
	})

	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyTab}, tea.KeyPressMsg{Code: tea.KeyDown})
	m, cmd := update(t, m, enter)
	if m.win.open || cmd == nil {
		t.Fatal("enter switches and closes the window")
	}
	m, _ = update(t, m, cmd())
	if sw.asked[0] != "conn:prod" || m.connName != "prod" {
		t.Fatalf("asked=%v connName=%q", sw.asked, m.connName)
	}
	if len(m.tabs) != 1 || m.tab().name != "prod work" || m.tab().ed.Value() != "select 2" {
		t.Errorf("prod's saved tabs replace the open ones: %d %q", len(m.tabs), m.tab().name)
	}

	t.Run("the current entry does not reconnect", func(t *testing.T) {
		m, _ := switchModel(t, &fakeSwitcher{})
		m, _ = ex(t, m, "conn")
		m, cmd := update(t, m, enter)
		if cmd != nil || !strings.Contains(m.message, "Already connected to local") {
			t.Errorf("message = %q", m.message)
		}
	})
	t.Run("esc closes; a bare \\c opens it", func(t *testing.T) {
		m, _ := switchModel(t, &fakeSwitcher{})
		m.tab().ed.SetValue("\\c")
		m, _ = update(t, m, ctrlR)
		if !m.win.open {
			t.Fatal("\\c alone opens the window")
		}
		m, _ = update(t, m, esc)
		if m.win.open {
			t.Error("esc closes it")
		}
	})
}

func TestConnectionForm(t *testing.T) {
	ctrl := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }
	store := &fakeConnStore{conns: []ConnectionInfo{{Name: "local", URL: "postgres://me@h/testdb"}, {Name: "prod", URL: "postgres://app@db/app"}}}
	m, _ := switchModel(t, &fakeSwitcher{})
	m.connStore, m.conns = store, store.conns
	m = openWindow(t, m)

	m, _ = update(t, m, ctrl('n'))
	if m.win.form == nil {
		t.Fatal("ctrl+n opens the form")
	}
	if box := boxText(m); !strings.Contains(box, "New connection") || !strings.Contains(box, "▸ SSL") || !strings.Contains(box, "▸ SSH tunnel") || !strings.Contains(box, "keyring") || strings.Contains(box, "password cmd") {
		t.Errorf("form:\n%s", box)
	}
	tab := tea.KeyPressMsg{Code: tea.KeyTab}
	m = typeKeys(t, m, "stage")
	m, _ = update(t, m, tab)
	m, _ = update(t, m, tea.PasteMsg{Content: "postgres://me:s3cret@stage.internal:6432/app?sslmode=require"})
	f := m.win.form
	if f.value(fHost) != "stage.internal" || f.value(fPort) != "6432" || f.value(fUser) != "me" || f.value(fDatabase) != "app" || f.fields[fPassword].Value() != "s3cret" {
		t.Fatalf("pasting a URL fills the fields: %q %q %q %q", f.value(fHost), f.value(fPort), f.value(fUser), f.value(fDatabase))
	}
	box := boxText(m)
	if strings.Contains(box, "…") {
		t.Errorf("no field overflows the frame:\n%s", box)
	}
	if strings.Contains(box, "s3cret") || !strings.Contains(box, "••••••") || !strings.Contains(box, "▾ SSL") || !strings.Contains(box, "require") {
		t.Errorf("the password is masked and sslmode fills the open SSL section:\n%s", box)
	}
	m, cmd := update(t, m, enter)
	m = apply(t, m, cmd)
	if m.win.form != nil || len(store.conns) != 3 || store.conns[2].URL != "postgres://me@stage.internal:6432/app?sslmode=require" {
		t.Fatalf("saved: form=%v conns=%+v", m.win.form, store.conns)
	}
	if store.passwords["stage"] != "s3cret" || !strings.Contains(m.message, "keyring") {
		t.Errorf("the password goes to the store, not the URL: %v %q", store.passwords, m.message)
	}
	if it, _ := m.win.pick.selected(); it.label != "stage" {
		t.Errorf("the new connection is selected, got %q", it.label)
	}

	m, cmd = update(t, m, ctrl('e'))
	if f := m.win.form; f == nil || f.old != "stage" || f.value(fHost) != "stage.internal" || f.value(fPort) != "6432" {
		t.Fatal("ctrl+e opens the form filled in")
	}
	m = apply(t, m, cmd) // the keyring read
	if v := m.win.form.fields[fPassword].Value(); v != "s3cret" {
		t.Fatalf("editing loads the saved password, got %q", v)
	}
	if box := boxText(m); strings.Contains(box, "s3cret") {
		t.Errorf("loaded hidden:\n%s", box)
	}
	m, _ = update(t, m, ctrl('r'))
	if box := boxText(m); !strings.Contains(box, "s3cret") {
		t.Errorf("ctrl+r shows the saved password:\n%s", box)
	}
	t.Run("an untouched password is not written again; a cleared one is forgotten", func(t *testing.T) {
		store.passwords["stage"] = "s3cret"
		m, cmd := update(t, m, ctrl('s'))
		if msg := cmd().(connsChangedMsg); strings.Contains(msg.note, "password") {
			t.Errorf("untouched: %q", msg.note)
		}
		m, _ = update(t, m, ctrl('e'))
		m = apply(t, m, func() tea.Msg { return passwordLoadedMsg{name: "stage", password: "s3cret"} })
		for range 4 {
			m, _ = update(t, m, tab)
		}
		m, _ = update(t, m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}) // clear the line
		m, cmd = update(t, m, ctrl('s'))
		m = apply(t, m, cmd)
		if _, ok := store.passwords["stage"]; ok || !strings.Contains(m.message, "removed from the keyring") {
			t.Errorf("cleared: %v %q", store.passwords, m.message)
		}
		store.passwords["stage"] = "s3cret"
	})
	m, _ = update(t, m, esc)
	if m.win.form != nil || !m.win.open {
		t.Fatal("esc leaves the form, not the window")
	}

	m, _ = update(t, m, ctrl('x'))
	if !strings.Contains(boxText(m), "Delete stage?") {
		t.Fatalf("ctrl+x asks:\n%s", boxText(m))
	}
	m, cmd = update(t, m, char('y'))
	m = apply(t, m, cmd)
	if len(store.conns) != 2 {
		t.Errorf("y deletes: %+v", store.conns)
	}

	t.Run("the open connection cannot be deleted", func(t *testing.T) {
		m := typeKeys(t, m, "local")
		m, _ = update(t, m, ctrl('x'))
		if m.win.deleting != "" || !strings.Contains(m.win.err, "connected to local") {
			t.Errorf("deleting=%q err=%q", m.win.deleting, m.win.err)
		}
	})
	t.Run("ctrl+r shows and hides the password; alt+backspace deletes a word", func(t *testing.T) {
		m, _ := update(t, m, ctrl('n'))
		m, _ = update(t, m, tab, tab, tab, tab) // name host port user → password
		if m.win.form.current().field != fPassword {
			t.Fatalf("focus on %d", m.win.form.current().field)
		}
		m = typeKeys(t, m, "abc def")
		if box := boxText(m); strings.Contains(box, "abc") || !strings.Contains(box, "•••••••") || !strings.Contains(box, "ctrl+r show password") {
			t.Errorf("hidden by default, even when focused:\n%s", box)
		}
		m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModAlt})
		if v := m.win.form.fields[fPassword].Value(); v != "abc " {
			t.Errorf("alt+backspace while hidden left %q", v)
		}
		m, _ = update(t, m, ctrl('r'))
		if box := boxText(m); !strings.Contains(box, "abc") || !strings.Contains(box, "ctrl+r hide password") {
			t.Errorf("ctrl+r shows it:\n%s", box)
		}
		m, _ = update(t, m, tab)
		if box := boxText(m); !strings.Contains(box, "abc") {
			t.Errorf("it stays shown when the focus moves on:\n%s", box)
		}
		m, _ = update(t, m, ctrl('r'))
		if box := boxText(m); strings.Contains(box, "abc") {
			t.Errorf("ctrl+r again hides it:\n%s", box)
		}
	})
	t.Run("SSL mode is checked", func(t *testing.T) {
		m, _ := update(t, m, ctrl('n'))
		m = typeKeys(t, m, "s")
		m, _ = update(t, m, tab)
		m = typeKeys(t, m, "h")
		m, _ = update(t, m, tab, tab, tab, tab, tab, tab, tab, enter, tab) // → group, read-only, SSL heading, open, mode
		m = typeKeys(t, m, "verify")
		m, cmd := update(t, m, enter)
		if cmd != nil || !strings.Contains(m.win.form.err, "verify-full") {
			t.Errorf("err = %q", m.win.form.err)
		}
	})
	t.Run("an SSH tunnel is saved with the connection", func(t *testing.T) {
		m, _ := update(t, m, ctrl('n'))
		m = typeKeys(t, m, "behind")
		m, _ = update(t, m, tab)
		m = typeKeys(t, m, "db.internal")
		for m.win.form.current() != (formRow{field: -1, section: 1}) {
			m, _ = update(t, m, tab)
		}
		if box := boxText(m); !strings.Contains(box, "▸ SSH tunnel") || !strings.Contains(box, "off") {
			t.Errorf("closed and off:\n%s", box)
		}
		m, _ = update(t, m, enter, tab)
		m = typeKeys(t, m, "bastion")
		m, _ = update(t, m, tab)
		m = typeKeys(t, m, "2222")
		m, _ = update(t, m, enter)
		if !strings.Contains(m.win.form.err, "needs a user") {
			t.Fatalf("err = %q", m.win.form.err)
		}
		m, _ = update(t, m, tab)
		m = typeKeys(t, m, "me")
		m, cmd := update(t, m, enter)
		m = apply(t, m, cmd)
		var got *SSHInfo
		for _, c := range store.conns {
			if c.Name == "behind" {
				got = c.SSH
			}
		}
		if got == nil || *got != (SSHInfo{Host: "bastion", Port: 2222, User: "me"}) {
			t.Fatalf("ssh = %+v", got)
		}
		m, _ = update(t, m, ctrl('e'))
		if f := m.win.form; f == nil || !f.open[1] || f.value(fSSHHost) != "bastion" || f.value(fSSHPort) != "2222" {
			t.Error("editing opens the SSH section filled in")
		}
	})
	t.Run("typing a URL by hand fills the fields when leaving host", func(t *testing.T) {
		m, _ := update(t, m, ctrl('n'))
		m = typeKeys(t, m, "dev")
		m, _ = update(t, m, tab)
		m = typeKeys(t, m, "postgres://")
		if m.win.form.value(fHost) != "postgres://" {
			t.Fatal("not split while typing")
		}
		m = typeKeys(t, m, "u@devhost/d")
		m, _ = update(t, m, tab)
		if f := m.win.form; f.value(fHost) != "devhost" || f.value(fUser) != "u" || f.focus != fPort {
			t.Errorf("host=%q user=%q focus=%d", f.value(fHost), f.value(fUser), f.focus)
		}
	})
	t.Run("name and host are needed", func(t *testing.T) {
		m, _ := update(t, m, ctrl('n'))
		m, cmd := update(t, m, enter)
		if cmd != nil || !strings.Contains(m.win.form.err, "name") {
			t.Errorf("err = %q", m.win.form.err)
		}
	})
	t.Run("saved, but the keyring failed: the form closes and says so", func(t *testing.T) {
		m, _ := update(t, m, ctrl('n'))
		m = typeKeys(t, m, "x")
		m, _ = update(t, m, tab)
		m = typeKeys(t, m, "h")
		m, cmd := update(t, m, enter)
		msg := cmd().(connsChangedMsg)
		msg.err = errors.New("saved, but could not save the password in the keyring: locked")
		m, _ = update(t, m, msg)
		if m.win.form != nil || !strings.Contains(m.message, "locked") {
			t.Errorf("form=%v message=%q", m.win.form, m.message)
		}
	})
	t.Run("a refused save keeps the form with the reason", func(t *testing.T) {
		store.err = errors.New(`name "my db": use letters, digits, - and _`)
		m, _ := update(t, m, ctrl('n'))
		m = typeKeys(t, m, "my db")
		m, _ = update(t, m, tab)
		m = typeKeys(t, m, "h")
		m, cmd := update(t, m, ctrl('s'))
		m = apply(t, m, cmd)
		if m.win.form == nil || !strings.Contains(m.win.form.err, "letters, digits") {
			t.Errorf("form=%v", m.win.form)
		}
		store.err = nil
	})
}

func TestPickerSize(t *testing.T) {
	for _, c := range []struct{ w, h, ww, wh int }{
		{100, 40, 80, 32}, {300, 100, 180, 50}, {80, 18, 64, 14}, {50, 10, 50, 10},
	} {
		if w, h := pickerSize(c.w, c.h); w != c.ww || h != c.wh {
			t.Errorf("pickerSize(%d, %d) = %d, %d; want %d, %d", c.w, c.h, w, h, c.ww, c.wh)
		}
	}
	st := newStyles(theme.TokyoNight(), "NULL")
	p := newPicker("esc close", "Test")
	p.open([]pickItem{{label: "a"}})
	few := st.pickerView(p, 100, 40)
	var many []pickItem
	for i := range 200 {
		many = append(many, pickItem{label: fmt.Sprint(i)})
	}
	p.open(many)
	lots := st.pickerView(p, 100, 40)
	if lipgloss.Width(few) != lipgloss.Width(lots) || lipgloss.Height(few) != lipgloss.Height(lots) {
		t.Errorf("the window keeps its size: %dx%d vs %dx%d", lipgloss.Width(few), lipgloss.Height(few), lipgloss.Width(lots), lipgloss.Height(lots))
	}
	if lipgloss.Width(few) != 80 || lipgloss.Height(few) != 32 {
		t.Errorf("window is %dx%d, want 80x32", lipgloss.Width(few), lipgloss.Height(few))
	}
}

func TestLeader(t *testing.T) {
	m := withSQL(&fakeDB{}, "select 1")
	m, _ = update(t, m, char(' '))
	line := ansi.Strip(m.View().Content)
	for _, want := range []string{"─ space ─", "w save", "q close", "t tabs…", "f find…", "e explore…", "r runbooks", "a processes", "m read/write"} {
		if !strings.Contains(line, want) {
			t.Errorf("after space the bottom line lists %q:\n%s", want, line)
		}
	}
	m, _ = update(t, m, char('f'))
	if line := ansi.Strip(m.View().Content); !strings.Contains(line, "─ space f ─") || !strings.Contains(line, "q queries") || !strings.Contains(line, "h history") || !strings.Contains(line, "f format") {
		t.Errorf("after space f, the group's keys:\n%s", line)
	}
	m, _ = update(t, m, esc)
	if m.leader != "" || m.tab().ed.Value() != "select 1" {
		t.Error("esc cancels, typing nothing")
	}

	m, _ = update(t, m, char(' '), char('t'), char('o'))
	if len(m.tabs) != 2 || m.cur != 1 {
		t.Fatalf("space t o opens a tab: %d", len(m.tabs))
	}
	m, _ = update(t, m, char(' '), char('t'), char('x'))
	if len(m.tabs) != 1 {
		t.Fatalf("space t x closes it: %d", len(m.tabs))
	}
	m, _ = update(t, m, char(' '), char('t'), char('o'), char(' '), char('q'))
	if len(m.tabs) != 1 {
		t.Fatalf("space q closes the tab: %d", len(m.tabs))
	}
	m, _ = update(t, m, char('?'))
	if !m.helpOpen {
		t.Fatal("? opens the keybindings")
	}
	m, _ = update(t, m, esc, char(' '), char('w'))
	if !m.cmdActive || m.cmdline.Value() != "w Query 1" {
		t.Errorf("space w saves the tab, asking a name first: %q", m.cmdline.Value())
	}
	m, _ = update(t, m, esc, char(' '), char('z'))
	if !strings.Contains(m.message, "space z is not a key") || m.leader != "" {
		t.Errorf("unknown: %q", m.message)
	}
	m, cmd := update(t, m, char(' '), char('m'))
	m = apply(t, m, cmd)
	if !m.write || !strings.Contains(ansi.Strip(m.accessText()), "WRITE") {
		t.Fatal("space m allows writes")
	}
	m, cmd = update(t, m, char(' '), char('m'))
	m = apply(t, m, cmd)
	if m.write {
		t.Error("space m again is read-only")
	}
	m.conns, m.connName = []ConnectionInfo{{Name: "prod", ReadOnly: true}}, "prod"
	m, cmd = update(t, m, char(' '), char('m'))
	if cmd != nil || m.write || !strings.Contains(m.message, "read-only") {
		t.Errorf("a read_only connection refuses it: %q", m.message)
	}

	t.Run("H and L switch tabs", func(t *testing.T) {
		m := withSQL(&fakeDB{}, "select 1")
		m, _ = update(t, m, char(' '), char('t'), char('o'), char(' '), char('t'), char('o'))
		m, _ = update(t, m, char('H'))
		if m.cur != 1 {
			t.Fatalf("H: cur=%d", m.cur)
		}
		m, _ = update(t, m, char('L'), char('L'))
		if m.cur != 0 {
			t.Errorf("L wraps: cur=%d", m.cur)
		}
		m, _ = update(t, m, ctrlJ, char('L'))
		if m.cur != 1 {
			t.Errorf("L in the results: cur=%d", m.cur)
		}
		m, _ = update(t, m, ctrlK, char('i'), char('H'))
		if m.cur != 1 || !strings.HasSuffix(m.tab().ed.Value(), "H") {
			t.Errorf("in insert mode H is typed: cur=%d %q", m.cur, m.tab().ed.Value())
		}
	})
	t.Run("in insert mode ctrl+w and ctrl+t are vim's", func(t *testing.T) {
		m := withSQL(&fakeDB{}, "select id")
		m, _ = update(t, m, char('A'), tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl}, tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})
		if len(m.tabs) != 1 || m.tab().ed.Value() != "select " {
			t.Errorf("tabs=%d value=%q", len(m.tabs), m.tab().ed.Value())
		}
		m, _ = update(t, m, esc, tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})
		if len(m.tabs) != 2 {
			t.Error("in normal mode ctrl+t still opens a tab")
		}
	})
}

func TestHelpWindow(t *testing.T) {
	m := withSQL(&fakeDB{}, "select 1")
	m, _ = update(t, m, char('?'))
	if !m.helpOpen {
		t.Fatal("? opens the keys window")
	}
	box := m.st.pickerView(m.help, m.width, m.height)
	for _, want := range []string{"Keybindings", "(type to filter)", "──  Run", "──  Session", "esc close"} {
		if !strings.Contains(ansi.Strip(box), want) {
			t.Errorf("window lacks %q", want)
		}
	}
	m = typeKeys(t, m, "rollback")
	if it, ok := m.help.selected(); !ok || !strings.Contains(it.label, ":rollback") {
		t.Errorf("searching finds :rollback, got %+v", it)
	}
	if box := ansi.Strip(m.st.pickerView(m.help, m.width, m.height)); !strings.Contains(box, "/ rollback") || !strings.Contains(box, "FAILED TRANSACTION") {
		t.Errorf("the filter shows in the border and the detail under the list:\n%s", box)
	}
	m, _ = update(t, m, esc)
	if m.helpOpen || m.tab().ed.Value() != "select 1" {
		t.Error("esc closes it, and typing in it never reaches the editor")
	}

	t.Run("every important key is documented", func(t *testing.T) {
		var all strings.Builder
		for _, b := range bindings {
			all.WriteString(b.keys + " " + b.more + " ")
		}
		for _, key := range []string{"ctrl+enter", "ctrl+c", ":fmt", `\dt`, `\x`, "space w", ":rw", ":ro", ":commit", ":rollback",
			`\c`, "space ee", "space q", "space fq", "space fh", "space ff", "space to", "space tx", "space a", "space r", ":ws", ":all", ":export", `\copy`, "ctrl+t", "ctrl+w", "alt+h", "alt+1", "ctrl+s", ":w!", "ctrl+j", "gg", "⏎", "jk", "d c y", "v V", ":qa!"} {
			if !strings.Contains(all.String(), key) {
				t.Errorf("%q is not in the ? window", key)
			}
		}
	})
	t.Run(":help", func(t *testing.T) {
		m := withSQL(&fakeDB{}, "")
		m, _ = ex(t, m, "help")
		if !m.helpOpen {
			t.Error(":help")
		}
	})
}

func TestPasswordWindow(t *testing.T) {
	ctrl := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }
	// asking switches to prod, whose password is "right", and returns the
	// open password window.
	asking := func(t *testing.T) (Model, *fakeSwitcher, *fakeConnStore) {
		t.Helper()
		sw := &fakeSwitcher{next: &fakeDB{}, password: "right"}
		store := &fakeConnStore{}
		m, _ := switchModel(t, sw)
		m.connStore = store
		m, cmd := ex(t, m, "conn")
		m = apply(t, m, cmd)
		m, cmd = update(t, m, tea.KeyPressMsg{Code: tea.KeyDown}, enter) // prod
		m = apply(t, m, cmd)
		if m.ask == nil || m.ask.target != "prod" || !m.ask.conn {
			t.Fatalf("a refused password opens the window: %+v", m.ask)
		}
		return m, sw, store
	}

	m, sw, store := asking(t)
	box, _, _ := m.askBox()
	if b := ansi.Strip(box); !strings.Contains(b, "Password for prod") || !strings.Contains(b, "[x] save it to the keyring for prod") {
		t.Errorf("window:\n%s", b)
	}
	m = typeKeys(t, m, "right")
	m, cmd := update(t, m, enter)
	m, cmd = update(t, m, cmd()) // connected; the keyring write follows
	if m.ask != nil || m.connName != "prod" || cmd == nil {
		t.Fatalf("the right password connects: ask=%v conn=%q", m.ask, m.connName)
	}
	m = applyAll(t, m, cmd)
	if store.passwords["prod"] != "right" || !strings.Contains(m.message, "saved to the keyring") {
		t.Errorf("saved=%v message=%q", store.passwords, m.message)
	}
	if got := sw.typed[len(sw.typed)-1]; got != "right" {
		t.Errorf("the typed password went to the switcher: %q", got)
	}

	t.Run("a wrong password asks again", func(t *testing.T) {
		m, _, _ := asking(t)
		m = typeKeys(t, m, "nope")
		m, cmd := update(t, m, enter)
		m = apply(t, m, cmd)
		if m.ask == nil || !m.ask.retry || m.ask.input.Value() != "" {
			t.Fatalf("ask = %+v", m.ask)
		}
		if b, _, _ := m.askBox(); !strings.Contains(ansi.Strip(b), "refused that password") {
			t.Error("says the password was refused")
		}
	})
	t.Run("esc cancels", func(t *testing.T) {
		m, _, _ := asking(t)
		m, _ = update(t, m, esc)
		if m.ask != nil || m.connName != "local" {
			t.Error("still on local, window closed")
		}
	})
	t.Run("ctrl+r shows the typed password", func(t *testing.T) {
		m, _, _ := asking(t)
		m = typeKeys(t, m, "abc")
		if b, _, _ := m.askBox(); strings.Contains(ansi.Strip(b), "abc") {
			t.Error("hidden")
		}
		m, _ = update(t, m, ctrl('r'))
		if b, _, _ := m.askBox(); !strings.Contains(ansi.Strip(b), "abc") {
			t.Error("ctrl+r shows it")
		}
	})
	t.Run("not saved when unticked", func(t *testing.T) {
		m, _, store := asking(t)
		m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyTab}, char(' '))
		if m.ask.save {
			t.Fatal("space unticks it")
		}
		m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
		m = typeKeys(t, m, "right")
		m, cmd := update(t, m, enter)
		m = apply(t, m, cmd)
		if m.ask != nil || m.connName != "prod" || store.passwords["prod"] != "" {
			t.Errorf("connected=%q saved=%v", m.connName, store.passwords)
		}
	})
	t.Run("\\c to a database asks too", func(t *testing.T) {
		sw := &fakeSwitcher{next: &fakeDB{}, password: "right"}
		m, _ := switchModel(t, sw)
		m.tab().ed.SetValue("\\c other")
		m, cmd := update(t, m, ctrlR)
		m = apply(t, m, cmd)
		if m.ask == nil || m.ask.conn || m.ask.saveAs != "local" {
			t.Fatalf("ask = %+v", m.ask)
		}
	})
}

func TestReadOnlyConnection(t *testing.T) {
	ctrl := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }
	f := &fakeDB{}
	m := withSQL(f, "")
	m.conns = []ConnectionInfo{{Name: "prod", URL: "postgres://app@db/app", ReadOnly: true}}
	m.connName = "prod"

	if !strings.Contains(ansi.Strip(m.accessText()), "READ ONLY") {
		t.Errorf("status bar: %q", ansi.Strip(m.accessText()))
	}
	m, cmd := ex(t, m, "rw")
	if cmd != nil || m.write || !strings.Contains(m.message, "read_only in config.toml") {
		t.Errorf(":rw refused: write=%v message=%q", m.write, m.message)
	}

	t.Run("the form sets it", func(t *testing.T) {
		store := &fakeConnStore{conns: []ConnectionInfo{{Name: "local", URL: "postgres://me@h/db"}}}
		m, _ := switchModel(t, &fakeSwitcher{})
		m.connStore, m.conns = store, store.conns
		m = openWindow(t, m)
		m, _ = update(t, m, ctrl('e'))
		for m.win.form.current().field != rowReadOnly {
			m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
		}
		if b := boxText(m); !strings.Contains(b, "[ ] :rw allowed") {
			t.Errorf("off:\n%s", b)
		}
		m, _ = update(t, m, char(' '))
		if b := boxText(m); !strings.Contains(b, "[x] :rw refused") {
			t.Errorf("space ticks it:\n%s", b)
		}
		m, cmd := update(t, m, ctrl('s'))
		m = apply(t, m, cmd)
		if !store.conns[0].ReadOnly {
			t.Errorf("saved: %+v", store.conns)
		}
	})
}

func TestSavedQueriesWindow(t *testing.T) {
	ctrl := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }
	lib := fakeLib{"active-users": "select *\n  from users\n where active", "slow-queries": "select * from pg_stat_activity"}
	m := New(&fakeDB{}, Options{Label: "x", Library: lib})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})

	m, _ = update(t, m, char(' '), char('f'), char('q'))
	if !m.qwin.open {
		t.Fatal("space f q opens saved queries")
	}
	box := ansi.Strip(m.listBox(m.qwin, ""))
	for _, want := range []string{"Saved queries", "active-users", "slow-queries", "just now", "of 2"} {
		if !strings.Contains(box, want) {
			t.Errorf("window lacks %q:\n%s", want, box)
		}
	}

	m = typeKeys(t, m, "slow")
	m, _ = update(t, m, enter)
	if m.qwin.open || m.tab().saved != "slow-queries" || m.tab().ed.Value() != lib["slow-queries"] || m.tab().dirty() {
		t.Fatalf("enter opens it, linked: open=%v saved=%q dirty=%v", m.qwin.open, m.tab().saved, m.tab().dirty())
	}
	if len(m.tabs) != 1 {
		t.Errorf("an empty tab is reused, got %d tabs", len(m.tabs))
	}

	t.Run("opening it again goes to its tab", func(t *testing.T) {
		m, _ := update(t, m, ctrl('t'))
		m, _ = ex(t, m, "queries")
		m = typeKeys(t, m, "slow")
		m, _ = update(t, m, enter)
		if m.cur != 0 || len(m.tabs) != 2 {
			t.Errorf("cur=%d tabs=%d", m.cur, len(m.tabs))
		}
	})
	t.Run("another one opens in a new tab", func(t *testing.T) {
		m, _ := update(t, m, char(' '), char('f'), char('q'))
		m = typeKeys(t, m, "active")
		m, _ = update(t, m, enter)
		if len(m.tabs) != 2 || m.tab().name != "active-users" {
			t.Errorf("tabs=%d name=%q", len(m.tabs), m.tab().name)
		}
	})

	m, _ = update(t, m, char(' '), char('f'), char('q'))
	m = typeKeys(t, m, "slow")
	m, _ = update(t, m, ctrl('x'))
	if box := ansi.Strip(m.listBox(m.qwin, "Delete "+m.qwin.deleting+".sql?")); !strings.Contains(box, "Delete slow-queries.sql? y deletes") {
		t.Fatalf("ctrl+x asks:\n%s", box)
	}
	m, _ = update(t, m, char('y'))
	if _, ok := lib["slow-queries"]; ok {
		t.Fatal("y deletes the file")
	}
	m, _ = update(t, m, esc)
	if m.tab().saved != "" || !m.tab().dirty() || m.tab().ed.Value() == "" {
		t.Error("the tab keeps its text and shows the dot again")
	}
}

// fakeHistory keeps entries in memory, oldest first.
type fakeHistory struct{ entries []history.Entry }

func (h *fakeHistory) Append(e history.Entry) error { h.entries = append(h.entries, e); return nil }
func (h *fakeHistory) Load() ([]history.Entry, error) {
	out := make([]history.Entry, len(h.entries))
	for i, e := range h.entries {
		out[len(out)-1-i] = e
	}
	return out, nil
}

func TestHistory(t *testing.T) {
	h := &fakeHistory{}
	f := &fakeDB{result: db.Result{Columns: []string{"n"}, Rows: [][][]byte{{[]byte("1")}, {[]byte("2")}}}}
	m := New(f, Options{Label: "local · me@h:5432/app", History: h})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})

	runIt := func(m Model, sql string) Model {
		t.Helper()
		m.tab().ed.SetValue(sql)
		m, cmd := update(t, m, ctrlR)
		m, cmd = update(t, m, done(t, cmd))
		return apply(t, m, cmd) // the history write
	}
	m = runIt(m, "  select n\n  from t  ")
	if len(h.entries) != 1 {
		t.Fatalf("a run is recorded: %+v", h.entries)
	}
	if e := h.entries[0]; e.SQL != "select n\n  from t" || e.Database != "app" || e.Rows != 2 || e.Error != "" || e.Time.IsZero() {
		t.Errorf("entry = %+v", e)
	}

	f.queryErr = &pgconn.PgError{Severity: "ERROR", Code: "42P01", Message: `relation "nope" does not exist`}
	m = runIt(m, "select * from nope")
	if e := h.entries[1]; !strings.Contains(e.Error, "42P01") {
		t.Errorf("a failed run is recorded with its error: %+v", e)
	}
	f.queryErr = nil
	m = runIt(m, `\dt`)
	if e := h.entries[2]; e.SQL != `\dt` {
		t.Errorf("a meta-command is kept as typed: %q", e.SQL)
	}

	m, _ = update(t, m, char(' '), char('f'), char('h'))
	if !m.hwin.open {
		t.Fatal("space f h opens history")
	}
	box := ansi.Strip(m.listBox(m.hwin, ""))
	for _, want := range []string{"History", `\dt`, "select * from nope", "failed", "select n from t", "1 of 3", "ms"} {
		if !strings.Contains(box, want) {
			t.Errorf("window lacks %q:\n%s", want, box)
		}
	}
	m = typeKeys(t, m, "from t")
	m, _ = update(t, m, enter)
	if m.hwin.open || len(m.tabs) != 2 || m.tab().ed.Value() != "select n\n  from t" || !m.tab().dirty() {
		t.Errorf("enter opens it in a new tab, unsaved: tabs=%d value=%q", len(m.tabs), m.tab().ed.Value())
	}

	t.Run("off", func(t *testing.T) {
		m := withSQL(&fakeDB{}, "select 1")
		m, cmd := ex(t, m, "history")
		if cmd != nil || m.hwin.open || !strings.Contains(m.message, "history_size") {
			t.Errorf("message = %q", m.message)
		}
	})
}

func TestSaveStatement(t *testing.T) {
	lib := fakeLib{}
	m := New(&fakeDB{}, Options{Label: "x", Library: lib})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m.tab().ed.SetValue("select 1;\n\nselect 2\n  from t;")
	m, _ = update(t, m, char('G')) // onto the second statement

	m, cmd := ex(t, m, "ws second")
	m = apply(t, m, cmd)
	if lib["second"] != "select 2\n  from t;\n" {
		t.Fatalf("saved %q", lib["second"])
	}
	if !strings.Contains(m.message, "Saved second (1 statement)") {
		t.Errorf("message = %q", m.message)
	}
	if m.tab().saved != "" || m.tab().ed.Value() != "select 1;\n\nselect 2\n  from t;" {
		t.Error("the tab is left as it was, not linked")
	}

	t.Run("an existing name needs :ws!", func(t *testing.T) {
		m, cmd := ex(t, m, "ws second")
		if cmd != nil || !strings.Contains(m.message, ":ws! second replaces it") {
			t.Fatalf("message = %q", m.message)
		}
		m, cmd = ex(t, m, "ws! second")
		_ = apply(t, m, cmd)
		if lib["second"] != "select 2\n  from t;\n" {
			t.Errorf("replaced with %q", lib["second"])
		}
	})
	t.Run("a selection saves what is selected", func(t *testing.T) {
		m, _ := update(t, m, char('g'), char('g'), char('V'), char('G'), char(' '), char('w'))
		m = typeKeys(t, m, "both")
		m, cmd := update(t, m, enter)
		m = apply(t, m, cmd)
		if lib["both"] != "select 1;\n\nselect 2\n  from t;\n" || !strings.Contains(m.message, "2 statements") {
			t.Errorf("saved %q, message %q", lib["both"], m.message)
		}
	})
	t.Run("esc forgets the captured statement", func(t *testing.T) {
		m, _ := update(t, m, char('V'), char(' '), char('w'), esc)
		if m.stmt != nil || m.cmdActive {
			t.Error("cleared")
		}
	})
	t.Run("nothing under the cursor", func(t *testing.T) {
		m := New(&fakeDB{}, Options{Label: "x", Library: fakeLib{}})
		m, _ = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
		m, _ = ex(t, m, "ws x")
		if m.cmdActive || !strings.Contains(m.message, "Nothing to save") {
			t.Errorf("message = %q", m.message)
		}
	})
}

func TestRowLimit(t *testing.T) {
	f := &fakeDB{result: db.Result{Columns: []string{"g"}, Rows: [][][]byte{{[]byte("1")}, {[]byte("2")}, {[]byte("3")}}, More: true}}
	h := &fakeHistory{}
	m := New(f, Options{Label: "local · me@h:5432/app", RowLimit: 3, History: h})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 140, Height: 30})
	m.tab().ed.SetValue("select g from big")

	m, cmd := update(t, m, ctrlR)
	m, cmd = update(t, m, done(t, cmd))
	m = apply(t, m, cmd)
	if f.limit != 3 {
		t.Errorf("the row limit goes to the database: %d", f.limit)
	}
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "first 3 rows · more not loaded · :all loads every row") {
		t.Errorf("the footer says the result was cut:\n%s", v)
	}
	if e := h.entries[0]; e.Rows != 3 || !e.More || !strings.Contains(historyDetail(e), "3+ rows") {
		t.Errorf("history knows it was cut: %+v", e)
	}

	m, cmd = ex(t, m, "all")
	_ = done(t, cmd)
	if f.limit != 0 || f.query != "select g from big" {
		t.Errorf(":all runs the statement again with no limit: limit=%d query=%q", f.limit, f.query)
	}
}

func TestExport(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	f := &fakeDB{result: db.Result{Columns: []string{"id", "name"}, Types: []string{"int8", "text"},
		Rows: [][][]byte{{[]byte("1"), []byte("a")}, {[]byte("2"), nil}}}}
	m := withSQL(f, "select id, name from t")
	m, cmd := update(t, m, ctrlR)
	m, _ = update(t, m, done(t, cmd))

	m, cmd = ex(t, m, "export out.csv")
	m = apply(t, m, cmd)
	data, err := os.ReadFile(filepath.Join(dir, "out.csv"))
	if err != nil || string(data) != "id,name\n1,a\n2,\n" {
		t.Fatalf("csv %q %v", data, err)
	}
	if !strings.Contains(m.message, "Wrote 2 rows to "+filepath.Join(dir, "out.csv")) {
		t.Errorf("message = %q", m.message)
	}

	m, cmd = ex(t, m, "export out.csv")
	m = apply(t, m, cmd)
	if !strings.Contains(m.message, ":export! replaces it") {
		t.Errorf("an existing file is refused: %q", m.message)
	}
	m, cmd = ex(t, m, "export! out.csv")
	m = apply(t, m, cmd)
	if !strings.Contains(m.message, "Wrote 2 rows") {
		t.Errorf(":export! replaces: %q", m.message)
	}
	m, cmd = ex(t, m, "export out.ods")
	if cmd != nil || !strings.Contains(m.message, ".csv, .json, .md or .xlsx") {
		t.Errorf("unknown format: %q", m.message)
	}
	m, cmd = ex(t, m, "export out.xlsx")
	m = apply(t, m, cmd)
	if !strings.Contains(m.message, "Wrote 2 rows to "+filepath.Join(dir, "out.xlsx")) {
		t.Errorf("xlsx: %q", m.message)
	}

	t.Run("a cut result says so", func(t *testing.T) {
		m := m
		m.tab().result.More = true
		m, cmd := ex(t, m, "export cut.json")
		m = apply(t, m, cmd)
		if !strings.Contains(m.message, "first 2 rows") || !strings.Contains(m.message, `\copy`) {
			t.Errorf("message = %q", m.message)
		}
	})
	t.Run("nothing to export", func(t *testing.T) {
		m := withSQL(&fakeDB{}, "")
		m, cmd := ex(t, m, "export x.csv")
		if cmd != nil || !strings.Contains(m.message, "Nothing to export") {
			t.Errorf("message = %q", m.message)
		}
	})
}

func TestCopyOut(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	h := &fakeHistory{}
	f := &fakeDB{}
	m := New(f, Options{Label: "local · me@h:5432/app", History: h})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m.tab().ed.SetValue(`\copy (select g from t) to 'g.csv' csv header`)

	m, cmd := update(t, m, ctrlR)
	if !m.running {
		t.Fatal("\\copy runs like a query: ctrl+c cancels it")
	}
	m, cmd = update(t, m, done(t, cmd))
	m = apply(t, m, cmd)
	if f.query != "COPY (select g from t) TO STDOUT csv header" {
		t.Errorf("sql = %q", f.query)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "g.csv")); string(data) != "1\n2\n3\n" {
		t.Errorf("file = %q", data)
	}
	if !strings.Contains(m.message, "COPY 3 · wrote "+filepath.Join(dir, "g.csv")) {
		t.Errorf("message = %q", m.message)
	}
	if len(h.entries) != 1 || h.entries[0].SQL != `\copy (select g from t) to 'g.csv' csv header` || h.entries[0].Tag != "COPY 3" {
		t.Errorf("history = %+v", h.entries)
	}

	m, cmd = update(t, m, ctrlR)
	m, _ = update(t, m, done(t, cmd))
	if m.tab().err == nil || !strings.Contains(m.tab().err.Error(), "never replaces a file") {
		t.Errorf("an existing file is refused: %v", m.tab().err)
	}
}

// runAll runs cmd and feeds back every message, batches included, except
// ticks, until nothing is left.
func runAll(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	queue := []tea.Cmd{cmd}
	for steps := 0; len(queue) > 0 && steps < 50; steps++ {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		msg := c()
		switch msg := msg.(type) {
		case tea.BatchMsg:
			queue = append(queue, msg...)
			continue
		case nil, activityTickMsg, tickMsg:
			continue
		}
		var next tea.Cmd
		m, next = update(t, m, msg)
		if _, tick := msg.(activityMsg); tick {
			continue // its next command is the 2 s tick
		}
		queue = append(queue, next)
	}
	return m
}

func TestActivityWindow(t *testing.T) {
	mon := &fakeMonitor{list: []db.Backend{
		{PID: 101, Type: "client backend", User: "app", Database: "shop", Application: "api", Client: "10.0.0.7", State: "idle in transaction",
			Query: "update orders set status = 'paid' where id = 7", QueryAge: 200 * time.Second, XactAge: 200 * time.Second, Age: time.Hour},
		{PID: 4242, Type: "client backend", User: "me", Database: "shop", Application: "pgterm", State: "active", Query: "select pg_sleep(60)",
			QueryAge: 12 * time.Second, XactAge: 12 * time.Second, Age: time.Minute},
		{PID: 303, Type: "client backend", User: "app", Database: "shop", Application: "api", State: "idle", Query: "select 1", QueryAge: 3 * time.Second, Age: time.Hour},
		{PID: 55, Type: "checkpointer", Age: 48 * time.Hour},
	}}
	m, _ := switchModel(t, &fakeSwitcher{monitor: mon})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 240, Height: 40}) // the widest window: every value whole
	m, cmd := update(t, m, char(' '), char('a'))
	if !m.act.open {
		t.Fatal("space a opens live queries")
	}
	m = runAll(t, m, cmd)
	box := func(m Model) string { b, _, _ := m.activityBox(); return ansi.Strip(b) }
	b := box(m)
	for _, want := range []string{"Active ─ All processes", "pid", "type", "duration", "transaction", "query",
		"client backend", "idle in transaction", "update orders set status = 'paid' where id = 7", "3m20s", "connected",
		"4242 ●", "2 processes · live, every 2s · ● this pgterm · row 1 of 2", "c cancel query · K end session"} {
		if !strings.Contains(b, want) {
			t.Errorf("window lacks %q:\n%s", want, b)
		}
	}
	if strings.Contains(b, "checkpointer") || strings.Contains(b, "select 1 ") {
		t.Errorf("idle sessions and server processes are on the All page:\n%s", b)
	}

	t.Run("tab shows every process", func(t *testing.T) {
		m, _ := update(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
		if b := box(m); !strings.Contains(b, "checkpointer") || !strings.Contains(b, "4 processes") || !strings.Contains(b, "tab active") {
			t.Errorf("all:\n%s", b)
		}
	})
	t.Run("/ filters", func(t *testing.T) {
		m, _ := update(t, m, char('/'))
		m = typeKeys(t, m, "sleep")
		if b := box(m); !strings.Contains(b, "/ sleep") || !strings.Contains(b, "1 processes") || strings.Contains(b, "update orders") {
			t.Errorf("filter:\n%s", b)
		}
		m, _ = update(t, m, enter, char('j'))
		if !strings.Contains(box(m), "1 processes") || m.act.filtering {
			t.Error("enter keeps the filter, keys move again")
		}
	})
	t.Run("this pgterm cannot be signalled from here", func(t *testing.T) {
		m, _ := update(t, m, char('j'), char('c'))
		if m.act.confirm != nil || !strings.Contains(m.act.err, "ctrl+c cancels") {
			t.Errorf("err = %q", m.act.err)
		}
	})
	t.Run("enter opens the cell; t copies the query into a tab", func(t *testing.T) {
		m, _ := update(t, m, char('$'), enter)
		if m.act.view != viewCell {
			t.Fatal("enter opens the cell")
		}
		m, _ = update(t, m, esc, char('t'))
		if m.act.open || len(m.tabs) != 2 || m.tab().ed.Value() != "update orders set status = 'paid' where id = 7" {
			t.Errorf("open=%v tabs=%d value=%q", m.act.open, len(m.tabs), m.tab().ed.Value())
		}
	})

	m, _ = update(t, m, char('c'))
	if b := box(m); !strings.Contains(b, "Cancel the query of pid 101? y cancels") {
		t.Fatalf("c asks:\n%s", b)
	}
	m, _ = update(t, m, char('n'))
	if len(mon.signals) != 0 {
		t.Fatal("any other key keeps it")
	}
	m, _ = update(t, m, char('c'))
	m, cmd = update(t, m, char('y'))
	m = runAll(t, m, cmd)
	if strings.Join(mon.signals, ",") != "cancel 101" || !strings.Contains(m.message, "Asked pid 101 to cancel") {
		t.Errorf("signals=%v message=%q", mon.signals, m.message)
	}
	m, _ = update(t, m, char('K'))
	if b := box(m); !strings.Contains(b, "End session 101? Its transaction rolls back") {
		t.Fatalf("K asks:\n%s", b)
	}
	m, cmd = update(t, m, char('y'))
	m = runAll(t, m, cmd)
	if mon.signals[1] != "terminate 101" || !strings.Contains(m.message, "Ended session 101") {
		t.Errorf("signals=%v message=%q", mon.signals, m.message)
	}

	m, cmd = update(t, m, esc)
	_ = runAll(t, m, cmd)
	if m.act.open || !mon.closed {
		t.Error("esc closes the window and its session")
	}
	if _, cmd := update(t, m, activityTickMsg{gen: m.act.gen - 1}); cmd != nil {
		t.Error("a tick from an earlier opening does nothing")
	}

	t.Run("nothing running says so", func(t *testing.T) {
		m, _ := switchModel(t, &fakeSwitcher{monitor: &fakeMonitor{}})
		m, cmd := ex(t, m, "activity")
		m = runAll(t, m, cmd)
		if b := box(m); !strings.Contains(b, "No other session is running a query") {
			t.Errorf("box:\n%s", b)
		}
	})
	t.Run("no second session", func(t *testing.T) {
		m, _ := switchModel(t, &fakeSwitcher{})
		m, cmd := ex(t, m, "activity")
		m = runAll(t, m, cmd)
		if !strings.Contains(box(m), "No second session") {
			t.Errorf("box:\n%s", box(m))
		}
	})
}

func TestCellEdit(t *testing.T) {
	ctrl := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }
	f := &fakeDB{result: db.Result{Columns: []string{"id", "status", "n"}, Types: []string{"int4", "text", "int4"},
		Sources: []db.Source{{Table: 100, Column: 1}, {Table: 100, Column: 2}, {}},
		Rows:    [][][]byte{{[]byte("7"), []byte("paid"), []byte("1")}}}}
	m := withSQL(f, "select id, status, 1 as n from orders")
	m, cmd := update(t, m, ctrlR)
	m, _ = update(t, m, done(t, cmd))
	m, _ = update(t, m, ctrlJ, char('l')) // onto status

	m, cmd = update(t, m, char('c'))
	m = apply(t, m, cmd)
	if m.cedit == nil {
		t.Fatalf("e opens the edit window: %q", m.message)
	}
	box, _, _ := m.cellEditBox()
	if b := ansi.Strip(box); !strings.Contains(b, "Edit cell") || !strings.Contains(b, "public.orders.status · id 7") || !strings.Contains(b, "paid") {
		t.Errorf("window:\n%s", b)
	}
	for range 4 {
		m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	m = typeKeys(t, m, "refunded")
	m, _ = update(t, m, enter)
	if m.cedit != nil || m.tab().name != "edits" || m.focus != paneEditor {
		t.Fatalf("enter writes to the edits tab: tab=%q", m.tab().name)
	}
	want := edit.ExpectOneRow + "\nUPDATE ONLY public.orders\n   SET status = 'refunded'\n WHERE id = '7'\n   AND status::text IS NOT DISTINCT FROM 'paid';"
	if m.tab().ed.Value() != want {
		t.Errorf("edits tab:\n%s", m.tab().ed.Value())
	}
	if sql, _ := m.target(); sql != want {
		t.Errorf("the cursor is on the UPDATE, so enter runs it: %q", sql)
	}
	if !strings.Contains(m.message, ":rw") || !strings.Contains(m.message, ":commit") {
		t.Errorf("message = %q", m.message)
	}
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "UPDATE ONLY public.orders") || !strings.Contains(v, " WHERE id = '7'") {
		t.Errorf("the new tab is not scrolled sideways:\n%s", v)
	}

	t.Run("a second edit goes below the first", func(t *testing.T) {
		m, _ := update(t, m, char('g'), char('t')) // back to the query tab
		m, _ = update(t, m, ctrlJ, char('0'), char('l'))
		m, cmd := update(t, m, char('c'))
		m = apply(t, m, cmd)
		m, _ = update(t, m, ctrl('n'), enter)
		v := m.tab().ed.Value()
		if strings.Count(v, "UPDATE ONLY") != 2 || !strings.Contains(v, "SET status = NULL") {
			t.Errorf("edits tab:\n%s", v)
		}
		if sql, _ := m.target(); !strings.Contains(sql, "SET status = NULL") {
			t.Errorf("the cursor is on the newest: %q", sql)
		}
	})
	t.Run("not editable says why", func(t *testing.T) {
		m, _ := update(t, m, char('g'), char('t'))
		m, _ = update(t, m, ctrlJ, char('$'))
		m, cmd := update(t, m, char('c'))
		m = apply(t, m, cmd)
		if m.cedit != nil || !strings.Contains(m.message, "Not editable: n is computed") {
			t.Errorf("message = %q", m.message)
		}
	})
	t.Run("unchanged writes nothing", func(t *testing.T) {
		m, _ := update(t, m, char('g'), char('t'))
		m, _ = update(t, m, ctrlJ, char('0'), char('l'))
		m, cmd := update(t, m, char('c'))
		m = apply(t, m, cmd)
		m, _ = update(t, m, enter)
		if !strings.Contains(m.message, "Unchanged") {
			t.Errorf("message = %q", m.message)
		}
	})
	t.Run("a run that changes other than one row is flagged", func(t *testing.T) {
		f.result = db.Result{Tag: "UPDATE 0"}
		m, cmd := update(t, m, ctrlR)
		m, _ = update(t, m, done(t, cmd))
		if !strings.Contains(m.message, "UPDATE 0: the row changed or went away") {
			t.Errorf("message = %q", m.message)
		}
		f.result = db.Result{Tag: "UPDATE 3"}
		m, cmd = update(t, m, ctrlR)
		m, _ = update(t, m, done(t, cmd))
		if !strings.Contains(m.message, "UPDATE 3: an edit should change 1 row") {
			t.Errorf("message = %q", m.message)
		}
	})
}

func TestJSONEdit(t *testing.T) {
	ctrl := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }
	f := &fakeDB{result: db.Result{Columns: []string{"id", "meta"}, Types: []string{"int4", "jsonb"},
		Sources: []db.Source{{Table: 100, Column: 1}, {Table: 100, Column: 3}},
		Rows:    [][][]byte{{[]byte("7"), []byte(`{"channel": "web", "tags": ["a", "b"]}`)}}}}
	m := withSQL(f, "select id, meta from orders")
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	m, cmd := update(t, m, ctrlR)
	m, _ = update(t, m, done(t, cmd))
	m, _ = update(t, m, ctrlJ, char('l'))

	open := func(t *testing.T, m Model) Model {
		t.Helper()
		m, cmd := update(t, m, char('c'))
		m = apply(t, m, cmd)
		if m.jpick == nil {
			t.Fatalf("c on a jsonb cell opens the key picker: %q", m.message)
		}
		return m
	}
	m = open(t, m)
	p := m.jpick.pick
	box := ansi.Strip(m.st.pickerView(p, m.width, m.height))
	for _, want := range []string{"Edit jsonb · public.orders.meta · id 7", "(whole value)", "channel", `"web"`, "tags[1]", "ctrl+x remove"} {
		if !strings.Contains(box, want) {
			t.Errorf("picker lacks %q:\n%s", want, box)
		}
	}

	m = typeKeys(t, m, "channel")
	m, _ = update(t, m, enter)
	if m.cedit == nil || m.cedit.input.Value() != `"web"` || !strings.Contains(m.cedit.label, "· channel") {
		t.Fatalf("enter edits that key: %+v", m.cedit)
	}
	m, _ = update(t, m, ctrl('u')) // clear the line
	m = typeKeys(t, m, "app")
	m, _ = update(t, m, enter)
	if v := m.tab().ed.Value(); !strings.Contains(v, `SET meta = jsonb_set(meta, ARRAY['channel'], '"app"'::jsonb)`) ||
		!strings.Contains(v, `meta #> ARRAY['channel'] IS NOT DISTINCT FROM '"web"'::jsonb;`) {
		t.Errorf("edits tab:\n%s", v)
	}

	t.Run("ctrl+x removes a key", func(t *testing.T) {
		m, _ := update(t, m, char('g'), char('t'))
		m, _ = update(t, m, ctrlJ, char('l'))
		m = open(t, m)
		m = typeKeys(t, m, "tags[0]")
		m, _ = update(t, m, ctrl('x'))
		if v := m.tab().ed.Value(); !strings.Contains(v, "SET meta = meta #- ARRAY['tags', '0']") {
			t.Errorf("edits tab:\n%s", v)
		}
	})
	t.Run("the whole value is still one choice", func(t *testing.T) {
		m, _ := update(t, m, char('g'), char('t'))
		m, _ = update(t, m, ctrlJ, char('l'))
		m = open(t, m)
		m, _ = update(t, m, enter) // (whole value) is first
		if m.cedit == nil || m.cedit.path != nil || !strings.Contains(m.cedit.input.Value(), `"channel"`) {
			t.Errorf("whole value: %+v", m.cedit)
		}
	})
	t.Run("esc cancels", func(t *testing.T) {
		m, _ := update(t, m, char('g'), char('t'))
		m, _ = update(t, m, ctrlJ, char('l'))
		m = open(t, m)
		m, _ = update(t, m, esc)
		if m.jpick != nil {
			t.Error("closed")
		}
	})
	t.Run("an empty object can get its first key", func(t *testing.T) {
		f := &fakeDB{result: db.Result{Columns: []string{"id", "meta"}, Types: []string{"int4", "jsonb"},
			Sources: []db.Source{{Table: 100, Column: 1}, {Table: 100, Column: 3}},
			Rows:    [][][]byte{{[]byte("7"), []byte(`{}`)}}}}
		m := withSQL(f, "select id, meta from orders")
		m, cmd := update(t, m, ctrlR)
		m, _ = update(t, m, done(t, cmd))
		m, _ = update(t, m, ctrlJ, char('l'))
		m = open(t, m)
		if box := ansi.Strip(m.st.pickerView(m.jpick.pick, m.width, m.height)); !strings.Contains(box, "(new key)") {
			t.Errorf("picker:\n%s", box)
		}
	})
	t.Run("(new key) adds one", func(t *testing.T) {
		m, _ := update(t, m, char('g'), char('t'))
		m, _ = update(t, m, ctrlJ, char('l'))
		m = open(t, m)
		m = typeKeys(t, m, "new key")
		m, _ = update(t, m, enter)
		if m.cedit == nil || !m.cedit.naming {
			t.Fatalf("(new key) asks for its name: %+v", m.cedit)
		}
		m = typeKeys(t, m, "channel")
		m, _ = update(t, m, enter)
		if m.cedit == nil || !strings.Contains(m.message, "channel exists") {
			t.Fatalf("an existing key is refused and the box stays: %q", m.message)
		}
		m, _ = update(t, m, ctrl('u'))
		m = typeKeys(t, m, "hubUrl")
		m, _ = update(t, m, enter)
		if m.cedit == nil || m.cedit.naming || !strings.Contains(m.cedit.label, "· hubUrl") {
			t.Fatalf("then asks for the value: %+v", m.cedit)
		}
		m = typeKeys(t, m, "https://crm.example")
		m, _ = update(t, m, enter)
		if v := m.tab().ed.Value(); !strings.Contains(v, `SET meta = jsonb_set(meta, ARRAY['hubUrl'], '"https://crm.example"'::jsonb, true)`) ||
			!strings.Contains(v, `meta #> ARRAY['hubUrl'] IS NULL;`) {
			t.Errorf("edits tab:\n%s", v)
		}
	})
}

func TestCopyIn(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("in.csv", []byte("id,name\n1,a\n2,b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fakeDB{}
	m := withSQL(f, `\copy t from 'in.csv' csv header`)
	m, cmd := ex(t, m, "rw")
	m = apply(t, m, cmd)

	m, cmd = update(t, m, ctrlR)
	if !m.running {
		t.Fatal("it runs like a query: ctrl+c cancels it")
	}
	m, cmd = update(t, m, done(t, cmd))
	_ = cmd
	if f.query != "COPY t FROM STDIN csv header" {
		t.Errorf("sql = %q", f.query)
	}
	if strings.Join(f.log, ",") != "SetWrite(true),Begin,CopyFrom" {
		t.Errorf("in WRITE the transaction opens first: %v", f.log)
	}
	if m.tx != db.TxOpen || !strings.Contains(m.message, "COPY 3 · loaded "+filepath.Join(dir, "in.csv")) || !strings.Contains(m.message, ":rollback undoes it") {
		t.Errorf("tx=%v message=%q", m.tx, m.message)
	}

	t.Run("a missing file is refused before anything is sent", func(t *testing.T) {
		f := &fakeDB{}
		m := withSQL(f, `\copy t from 'nope.csv' csv`)
		m, cmd := update(t, m, ctrlR)
		if cmd != nil || m.running || len(f.log) != 0 || !strings.Contains(m.message, "Not loaded") {
			t.Errorf("log=%v message=%q", f.log, m.message)
		}
	})
}

func TestConnectionGroups(t *testing.T) {
	store := &fakeConnStore{conns: []ConnectionInfo{
		{Name: "local", URL: "postgres://me@h/db"},
		{Name: "prod-eu", URL: "postgres://app@eu/app", Group: "production"},
		{Name: "staging", URL: "postgres://app@st/app", Group: "work"},
		{Name: "prod-us", URL: "postgres://app@us/app", Group: "production"},
	}}
	m, _ := switchModel(t, &fakeSwitcher{})
	m.connStore, m.conns = store, store.conns
	m = openWindow(t, m)
	var order []string
	for _, it := range m.win.pick.items {
		order = append(order, it.group+"/"+it.label)
	}
	if strings.Join(order, " ") != "/local production/prod-eu production/prod-us work/staging" {
		t.Errorf("ungrouped first, then groups, names in order: %v", order)
	}
	if b := boxText(m); !strings.Contains(b, "── production") || !strings.Contains(b, "── work") {
		t.Errorf("headings:\n%s", b)
	}

	t.Run("the form sets the group", func(t *testing.T) {
		ctrl := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }
		m, _ := update(t, m, ctrl('e')) // local
		for m.win.form.current().field != fGroup {
			m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
		}
		m = typeKeys(t, m, "dev")
		m, cmd := update(t, m, ctrl('s'))
		_ = apply(t, m, cmd)
		for _, c := range store.conns {
			if c.Name == "local" && c.Group != "dev" {
				t.Errorf("saved %+v", c)
			}
		}
	})
}

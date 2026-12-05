package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/editor"
)

type fakeDB struct {
	result   db.Result
	queryErr error
	query    string
	batch    string
	calls    int
}

func (f *fakeDB) Query(_ context.Context, sql string) (db.Result, error) {
	f.calls++
	f.query = sql
	return f.result, f.queryErr
}

func (f *fakeDB) Batch(_ context.Context, sql string) (db.Result, error) {
	f.calls++
	f.batch = sql
	return f.result, f.queryErr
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
	m := New(f, "u@h:5432/app")
	m, _ = updateNoT(m, tea.WindowSizeMsg{Width: 80, Height: 30})
	m.ed.SetValue(sql)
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
			if m.ed.Value() != "SELECT 1" {
				t.Errorf("run key changed the editor to %q", m.ed.Value())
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

		m, _ = update(t, m, queryDoneMsg{result: res})
		if m.running || m.result.Tag != "SELECT 1" || m.err != nil {
			t.Errorf("running=%v result=%+v err=%v", m.running, m.result, m.err)
		}
	})

	t.Run("error replaces the old result and the next run works", func(t *testing.T) {
		m := withSQL(&fakeDB{}, "SELECT 1")
		m.result = db.Result{Tag: "SELECT 1"}
		m.running = true

		m, _ = update(t, m, queryDoneMsg{err: &pgconn.PgError{Code: "42P01"}})
		if m.running || m.err == nil || m.result.Tag != "" {
			t.Fatalf("running=%v err=%v result=%+v", m.running, m.err, m.result)
		}
		if _, cmd := update(t, m, ctrlEnter); cmd == nil {
			t.Fatal("want the session usable after an error")
		}
	})

	t.Run("read-only refusal says so", func(t *testing.T) {
		m, _ := update(t, withSQL(&fakeDB{}, ""), queryDoneMsg{err: &pgconn.PgError{Code: "25006"}})
		if !strings.Contains(m.message, "read-only") {
			t.Errorf("message = %q", m.message)
		}
	})
}

func TestEditorKeysOnlyEdit(t *testing.T) {
	m := withSQL(&fakeDB{}, "")
	m = typeKeys(t, m, "iq select 1")
	m, cmd := update(t, m, enter)
	if m.running || m.ed.Value() != "q select 1\n" {
		t.Fatalf("running=%v value=%q", m.running, m.ed.Value())
	}
	if cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatal("must not quit")
		}
	}
}

func TestPaste(t *testing.T) {
	m, _ := update(t, withSQL(&fakeDB{}, ""), tea.PasteMsg{Content: "select 1;\nselect 2;"})
	if m.ed.Value() != "select 1;\nselect 2;" {
		t.Errorf("value = %q", m.ed.Value())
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
	rows := make([][][]byte, 100)
	for i := range rows {
		rows[i] = [][]byte{[]byte("v")}
	}
	m := withSQL(&fakeDB{}, "select 1")
	m, _ = update(t, m, queryDoneMsg{result: db.Result{Columns: []string{"c"}, Rows: rows}})

	m, _ = update(t, m, ctrlJ)
	if m.focus != paneOutput {
		t.Fatal("ctrl+j must focus the output")
	}
	m, _ = update(t, m, char('j'), char('j'))
	if m.outTop != 2 {
		t.Errorf("outTop = %d after jj, want 2", m.outTop)
	}
	m, _ = update(t, m, char('G'))
	_, out := m.split()
	if want := 100 - visibleRows(out); m.outTop != want {
		t.Errorf("outTop = %d after G, want %d", m.outTop, want)
	}
	m, _ = update(t, m, char('g'), char('g'))
	if m.outTop != 0 {
		t.Errorf("outTop = %d after gg, want 0", m.outTop)
	}
	m, _ = update(t, m, char('k'))
	if m.outTop != 0 {
		t.Errorf("scrolling above the top must clamp, got %d", m.outTop)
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
	if m.ed.Value() != "select 1" {
		t.Error("keys in the output must not edit the SQL")
	}
	m, _ = update(t, m, ctrlK)
	if m.focus != paneEditor {
		t.Error("ctrl+k must focus the editor")
	}
}

func TestWindowSize(t *testing.T) {
	m, _ := update(t, New(&fakeDB{}, "x"), tea.WindowSizeMsg{Width: 100, Height: 43})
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
	if m.ed.Mode() != editor.Insert {
		t.Fatal("setup: want insert mode")
	}
}

func TestCursorShape(t *testing.T) {
	m := withSQL(&fakeDB{}, "abc")
	if c := m.View().Cursor; c == nil || c.Shape != tea.CursorBlock || c.Y != 1 {
		t.Fatalf("normal mode: want a block cursor on screen row 1, got %+v", c)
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
		m    Model
		want string
	}{
		{"server error shows SQLSTATE", Model{err: &pgconn.PgError{Severity: "ERROR", Code: "42P01", Message: "relation \"x\" does not exist"}}, `ERROR 42P01 relation "x" does not exist`},
		{"other error", Model{err: errors.New("conn closed")}, "conn closed"},
		{"no rows shows the command tag", Model{result: db.Result{Tag: "SET"}}, "SET"},
		{"running", Model{running: true}, "running"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.m.output(80, 10); !strings.Contains(got, tt.want) {
				t.Errorf("output %q does not contain %q", got, tt.want)
			}
		})
	}
}

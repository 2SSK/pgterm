package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/2SSK/pgterm/internal/db"
	"github.com/jackc/pgx/v5/pgconn"
)

type fakeDB struct {
	result   db.Result
	queryErr error
	query    string
	calls    int
}

func (f *fakeDB) Query(_ context.Context, sql string) (db.Result, error) {
	f.calls++
	f.query = sql
	return f.result, f.queryErr
}

var (
	ctrlEnter = tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl}
	ctrlR     = tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}
	ctrlC     = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
)

func update(t *testing.T, m Model, msg tea.Msg) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(msg)
	got, ok := next.(Model)
	if !ok {
		t.Fatalf("Update returned %T, want Model", next)
	}
	return got, cmd
}

func withSQL(f *fakeDB, sql string) Model {
	m := New(f)
	m.input.SetValue(sql)
	return m
}

func TestRunKeys(t *testing.T) {
	for name, key := range map[string]tea.KeyPressMsg{"ctrl+enter": ctrlEnter, "ctrl+r": ctrlR} {
		t.Run(name, func(t *testing.T) {
			f := &fakeDB{result: db.Result{Tag: "SELECT 0"}}
			m, cmd := update(t, withSQL(f, "SELECT 1"), key)

			if cmd == nil {
				t.Fatal("want a command that runs the query")
			}
			if !m.running {
				t.Fatal("want running=true")
			}
			if f.calls != 0 {
				t.Fatal("query must run inside the command, not in Update")
			}

			msg := cmd()
			if f.query != "SELECT 1" {
				t.Errorf("query = %q, want SELECT 1", f.query)
			}
			if _, ok := msg.(queryDoneMsg); !ok {
				t.Errorf("command returned %T, want queryDoneMsg", msg)
			}
			if m.input.Value() != "SELECT 1" {
				t.Errorf("run key changed the editor to %q", m.input.Value())
			}
		})
	}
}

func TestRunIgnored(t *testing.T) {
	t.Run("while running", func(t *testing.T) {
		m := withSQL(&fakeDB{}, "SELECT 1")
		m.running = true
		if _, cmd := update(t, m, ctrlEnter); cmd != nil {
			t.Fatal("want no command while a query runs")
		}
	})
	t.Run("empty editor", func(t *testing.T) {
		m, cmd := update(t, withSQL(&fakeDB{}, "  \n "), ctrlEnter)
		if cmd != nil || m.running {
			t.Fatal("want nothing to run for blank SQL")
		}
	})
}

func TestQueryDone(t *testing.T) {
	t.Run("rows are stored", func(t *testing.T) {
		m := New(&fakeDB{})
		m.running = true
		res := db.Result{Columns: []string{"n"}, Rows: [][][]byte{{[]byte("1")}}, Tag: "SELECT 1"}

		m, _ = update(t, m, queryDoneMsg{result: res})
		if m.running {
			t.Error("want running=false")
		}
		if m.result.Tag != "SELECT 1" || m.err != nil {
			t.Errorf("got result %+v err %v", m.result, m.err)
		}
	})

	t.Run("error replaces the old result and the next run works", func(t *testing.T) {
		m := withSQL(&fakeDB{}, "SELECT 1")
		m.result = db.Result{Tag: "SELECT 1"}
		m.running = true

		m, _ = update(t, m, queryDoneMsg{err: &pgconn.PgError{Code: "42P01", Message: "relation \"x\" does not exist"}})
		if m.running || m.err == nil || m.result.Tag != "" {
			t.Fatalf("got running=%v err=%v result=%+v", m.running, m.err, m.result)
		}
		if _, cmd := update(t, m, ctrlEnter); cmd == nil {
			t.Fatal("want the session usable after an error")
		}
	})
}

func TestKeysThatOnlyType(t *testing.T) {
	for _, key := range []tea.KeyPressMsg{
		{Code: 'q', Text: "q"},
		{Code: tea.KeyEnter},
	} {
		t.Run(key.String(), func(t *testing.T) {
			m, cmd := update(t, New(&fakeDB{}), key)
			if m.running {
				t.Fatal("must not run")
			}
			if cmd != nil {
				if _, quit := cmd().(tea.QuitMsg); quit {
					t.Fatal("must not quit")
				}
			}
		})
	}
}

func TestCtrlCQuits(t *testing.T) {
	_, cmd := update(t, New(&fakeDB{}), ctrlC)
	if cmd == nil {
		t.Fatal("want tea.Quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("want tea.Quit")
	}
}

func TestWindowSize(t *testing.T) {
	m, _ := update(t, New(&fakeDB{}), tea.WindowSizeMsg{Width: 100, Height: 41})
	if m.width != 100 || m.height != 41 {
		t.Fatalf("size = %dx%d, want 100x41", m.width, m.height)
	}
	editor, output := m.split()
	if editor+output != 40 {
		t.Errorf("editor %d + output %d, want 40 (one line for the hint)", editor, output)
	}
	if editor != 28 {
		t.Errorf("editor = %d rows, want 28 (70%% of 40)", editor)
	}
}

func TestRunKeyHint(t *testing.T) {
	m := New(&fakeDB{})
	if !strings.Contains(m.hint(), "ctrl+r") {
		t.Errorf("before the terminal reports support, hint = %q, want ctrl+r", m.hint())
	}
	m, _ = update(t, m, tea.KeyboardEnhancementsMsg{Flags: 1})
	if !strings.Contains(m.hint(), "ctrl+enter") {
		t.Errorf("with key disambiguation, hint = %q, want ctrl+enter", m.hint())
	}
}

func TestOutputText(t *testing.T) {
	tests := []struct {
		name string
		m    Model
		want []string
	}{
		{
			name: "server error shows SQLSTATE",
			m:    Model{err: &pgconn.PgError{Severity: "ERROR", Code: "42P01", Message: "relation \"x\" does not exist"}},
			want: []string{"ERROR", "42P01", `relation "x" does not exist`},
		},
		{
			name: "other error",
			m:    Model{err: errors.New("conn closed")},
			want: []string{"conn closed"},
		},
		{
			name: "no rows shows the command tag",
			m:    Model{result: db.Result{Tag: "SET"}},
			want: []string{"SET"},
		},
		{
			name: "running",
			m:    Model{running: true},
			want: []string{"running"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.m.output(80, 10)
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("output %q does not contain %q", got, w)
				}
			}
		})
	}
}

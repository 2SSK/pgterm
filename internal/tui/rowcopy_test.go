package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/2SSK/pgterm/internal/db"
)

// clipboard is the text a command sends to the terminal clipboard.
func clipboard(t *testing.T, cmd tea.Cmd) string {
	t.Helper()
	if cmd == nil {
		t.Fatal("nothing was sent to the clipboard")
	}
	return fmt.Sprint(cmd())
}

// TestCopyRow: Y asks for a format, then copies the whole row the cursor is
// on: CSV with its header, or one JSON object.
func TestCopyRow(t *testing.T) {
	m := withSQL(&fakeDB{}, "select 1")
	res := db.Result{
		Columns: []string{"id", "name", "meta"}, Types: []string{"int4", "text", "jsonb"},
		Rows: [][][]byte{{[]byte("1"), []byte("Ana"), nil}, {[]byte("2"), []byte("Bo, Jr"), []byte(`{"vip":true}`)}},
	}
	m, _ = update(t, m, queryDoneMsg{tab: m.tab().id, result: res}, ctrlJ, char('j'))

	m, cmd := update(t, m, char('Y'))
	if cmd != nil || !strings.Contains(m.message, "c CSV") || !strings.Contains(m.message, "j JSON") {
		t.Fatalf("Y asks for the format: %q", m.message)
	}
	m, cmd = update(t, m, char('c'))
	if got := clipboard(t, cmd); got != "id,name,meta\n2,\"Bo, Jr\",\"{\"\"vip\"\":true}\"\n" {
		t.Errorf("CSV row = %q", got)
	}
	if !strings.Contains(m.message, "row 2 as CSV") {
		t.Errorf("message %q", m.message)
	}
	if m.focus != paneOutput || m.tab().grid.row != 1 {
		t.Error("the c answered the question; it did not move the cursor")
	}

	m, _ = update(t, m, char('k'), char('Y'))
	m, cmd = update(t, m, char('j'))
	if got := clipboard(t, cmd); got != "{\n  \"id\": 1,\n  \"name\": \"Ana\",\n  \"meta\": null\n}\n" {
		t.Errorf("JSON row = %q", got)
	}
	if m.tab().grid.row != 0 {
		t.Error("the j answered the question; it did not move down")
	}

	m, _ = update(t, m, char('Y'))
	m, cmd = update(t, m, esc)
	if cmd != nil || m.focus != paneOutput {
		t.Error("esc cancels the copy and stays in the results")
	}
}

// TestCopyActivityRow: Y in live queries copies the process's row; the ●
// marking this pgterm is not part of the pid.
func TestCopyActivityRow(t *testing.T) {
	mon := &fakeMonitor{list: []db.Backend{
		{PID: 4242, Type: "client backend", User: "me", Database: "shop", State: "active", Query: "select pg_sleep(60)",
			QueryAge: 12 * time.Second, XactAge: 12 * time.Second, Age: time.Minute},
	}}
	m, _ := switchModel(t, &fakeSwitcher{monitor: mon})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 200, Height: 40})
	m, cmd := update(t, m, char(' '), char('a'))
	m = runAll(t, m, cmd)

	m, _ = update(t, m, char('Y'))
	m, cmd = update(t, m, char('j'))
	got := clipboard(t, cmd)
	for _, want := range []string{`"pid": "4242"`, `"query": "select pg_sleep(60)"`, `"state": "active"`} {
		if !strings.Contains(got, want) {
			t.Errorf("JSON lacks %s:\n%s", want, got)
		}
	}
	if !m.act.open {
		t.Error("the copy keeps the window open")
	}
}

// TestCopyResult: :copy sends the whole result shown to the clipboard,
// encoded as :export writes it; with no format it asks, as Y does for a row.
func TestCopyResult(t *testing.T) {
	f := &fakeDB{result: db.Result{Columns: []string{"id", "name"}, Types: []string{"int8", "text"},
		Rows: [][][]byte{{[]byte("1"), []byte("a")}, {[]byte("2"), nil}}}}
	m := withSQL(f, "select id, name from t")
	m, cmd := update(t, m, ctrlR)
	m, _ = update(t, m, done(t, cmd))

	for _, c := range []struct{ line, want string }{
		{"copy csv", "id,name\n1,a\n2,\n"},
		{"copy json", "\"id\": 1,"},
		{"copy md", "| id | name |"},
	} {
		m, cmd := ex(t, m, c.line)
		if got := clipboard(t, cmd); !strings.Contains(got, c.want) {
			t.Errorf(":%s copied %q, want %q", c.line, got, c.want)
		}
		if !strings.Contains(m.message, "2 rows") {
			t.Errorf(":%s message = %q", c.line, m.message)
		}
	}

	t.Run("no format asks", func(t *testing.T) {
		for key, want := range map[rune]string{'c': "id,name\n", 'j': "\"name\": null", 'm': "| id | name |"} {
			m, cmd := ex(t, m, "copy")
			if cmd != nil || !strings.Contains(m.message, "c CSV · j JSON · m Markdown") {
				t.Fatalf("asks: %q", m.message)
			}
			m, cmd = update(t, m, char(key))
			if got := clipboard(t, cmd); !strings.Contains(got, want) {
				t.Errorf("%c copied %q, want %q", key, got, want)
			}
		}
		m, _ := ex(t, m, "copy")
		m, cmd := update(t, m, char('x'))
		if cmd != nil || m.message != "" {
			t.Errorf("another key cancels: %q", m.message)
		}
	})

	m, cmd = ex(t, m, "copy xlsx")
	if cmd != nil || !strings.Contains(m.message, "csv, json or md") {
		t.Errorf("unknown format: %q", m.message)
	}

	t.Run("a cut result says so", func(t *testing.T) {
		m := m
		m.tab().result.More = true
		m, _ = ex(t, m, "copy csv")
		if !strings.Contains(m.message, "first 2 rows") {
			t.Errorf("message = %q", m.message)
		}
	})
	t.Run("nothing to copy", func(t *testing.T) {
		m := withSQL(&fakeDB{}, "")
		m, cmd := ex(t, m, "copy")
		if cmd != nil || !strings.Contains(m.message, "Nothing to copy") {
			t.Errorf("message = %q", m.message)
		}
	})
}

package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/2SSK/pgterm/internal/db"
)

// TestActivityFitsTheWindow: every column is on screen at once, so h/l move
// between cells without scrolling; ⏎ opens a cell in full and x the whole
// process, the full query included.
func TestActivityFitsTheWindow(t *testing.T) {
	long := "select o.id, o.status, c.name from orders o join customers c on c.id = o.customer_id where o.created_at > now() - interval '7 days' and o.status in ('pending', 'paid') order by o.created_at desc limit 500"
	mon := &fakeMonitor{list: []db.Backend{
		{PID: 101, Type: "client backend", User: "app", Database: "shop", Application: "nightly-report-generator", Client: "10.0.0.7",
			State: "idle in transaction", Wait: "Client: ClientRead", Query: long, QueryAge: 200 * time.Second, XactAge: 200 * time.Second, Age: time.Hour},
	}}
	m, _ := switchModel(t, &fakeSwitcher{monitor: mon})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	m, cmd := update(t, m, char(' '), char('a'))
	m = runAll(t, m, cmd)

	b, _, _ := m.activityBox()
	plain := ansi.Strip(b)
	for _, col := range activityColumns {
		if !strings.Contains(plain, col) && !strings.Contains(plain, col[:3]) {
			t.Errorf("column %q is not on screen:\n%s", col, plain)
		}
	}
	width := ansi.StringWidth(strings.Split(b, "\n")[0])
	for i, line := range strings.Split(b, "\n") {
		if w := ansi.StringWidth(line); w > width {
			t.Errorf("line %d is %d wide, the window %d", i, w, width)
		}
	}

	// h/l move between cells; with every column on screen, nothing scrolls.
	m, _ = update(t, m, char('l'), char('l'))
	if m.act.cur.col != 2 {
		t.Fatalf("l moves right: col=%d", m.act.cur.col)
	}
	m, _ = update(t, m, char('$'))
	if m.act.cur.col != len(activityColumns)-1 || m.act.cur.left != 0 {
		t.Errorf("$ goes to the last column without scrolling: col=%d left=%d", m.act.cur.col, m.act.cur.left)
	}
	m, _ = update(t, m, char('h'))
	if m.act.cur.col != len(activityColumns)-2 {
		t.Errorf("h moves left: col=%d", m.act.cur.col)
	}

	// ⏎ opens the selected cell in full.
	m, _ = update(t, m, char('0'))
	for range activityQuery {
		m, _ = update(t, m, char('l'))
	}
	m, _ = update(t, m, enter)
	if m.act.view != viewCell {
		t.Fatal("⏎ opens the cell")
	}
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "limit 500") {
		t.Errorf("the cell window lacks the end of the query:\n%s", v)
	}
	m, cmd = update(t, m, char('y'))
	if cmd == nil || !strings.Contains(m.message, "cell") {
		t.Errorf("y copies the cell: message %q", m.message)
	}
	m, _ = update(t, m, esc)

	// x shows the whole process.
	m, _ = update(t, m, char('x'))
	if m.act.view != viewProcess {
		t.Fatal("x opens the process")
	}
	v := ansi.Strip(m.View().Content)
	for _, want := range []string{"pid 101", "nightly-report-generator", "10.0.0.7", "Client: ClientRead", "limit 500"} {
		if !strings.Contains(v, want) {
			t.Errorf("the process view lacks %q:\n%s", want, v)
		}
	}
	m, cmd = update(t, m, char('y'))
	if cmd == nil || !strings.Contains(m.message, "query") {
		t.Errorf("y in the process view copies the query: message %q", m.message)
	}
	m, _ = update(t, m, esc)
	if m.act.view != viewNone || !m.act.open {
		t.Error("esc closes the view, not the window")
	}
}

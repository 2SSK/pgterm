package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// pump runs cmd and feeds what it returns back into the model until until
// holds, as the program would. Commands from a batch run in order.
func pump(t *testing.T, m Model, cmd tea.Cmd, until func(Model) bool) Model {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var queue []tea.Cmd
	if cmd != nil {
		queue = append(queue, cmd)
	}
	for !until(m) {
		if time.Now().After(deadline) {
			t.Fatalf("never happened; output:\n%s", ansi.Strip(m.output(80, 20)))
		}
		if len(queue) == 0 {
			t.Fatalf("nothing left to run; message %q", m.message)
		}
		c := queue[0]
		queue = queue[1:]
		msg := c()
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				if c != nil {
					queue = append(queue, c)
				}
			}
			continue
		}
		if _, ok := msg.(bashTickMsg); ok {
			continue // the clock: not needed to reach an end
		}
		var next tea.Cmd
		m, next = update(t, m, msg)
		if next != nil {
			queue = append(queue, next)
		}
	}
	return m
}

func bashDone(m Model) bool { return m.bash != nil && m.bash.done }

// bashModel is a switch-capable model with a bash tab holding text.
func bashModel(t *testing.T, text string) (Model, *fakeSwitcher) {
	t.Helper()
	sw := &fakeSwitcher{}
	m, _ := switchModel(t, sw)
	m, _ = ex(t, m, "bash tenants")
	m.tab().ed.SetValue(text)
	return m, sw
}

// TestBashTab: :bash opens a tab of the bash kind with the starter, which
// names the connection; the kind survives a restart; gc comments with #.
func TestBashTab(t *testing.T) {
	m, _ := bashModel(t, "")
	if !m.tab().bash() || m.tab().name != "tenants" {
		t.Fatalf("tab %q bash=%v", m.tab().name, m.tab().bash())
	}
	m, _ = ex(t, m, "bash")
	if v := m.tab().ed.Value(); !strings.Contains(v, "psql is connected: local · me@h:5432/testdb") || !strings.Contains(v, "for db in") {
		t.Errorf("starter:\n%s", v)
	}
	if bar := ansi.Strip(m.tabBar()); !strings.Contains(bar, "$ tenants") {
		t.Errorf("tab bar: %s", bar)
	}
	ws := m.Workspace()
	if ws.Tabs[m.cur].Kind != "bash" {
		t.Errorf("workspace kind = %q", ws.Tabs[m.cur].Kind)
	}
	r := New(&fakeDB{}, Options{Workspace: ws, Switch: &fakeSwitcher{}})
	r, _ = updateNoT(r, tea.WindowSizeMsg{Width: 80, Height: 30})
	if !r.tab().bash() {
		t.Error("the kind is lost on restore")
	}
	r.tab().ed.SetValue("echo hi")
	r = typeKeys(t, r, "gcc")
	if v := r.tab().ed.Value(); v != "# echo hi" {
		t.Errorf("gcc: %q", v)
	}
}

// TestBashRun: ⏎ runs the whole tab with the session's connection; its
// lines stream into the output pane, which ends with the exit status; the
// end closes what the run was given.
func TestBashRun(t *testing.T) {
	m, sw := bashModel(t, "echo \"db=$PGDATABASE\"\nprintf 'a\\nb\\n'\necho 'psql:x:1: ERROR:  boom'\nexit 2\n")
	m, cmd := update(t, m, enter)
	m = pump(t, m, cmd, bashDone)
	out := ansi.Strip(m.output(80, 20))
	for _, want := range []string{"db=testdb", "a", "b", "boom", "READ · exit 2"} {
		if !strings.Contains(out, want) {
			t.Errorf("pane lacks %q:\n%s", want, out)
		}
	}
	if !sw.shellReadOnly || !sw.shellClosed {
		t.Errorf("read-only %v, closed %v", sw.shellReadOnly, sw.shellClosed)
	}

	t.Run("a syntax error runs nothing", func(t *testing.T) {
		m, _ := bashModel(t, "echo one\nfor x in a b; do\n")
		m, cmd := update(t, m, enter)
		msg := cmd()
		m, _ = update(t, m, msg)
		if m.bash != nil || !strings.Contains(m.message, "bash says") || !strings.Contains(m.message, "line") {
			t.Errorf("message = %q", m.message)
		}
	})
	t.Run("a selection runs alone", func(t *testing.T) {
		m, _ := bashModel(t, "echo first\necho second\n")
		m = typeKeys(t, m, "ggV")
		m, cmd := update(t, m, enter)
		m = pump(t, m, cmd, bashDone)
		if out := ansi.Strip(m.output(80, 20)); !strings.Contains(out, "first") || strings.Contains(out, "second") {
			t.Errorf("output:\n%s", out)
		}
	})
}

// TestBashOneAtATime: one run in all tabs; SQL in the run's tab waits, in
// another tab it runs; :qa does not leave while it runs.
func TestBashOneAtATime(t *testing.T) {
	m, _ := bashModel(t, "sleep 2")
	m, cmd := update(t, m, enter)
	m = pump(t, m, cmd, func(m Model) bool { return m.bashRunning() })
	m, _ = ex(t, m, "bash other")
	m.tab().ed.SetValue("echo x")
	m, cmd = update(t, m, enter)
	if cmd != nil || !strings.Contains(m.message, "bash is running in $ tenants") {
		t.Errorf("second run: %q", m.message)
	}
	m, _ = ex(t, m, "tabnew")
	m.tab().ed.SetValue("select 1")
	if m, cmd = update(t, m, ctrlR); cmd == nil || !m.running {
		t.Errorf("SQL elsewhere refused: %q", m.message)
	}
	if m, cmd = ex(t, m, "qa"); cmd != nil || !strings.Contains(m.message, "bash is running") {
		t.Errorf(":qa: %q", m.message)
	}
}

// TestBashStop: ctrl+c interrupts the run's processes, and kills them a
// second later when they ignore it, as psql in a loop does.
func TestBashStop(t *testing.T) {
	m, _ := bashModel(t, "trap '' INT\necho go\nsleep 5\necho after")
	m, cmd := update(t, m, enter)
	m = pump(t, m, cmd, func(m Model) bool { return m.bash != nil && len(m.bash.lines) > 0 })
	start := time.Now()
	m, kill := update(t, m, ctrlC)
	m = pump(t, m, tea.Batch(kill, m.bash.listen()), bashDone)
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v", d)
	}
	if out := ansi.Strip(m.output(80, 20)); !strings.Contains(out, "stopped with ctrl+c") || strings.Contains(out, "after") {
		t.Errorf("output:\n%s", out)
	}
}

// TestBashProduction: in WRITE on a production connection a run asks.
func TestBashProduction(t *testing.T) {
	m, _ := bashModel(t, "echo hi")
	m.conns = []ConnectionInfo{{Name: "local", Group: "production"}}
	m.write = true
	m, cmd := update(t, m, enter)
	if cmd != nil || !strings.Contains(m.message, "y/n") {
		t.Fatalf("asks: %q", m.message)
	}
	m, cmd = update(t, m, char('n'))
	if cmd != nil || m.bash != nil {
		t.Error("n runs nothing")
	}
	m, _ = update(t, m, enter)
	m, cmd = update(t, m, char('y'))
	m = pump(t, m, cmd, bashDone)
	if out := ansi.Strip(m.output(80, 20)); !strings.Contains(out, "hi") || !strings.Contains(out, "WRITE") {
		t.Errorf("output:\n%s", out)
	}
}

// TestBashSave: :w in a bash tab saves name.sh beside the queries; opening
// it from saved queries gives a bash tab again. A SQL tab cannot take a
// .sh name.
func TestBashSave(t *testing.T) {
	lib := fakeLib{}
	m, _ := bashModel(t, "echo hi\n")
	m.lib = lib
	m, cmd := ex(t, m, "w tenants")
	m = apply(t, m, cmd)
	if lib["tenants.sh"] != "echo hi\n" || m.tab().saved != "tenants.sh" || m.tab().name != "tenants" {
		t.Fatalf("saved %v as %q, tab %q", lib, m.tab().saved, m.tab().name)
	}
	if m.tab().dirty() {
		t.Error("saved tab is dirty")
	}
	m, _ = ex(t, m, "tabnew")
	m.openQuery("tenants.sh")
	if m.tab().saved != "tenants.sh" {
		t.Fatalf("opened the linked tab: %q", m.tab().saved)
	}
	n := New(&fakeDB{}, Options{Library: lib, Switch: &fakeSwitcher{}})
	n, _ = updateNoT(n, tea.WindowSizeMsg{Width: 80, Height: 30})
	n.openQuery("tenants.sh")
	if !n.tab().bash() || n.tab().name != "tenants" {
		t.Errorf("opened as kind bash=%v name %q", n.tab().bash(), n.tab().name)
	}

	n.openTab(n.cur+1, "")
	n.tab().ed.SetValue("select 1")
	n, cmd = ex(t, n, "w deploy.sh")
	if cmd != nil || !strings.Contains(n.message, ".sh") {
		t.Errorf("a SQL tab saved as .sh: %q", n.message)
	}
}

// TestBashNoSwitch: the session stays put while a run uses it.
func TestBashNoSwitch(t *testing.T) {
	m, sw := bashModel(t, "sleep 2")
	m, cmd := update(t, m, enter)
	m = pump(t, m, cmd, func(m Model) bool { return m.bashRunning() })
	asked := len(sw.asked)
	m.tab().ed.SetValue(`\c other`)
	m, _ = ex(t, m, "tabnew")
	m.tab().ed.SetValue(`\c other`)
	m, _ = update(t, m, ctrlR)
	if len(sw.asked) != asked || !strings.Contains(m.message, "Stop the bash run first") {
		t.Errorf("switched: %v %q", sw.asked, m.message)
	}
}

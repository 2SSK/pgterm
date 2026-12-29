package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// pump runs cmd and feeds what it returns back into the model until until
// holds, as the program would.
func pump(t *testing.T, m Model, cmd tea.Cmd, until func(Model) bool) Model {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !until(m) {
		if time.Now().After(deadline) {
			t.Fatalf("never happened; output:\n%s", ansi.Strip(m.output(80, 20)))
		}
		if cmd == nil {
			t.Fatalf("nothing left to run; message %q", m.message)
		}
		msg := cmd()
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				if c != nil {
					m, cmd = update(t, m, c())
				}
			}
			continue
		}
		m, cmd = update(t, m, msg)
	}
	return m
}

func scriptDone(m Model) bool { return m.script != nil && m.script.done }

func scriptModel(t *testing.T) (Model, *fakeSwitcher) {
	t.Helper()
	sw := &fakeSwitcher{}
	m, _ := switchModel(t, sw)
	m.scripts = t.TempDir()
	return m, sw
}

// TestScriptOutput: :sh command runs in the output pane, not full screen:
// its lines stream in under a title that ends with the exit status, and
// its end closes what the shell was given.
func TestScriptOutput(t *testing.T) {
	m, sw := scriptModel(t)
	m, cmd := ex(t, m, `sh printf 'alpha\nbeta\n'; echo "db=$PGDATABASE"; exit 2`)
	m = pump(t, m, cmd, scriptDone)
	out := ansi.Strip(m.output(80, 20))
	for _, want := range []string{"alpha", "beta", "db=testdb", "exit 2"} {
		if !strings.Contains(out, want) {
			t.Errorf("pane lacks %q:\n%s", want, out)
		}
	}
	if !sw.shellClosed {
		t.Error("the shell's environment was not closed")
	}
	if !sw.shellReadOnly {
		t.Error("a READ session runs it read-only")
	}

	t.Run("a query in another tab still runs", func(t *testing.T) {
		m, _ := scriptModel(t)
		m, cmd := ex(t, m, `sh sleep 1`)
		m = pump(t, m, cmd, func(m Model) bool { return m.script != nil && m.script.run != nil })
		m, _ = ex(t, m, "tabnew")
		m.tab().ed.SetValue("select 1")
		m, cmd = update(t, m, ctrlR)
		if cmd == nil || !m.running {
			t.Errorf("query refused: %q", m.message)
		}
	})
}

// TestScriptSummary: rows the script writes to $PGTERM_RESULT become the
// tab's result sheet; tab switches between output and summary.
func TestScriptSummary(t *testing.T) {
	m, _ := scriptModel(t)
	m, cmd := ex(t, m, `sh printf 'database\tstatus\trows\nalpha\tOK\t1\nbeta\tERROR\t\n' >> "$PGTERM_RESULT"; echo '── alpha OK'; echo '── beta ERROR'`)
	m = pump(t, m, cmd, scriptDone)
	res := m.tab().result
	if strings.Join(res.Columns, ",") != "database,status,rows" || len(res.Rows) != 2 || string(res.Rows[1][1]) != "ERROR" {
		t.Fatalf("summary = %v %q", res.Columns, res.Rows)
	}
	if res.Rows[1][2] != nil {
		t.Error("an empty field is NULL")
	}
	if title := ansi.Strip(m.output(80, 20)); !strings.Contains(title, "1 OK") || !strings.Contains(title, "1 ERROR") {
		t.Errorf("title counts:\n%s", title)
	}
	m, _ = update(t, m, ctrlJ, tea.KeyPressMsg{Code: tea.KeyTab})
	if !m.script.summary || !strings.Contains(ansi.Strip(m.output(80, 20)), "database") {
		t.Fatal("tab shows the summary sheet")
	}
	m, _ = update(t, m, char('j'), char('o'))
	if m.script.summary || m.script.top != 1 {
		t.Errorf("o jumps to beta's lines: summary=%v top=%d", m.script.summary, m.script.top)
	}
}

// TestScriptPrompt: an unfinished last line is shown as a prompt; i types
// the answer, ⏎ sends it.
func TestScriptPrompt(t *testing.T) {
	m, _ := scriptModel(t)
	m, cmd := ex(t, m, `sh printf 'Type yes to go on: '; read -r a; echo "answer=$a"`)
	m = pump(t, m, cmd, func(m Model) bool { return m.script != nil && m.script.partial != "" })
	if !strings.Contains(m.hint(), "i answers") {
		t.Errorf("hint = %q", m.hint())
	}
	m, _ = update(t, m, ctrlJ, char('i'))
	m = typeKeys(t, m, "yes")
	m, _ = update(t, m, enter)
	m = pump(t, m, m.script.listen(), scriptDone)
	if out := ansi.Strip(m.output(80, 20)); !strings.Contains(out, "answer=yes") {
		t.Errorf("output:\n%s", out)
	}
}

// TestScriptStop: ctrl+c interrupts the script's process group; :qa does
// not leave while a script runs, :qa! stops it.
func TestScriptStop(t *testing.T) {
	m, _ := scriptModel(t)
	m, cmd := ex(t, m, `sh trap 'echo stopped; exit 130' INT; echo go; sleep 5 & wait`)
	m = pump(t, m, cmd, func(m Model) bool { return m.script != nil && len(m.script.lines) > 0 })
	m, quit := ex(t, m, "qa")
	if quit != nil || !strings.Contains(m.message, "script is running") {
		t.Errorf(":qa while running: %q", m.message)
	}
	m, _ = update(t, m, ctrlC)
	m = pump(t, m, m.script.listen(), scriptDone)
	if out := ansi.Strip(m.output(80, 20)); !strings.Contains(out, "stopped") || !strings.Contains(out, "exit 130") {
		t.Errorf("output:\n%s", out)
	}
}

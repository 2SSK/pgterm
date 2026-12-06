// Package runbook runs a multi-step change from a .sql file: named steps,
// one transaction, a savepoint per step so the last step can be undone, a
// commit only when every step is done, and a log of what ran.
//
// It composes only transaction control (BEGIN, SAVEPOINT, ROLLBACK TO,
// COMMIT); the steps' SQL is the file's, sent as written.
package runbook

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/2SSK/pgterm/internal/sqltext"
)

// Runbook is a parsed, validated file.
type Runbook struct {
	Name     string // -- runbook:
	Database string // -- database: must be current_database()
	Group    string // -- group: when set, the connection's group must match
	File     string // absolute path
	SHA256   string // of the file as parsed; a change mid-run is refused
	Steps    []Step
}

// Step is one -- step: and what follows it up to the next step.
type Step struct {
	Name string
	Line int    // of its -- step: marker
	SQL  string // one or more statements; "" for a load step
	Load *Load
}

// Load is -- load: file.csv -> table (options): the file streamed into the
// table with COPY … FROM STDIN.
type Load struct {
	File string // absolute; written relative to the runbook
	SQL  string // COPY table FROM STDIN options
}

var marker = regexp.MustCompile(`^--\s*(runbook|database|group|step|load):\s*(.*?)\s*$`)

// Parse reads and validates a runbook. Errors name the line.
func Parse(path string) (*Runbook, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	rb := &Runbook{File: path, SHA256: hex.EncodeToString(sum[:])}

	var (
		step  *Step
		body  []string // the current step's lines
		first int      // line of body[0]
	)
	finish := func() error {
		if step == nil {
			return nil
		}
		if err := step.finish(strings.Join(body, "\n"), first); err != nil {
			return err
		}
		rb.Steps = append(rb.Steps, *step)
		return nil
	}
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		n := i + 1
		line = strings.TrimRight(line, "\r")
		m := marker.FindStringSubmatch(line)
		if m == nil {
			if step == nil {
				if t := strings.TrimSpace(line); t != "" && !strings.HasPrefix(t, "--") {
					return nil, fmt.Errorf("line %d: SQL before the first step: start it with -- step: name", n)
				}
				continue
			}
			if len(body) == 0 {
				first = n
			}
			body = append(body, line)
			continue
		}
		kind, value := m[1], m[2]
		if value == "" {
			return nil, fmt.Errorf("line %d: -- %s: needs a value", n, kind)
		}
		switch kind {
		case "runbook", "database", "group":
			if step != nil {
				return nil, fmt.Errorf("line %d: -- %s: belongs before the first step", n, kind)
			}
			field := map[string]*string{"runbook": &rb.Name, "database": &rb.Database, "group": &rb.Group}[kind]
			if *field != "" {
				return nil, fmt.Errorf("line %d: -- %s: appears twice", n, kind)
			}
			*field = value
		case "step":
			if err := finish(); err != nil {
				return nil, err
			}
			if slices.ContainsFunc(rb.Steps, func(s Step) bool { return s.Name == value }) {
				return nil, fmt.Errorf("line %d: a second step named %s", n, value)
			}
			step, body, first = &Step{Name: value, Line: n}, nil, n+1
		case "load":
			if step == nil {
				return nil, fmt.Errorf("line %d: -- load: belongs inside a step", n)
			}
			if step.Load != nil {
				return nil, fmt.Errorf("line %d: step %s has two -- load: lines", n, step.Name)
			}
			l, err := parseLoad(value, filepath.Dir(path))
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", n, err)
			}
			step.Load = l
			if len(body) == 0 {
				first = n + 1
			}
		}
	}
	if err := finish(); err != nil {
		return nil, err
	}
	switch {
	case rb.Name == "":
		return nil, errors.New("the file needs -- runbook: name before the first step")
	case rb.Database == "":
		return nil, errors.New("the file needs -- database: name before the first step, the database it is for")
	case len(rb.Steps) == 0:
		return nil, errors.New("no steps: start each with -- step: name")
	}
	return rb, nil
}

// finish checks a step's statements: each must run inside the runbook's
// transaction, which pgterm owns.
func (s *Step) finish(body string, first int) error {
	stmts := sqltext.Split(body)
	switch {
	case len(stmts) == 0 && s.Load == nil:
		return fmt.Errorf("line %d: step %s has no SQL", s.Line, s.Name)
	case len(stmts) > 0 && s.Load != nil:
		return fmt.Errorf("line %d: step %s: a step holds either SQL or one -- load: line", s.Line, s.Name)
	}
	for _, st := range stmts {
		text := body[st.Start:st.End]
		at := first + strings.Count(body[:st.Start], "\n")
		switch {
		case strings.HasPrefix(text, `\`):
			return fmt.Errorf("line %d: step %s: psql meta-commands do not run in a runbook; load a file with -- load: file.csv -> table (csv, header)", at, s.Name)
		case sqltext.TransactionControl(text):
			return fmt.Errorf("line %d: step %s: BEGIN, COMMIT, ROLLBACK, SAVEPOINT and RELEASE are pgterm's to send in a runbook", at, s.Name)
		case sqltext.NoTransaction(text):
			return fmt.Errorf("line %d: step %s: this statement cannot run inside a transaction, and a runbook is one", at, s.Name)
		}
	}
	s.SQL = strings.TrimSpace(body)
	return nil
}

// parseLoad reads "file.csv -> table (csv, header)". The options are COPY's
// (csv, header, delimiter ';', …), written without commas into the SQL.
func parseLoad(v, dir string) (*Load, error) {
	const form = "write it -- load: file.csv -> table (csv, header)"
	file, rest, ok := strings.Cut(v, "->")
	file, rest = strings.TrimSpace(file), strings.TrimSpace(rest)
	if !ok || file == "" || rest == "" {
		return nil, errors.New(form)
	}
	table, opts := rest, ""
	if i := strings.Index(rest, "("); i >= 0 {
		if !strings.HasSuffix(rest, ")") {
			return nil, errors.New(form)
		}
		table, opts = strings.TrimSpace(rest[:i]), strings.TrimSpace(rest[i+1:len(rest)-1])
	}
	if table == "" || strings.ContainsAny(table, ";") || strings.ContainsAny(opts, ";()") {
		return nil, errors.New(form)
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(dir, file)
	}
	info, err := os.Stat(file)
	if err != nil {
		return nil, fmt.Errorf("-- load: %w", err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("-- load: %s is a folder", file)
	}
	sql := "COPY " + table + " FROM STDIN"
	if o := strings.Join(strings.Fields(strings.ReplaceAll(opts, ",", " ")), " "); o != "" {
		sql += " " + o
	}
	return &Load{File: file, SQL: sql}, nil
}

// Entry is a runbook file in the folder, named by its -- runbook: line or,
// without one, its file name.
type Entry struct {
	Name string
	Path string
}

// List lists the .sql files in dir by name; a missing dir is empty.
func List(dir string) ([]Entry, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.sql"))
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, f := range files {
		e := Entry{Name: strings.TrimSuffix(filepath.Base(f), ".sql"), Path: f}
		if data, err := os.ReadFile(f); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if m := marker.FindStringSubmatch(strings.TrimRight(line, "\r")); m != nil && m[1] == "runbook" && m[2] != "" {
					e.Name = m[2]
					break
				}
			}
		}
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b Entry) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

// DefaultDir is $XDG_CONFIG_HOME/pgterm/runbooks, else
// ~/.config/pgterm/runbooks.
func DefaultDir() (string, error) { return xdg("XDG_CONFIG_HOME", ".config") }

// LogDir is $XDG_STATE_HOME/pgterm/runbooks, else
// ~/.local/state/pgterm/runbooks.
func LogDir() (string, error) { return xdg("XDG_STATE_HOME", filepath.Join(".local", "state")) }

func xdg(env, fallback string) (string, error) {
	if d := os.Getenv(env); d != "" {
		return filepath.Join(d, "pgterm", "runbooks"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home directory: %w", err)
	}
	return filepath.Join(home, fallback, "pgterm", "runbooks"), nil
}

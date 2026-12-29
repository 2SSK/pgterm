package templates

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/2SSK/pgterm/internal/script"
)

// TestEveryDatabase runs the template against a live server: two databases
// with the table, one without; try keeps nothing, apply commits, a
// database that already has the change is SKIPPED, the missing table is an
// ERROR that does not stop the run.
func TestEveryDatabase(t *testing.T) {
	dsn := os.Getenv("PGTERM_DSN")
	if dsn == "" {
		t.Skip("PGTERM_DSN not set")
	}
	for _, tool := range []string{"psql", "bash"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not installed")
		}
	}
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	env := []string{
		"PGHOST=" + cfg.Host, "PGPORT=" + strconv.Itoa(int(cfg.Port)), "PGUSER=" + cfg.User,
		"PGPASSWORD=" + cfg.Password, "PGDATABASE=" + cfg.Database, "PGOPTIONS=",
	}
	psql := func(db, sql string) {
		t.Helper()
		cmd := exec.Command("psql", "-X", "-q", "-v", "ON_ERROR_STOP=1", "-d", db, "-c", sql)
		cmd.Env = append(os.Environ(), env...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", sql, err, out)
		}
	}
	dbs := []string{"pgterm_tpl_a", "pgterm_tpl_b", "pgterm_tpl_c"}
	for _, d := range dbs {
		psql(cfg.Database, "drop database if exists "+d)
		psql(cfg.Database, "create database "+d)
		t.Cleanup(func() { psql(cfg.Database, "drop database if exists "+d) })
	}
	for _, d := range dbs[:2] {
		psql(d, `create table setting (name text primary key, meta jsonb); insert into setting values ('hub', '{"enabled": true}')`)
	}
	psql(dbs[1], `update setting set meta = meta || '{"hubUrl": "https://old"}'`)

	dir := t.TempDir()
	body, err := Scripts.ReadFile("scripts/every-database.sh")
	if err != nil {
		t.Fatal(err)
	}
	set := func(text, key, value string) string {
		lines := strings.Split(text, "\n")
		for i, l := range lines {
			if strings.HasPrefix(l, key+"=") {
				lines[i] = key + "=" + value
			}
		}
		return strings.Join(lines, "\n")
	}
	sql := `update setting set meta = meta || '{"hubUrl": "https://new"}' where name = 'hub' and not meta ? 'hubUrl';`
	if err := os.WriteFile(filepath.Join(dir, "hub.sql"), []byte(sql), 0o600); err != nil {
		t.Fatal(err)
	}

	run := func(mode, answer string) (summary, output string) {
		t.Helper()
		text := set(set(string(body), "targets", "'pgterm_tpl_%'"), "mode", mode)
		if err := os.WriteFile(filepath.Join(dir, "hub.sh"), []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
		result := filepath.Join(dir, mode+".tsv")
		r, err := script.Start("bash", []string{"hub.sh"}, append(env, "PGTERM_RESULT="+result), dir)
		if err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		timeout := time.After(30 * time.Second)
		for {
			select {
			case ev := <-r.Events():
				for _, l := range ev.Lines {
					out.WriteString(l + "\n")
				}
				if strings.HasSuffix(ev.Partial, "Type yes: ") {
					_ = r.Send(answer)
				}
				if ev.Done {
					data, _ := os.ReadFile(result)
					if ev.Exit != 0 {
						t.Fatalf("exit %d\n%s", ev.Exit, out.String())
					}
					return string(data), out.String()
				}
			case <-timeout:
				t.Fatalf("no end\n%s", out.String())
			}
		}
	}
	status := func(summary string) string {
		var s []string
		for _, l := range strings.Split(strings.TrimSpace(summary), "\n")[1:] {
			f := strings.Split(l, "\t")
			s = append(s, f[0]+"="+f[1])
		}
		return strings.Join(s, " ")
	}

	rows := func(summary string) string {
		var s []string
		for _, l := range strings.Split(strings.TrimSpace(summary), "\n")[1:] {
			s = append(s, strings.Split(l, "\t")[2])
		}
		return strings.Join(s, " ")
	}
	summary, out := run("try", "")
	if got := rows(summary); got != "1 0 0" {
		t.Errorf("rows changed in try: %q", got)
	}
	if got := status(summary); got != "pgterm_tpl_a=OK pgterm_tpl_b=SKIPPED pgterm_tpl_c=ERROR" {
		t.Errorf("try: %s\n%s", got, out)
	}
	if !strings.Contains(summary, `relation "setting" does not exist`) {
		t.Errorf("the error names the cause:\n%s", summary)
	}
	hubURL := func() string {
		c := exec.Command("psql", "-X", "-At", "-d", dbs[0], "-c", "select coalesce(meta->>'hubUrl', 'none') from setting")
		c.Env = append(os.Environ(), env...)
		got, _ := c.Output()
		return strings.TrimSpace(string(got))
	}
	if got := hubURL(); got != "none" {
		t.Errorf("try kept a change: %s", got)
	}

	if summary, out := run("apply", "no"); summary != "" || !strings.Contains(out, "Nothing ran") {
		t.Errorf("apply without yes ran: %q\n%s", summary, out)
	}
	summary, out = run("apply", "yes")
	if got := status(summary); got != "pgterm_tpl_a=OK pgterm_tpl_b=SKIPPED pgterm_tpl_c=ERROR" {
		t.Errorf("apply: %s\n%s", got, out)
	}
	if got := hubURL(); got != "https://new" {
		t.Errorf("apply did not commit: %s", got)
	}
}

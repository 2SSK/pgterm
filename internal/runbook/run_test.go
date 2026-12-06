package runbook

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/2SSK/pgterm/internal/db"
)

func live(t *testing.T) (*db.DB, string) {
	t.Helper()
	dsn := os.Getenv("PGTERM_DSN")
	if dsn == "" {
		t.Skip("PGTERM_DSN not set")
	}
	ctx := context.Background()
	d, err := db.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close(context.Background()) })
	if err := d.SetWrite(ctx, true); err != nil {
		t.Fatal(err)
	}
	res, err := d.Query(ctx, "SELECT current_database()", 0)
	if err != nil {
		t.Fatal(err)
	}
	return d, string(res.Rows[0][0])
}

func count(t *testing.T, d *db.DB, table string) string {
	t.Helper()
	res, err := d.Query(context.Background(), "SELECT count(*) FROM "+table, 0)
	if err != nil {
		return "error: " + err.Error()
	}
	return string(res.Rows[0][0])
}

func events(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var e entry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		out = append(out, e.Event)
	}
	return out
}

func TestRunUndoAbort(t *testing.T) {
	d, database := live(t)
	ctx := context.Background()
	dir, logs := t.TempDir(), filepath.Join(t.TempDir(), "logs")
	write(t, dir, "people.csv", "id,name\n1,Ana\n2,Bo\n")
	path := write(t, dir, "people.sql", `-- runbook: People
-- database: `+database+`

-- step: stage
create temp table rb_people (id int primary key, name text);

-- step: load
-- load: people.csv -> rb_people (csv, header)

-- step: add a duplicate
insert into rb_people values (1, 'again');
`)
	rb, err := Parse(path)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := Start(ctx, d, &Runbook{Name: "x", Database: "elsewhere", File: path, SHA256: rb.SHA256}, Who{}, logs); err == nil || !strings.Contains(err.Error(), "for the database elsewhere; this session is on "+database) {
		t.Errorf("wrong database: %v", err)
	}
	other := *rb
	other.Group = "production"
	if _, err := Start(ctx, d, &other, Who{Group: "dev"}, logs); err == nil || !strings.Contains(err.Error(), "group production; this connection is in dev") {
		t.Errorf("wrong group: %v", err)
	}
	if d.TxStatus() != db.TxIdle {
		t.Fatal("a refused start sends no BEGIN")
	}

	r, err := Start(ctx, d, rb, Who{Connection: "local"}, logs)
	if err != nil {
		t.Fatal(err)
	}
	if d.TxStatus() != db.TxOpen {
		t.Fatal("started in a transaction")
	}
	for i, tag := range []string{"CREATE TABLE", "COPY 2"} {
		res, err := r.Step(ctx, 0)
		if err != nil || res.Tag != tag {
			t.Fatalf("step %d: %q %v", i+1, res.Tag, err)
		}
	}
	if _, err := r.Step(ctx, 0); err == nil || !strings.Contains(err.Error(), "duplicate key") {
		t.Fatalf("step 3 fails: %v", err)
	}
	if d.TxStatus() != db.TxOpen || r.Next() != 2 || count(t, d, "rb_people") != "2" {
		t.Errorf("a failed step is rolled back to its savepoint, the others stay: tx=%c next=%d rows=%s", d.TxStatus(), r.Next(), count(t, d, "rb_people"))
	}
	if err := r.Undo(ctx); err != nil || r.Next() != 1 || count(t, d, "rb_people") != "0" {
		t.Errorf("undo takes the load back: %v next=%d rows=%s", err, r.Next(), count(t, d, "rb_people"))
	}
	if err := r.Commit(ctx); err == nil || !strings.Contains(err.Error(), "only 1 of 3 steps done") {
		t.Errorf("commit needs every step: %v", err)
	}
	if err := r.Abort(ctx); err != nil || r.Ended != RolledBack || d.TxStatus() != db.TxIdle {
		t.Errorf("abort: %v %q", err, r.Ended)
	}
	if !strings.HasPrefix(count(t, d, "rb_people"), "error") {
		t.Error("abort undid the whole run, the table too")
	}
	if _, err := r.Step(ctx, 0); err == nil {
		t.Error("an ended run does nothing more")
	}
	got := strings.Join(events(t, r.LogPath()), ",")
	if got != "start,step,step,step_error,undo,end" {
		t.Errorf("log: %s", got)
	}
	data, _ := os.ReadFile(r.LogPath())
	if strings.Contains(string(data), "insert") || strings.Contains(string(data), "Ana") || !strings.Contains(string(data), `"sqlstate":"23505"`) {
		t.Errorf("the log holds no SQL or values, only codes:\n%s", data)
	}
	if info, _ := os.Stat(r.LogPath()); info.Mode().Perm() != 0o600 {
		t.Errorf("log mode %v", info.Mode())
	}
}

func TestRunCommit(t *testing.T) {
	d, database := live(t)
	ctx := context.Background()
	dir := t.TempDir()
	path := write(t, dir, "c.sql", "-- runbook: C\n-- database: "+database+"\n-- step: make\ncreate temp table rb_c (id int);\n-- step: fill\ninsert into rb_c values (1), (2);\nselect * from rb_c;\n")
	rb, err := Parse(path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Start(ctx, d, rb, Who{}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Step(ctx, 0); err != nil {
		t.Fatal(err)
	}
	res, err := r.Step(ctx, 1)
	if err != nil || res.Tag != "SELECT 2" || len(res.Rows) != 1 {
		t.Fatalf("a step shows its last statement's result, limited: %q %d %v", res.Tag, len(res.Rows), err)
	}
	if err := r.Commit(ctx); err != nil || r.Ended != Committed || d.TxStatus() != db.TxIdle || count(t, d, "rb_c") != "2" {
		t.Fatalf("commit: %v %q rows=%s", err, r.Ended, count(t, d, "rb_c"))
	}
	if got := strings.Join(events(t, r.LogPath()), ","); got != "start,step,step,commit_intent,end" {
		t.Errorf("log: %s", got)
	}
	_, _ = d.Query(ctx, "DROP TABLE rb_c", 0)

	t.Run("a file changed mid-run is refused", func(t *testing.T) {
		rb, _ := Parse(path)
		r, err := Start(ctx, d, rb, Who{}, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = r.Abort(ctx) }()
		if err := os.WriteFile(path, []byte("-- runbook: C\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Step(ctx, 0); err == nil || !strings.Contains(err.Error(), "changed on disk") {
			t.Errorf("err = %v", err)
		}
	})
}

func TestCommitAnsweredRollback(t *testing.T) {
	d, database := live(t)
	ctx := context.Background()
	path := write(t, t.TempDir(), "f.sql", "-- runbook: F\n-- database: "+database+"\n-- step: one\nselect 1;\n")
	rb, _ := Parse(path)
	r, err := Start(ctx, d, rb, Who{}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Step(ctx, 0); err != nil {
		t.Fatal(err)
	}
	_, _ = d.Query(ctx, "select 1/0", 0) // the transaction fails behind the runbook's back
	if err := r.Commit(ctx); err == nil || r.Ended != RolledBack {
		t.Errorf("a COMMIT answered with ROLLBACK is not reported as a commit: %v %q", err, r.Ended)
	}
}

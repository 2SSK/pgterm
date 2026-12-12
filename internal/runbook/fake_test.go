package runbook

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/2SSK/pgterm/internal/db"
)

// fakeDB is a session whose failures a test chooses: no server needed.
type fakeDB struct {
	sent        []string
	status      db.TxStatus
	rollbackErr error
}

func (f *fakeDB) Query(_ context.Context, sql string, _ int) (db.Result, error) {
	f.sent = append(f.sent, sql)
	if strings.HasPrefix(sql, "SELECT current_database()") {
		return db.Result{Rows: [][][]byte{{[]byte("app"), []byte("me")}}}, nil
	}
	return db.Result{Tag: "SAVEPOINT"}, nil
}

func (f *fakeDB) Batch(_ context.Context, sql string, _ int) (db.Result, error) {
	f.sent = append(f.sent, sql)
	return db.Result{Tag: "UPDATE 1"}, nil
}

func (f *fakeDB) CopyFrom(context.Context, string, io.Reader) (string, error) { return "COPY 0", nil }

func (f *fakeDB) Begin(context.Context) error { f.status = db.TxOpen; return nil }

func (f *fakeDB) Commit(context.Context) (string, error) { f.status = db.TxIdle; return "COMMIT", nil }

func (f *fakeDB) Rollback(context.Context) error {
	if f.rollbackErr != nil {
		return f.rollbackErr
	}
	f.status = db.TxIdle
	return nil
}

func (f *fakeDB) TxStatus() db.TxStatus { return f.status }

func (f *fakeDB) sentAny(prefix string) bool {
	for _, s := range f.sent {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

// fakeRun starts a two-step runbook on a fake session.
func fakeRun(t *testing.T) (*Run, *fakeDB) {
	t.Helper()
	dir := t.TempDir()
	path := write(t, dir, "fix.sql", "-- runbook: Fix\n-- database: app\n\n-- step: one\nupdate t set a = 1;\n\n-- step: two\nupdate t set b = 2;\n")
	rb, err := Parse(path)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeDB{}
	r, err := start(context.Background(), f, rb, Who{}, filepath.Join(dir, "logs"), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	return r, f
}

// breakLog makes every later write to the run's log fail, as a full or
// failing disk would.
func breakLog(t *testing.T, r *Run) {
	t.Helper()
	if err := r.log.close(); err != nil {
		t.Fatal(err)
	}
}

// TestAbortRollbackFails: a ROLLBACK that fails while the server still holds
// the transaction must not end the run, so A can try again.
func TestAbortRollbackFails(t *testing.T) {
	ctx := context.Background()
	r, f := fakeRun(t)
	f.rollbackErr = errors.New("write: broken pipe")

	if err := r.Abort(ctx); err == nil || !strings.Contains(err.Error(), "still open") {
		t.Fatalf("Abort err = %v, want one saying the transaction is still open", err)
	}
	if r.Ended != "" {
		t.Fatalf("Ended = %q after a failed ROLLBACK with the transaction open", r.Ended)
	}

	f.rollbackErr = nil
	if err := r.Abort(ctx); err != nil {
		t.Fatalf("second Abort: %v", err)
	}
	if r.Ended != RolledBack {
		t.Fatalf("Ended = %q, want %q", r.Ended, RolledBack)
	}
}

// TestAbortRollbackFailsSessionGone: when the failed ROLLBACK left no
// transaction (the session ended), the run is rolled back for certain.
func TestAbortRollbackFailsSessionGone(t *testing.T) {
	r, f := fakeRun(t)
	f.rollbackErr = errors.New("conn closed")
	f.status = db.TxLost

	err := r.Abort(context.Background())
	if err == nil || !strings.Contains(err.Error(), "nothing was saved") {
		t.Fatalf("Abort err = %v", err)
	}
	if r.Ended != RolledBack {
		t.Fatalf("Ended = %q, want %q", r.Ended, RolledBack)
	}
}

// TestStepLogFails: a step the log cannot record is rolled back to its
// savepoint, and the run refuses to go forward; undo and abort still work.
func TestStepLogFails(t *testing.T) {
	ctx := context.Background()
	r, f := fakeRun(t)
	breakLog(t, r)

	if _, err := r.Step(ctx, 0); err == nil || !strings.Contains(err.Error(), "log") {
		t.Fatalf("Step err = %v, want a log error", err)
	}
	if len(r.Done) != 0 {
		t.Fatalf("Done = %v: a step the log missed must not count", r.Done)
	}
	if !f.sentAny("ROLLBACK TO SAVEPOINT s1") {
		t.Fatalf("the unrecorded step was not rolled back: sent %q", f.sent)
	}
	if _, err := r.Step(ctx, 0); err == nil || !strings.Contains(err.Error(), "A aborts") {
		t.Fatalf("second Step err = %v, want a refusal", err)
	}
	if err := r.Commit(ctx); err == nil {
		t.Fatal("Commit went ahead with a broken log")
	}
	err := r.Abort(ctx)
	if r.Ended != RolledBack {
		t.Fatalf("Ended = %q, want %q", r.Ended, RolledBack)
	}
	if err == nil || !strings.Contains(err.Error(), "log") {
		t.Fatalf("Abort err = %v: the missing end line must be reported", err)
	}
}

// TestUndoLogFails: the undo happened, so it stands, but the run goes no
// further.
func TestUndoLogFails(t *testing.T) {
	ctx := context.Background()
	r, _ := fakeRun(t)
	if _, err := r.Step(ctx, 0); err != nil {
		t.Fatal(err)
	}
	breakLog(t, r)

	if err := r.Undo(ctx); err == nil || !strings.Contains(err.Error(), "log") {
		t.Fatalf("Undo err = %v, want a log error", err)
	}
	if len(r.Done) != 0 {
		t.Fatalf("Done = %v after undo", r.Done)
	}
	if _, err := r.Step(ctx, 0); err == nil {
		t.Fatal("Step went ahead with a broken log")
	}
}

package runbook

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/2SSK/pgterm/internal/db"
)

// DB is what a run needs of the session.
type DB interface {
	Query(ctx context.Context, sql string, limit int) (db.Result, error)
	Batch(ctx context.Context, sql string, limit int) (db.Result, error)
	CopyFrom(ctx context.Context, sql string, r io.Reader) (string, error)
	Begin(ctx context.Context) error
	Commit(ctx context.Context) (string, error)
	Rollback(ctx context.Context) error
	TxStatus() db.TxStatus
}

// Who is the session a run starts on, for the checks and the log.
type Who struct {
	Connection string // the connection's name; "" for a URL
	Group      string // the connection's group
}

// Done is a step that ran.
type Done struct {
	Tag     string
	Elapsed time.Duration
}

// Run is a runbook in progress: one transaction, a savepoint per step.
// Steps run in order; the last done step can be undone; commit needs every
// step done. Once ended (committed, rolled back, or the session lost), a
// Run does nothing more.
type Run struct {
	Book    *Runbook
	Done    []Done
	Started time.Time
	Ended   string // "" while running, else Committed, RolledBack or Unknown
	log     *Log
	db      DB
	now     func() time.Time
}

// Start checks the session is the one the file names, opens the log and
// sends BEGIN. The session must allow writes and have no transaction open;
// the caller checks both, as it knows them.
func Start(ctx context.Context, d DB, rb *Runbook, who Who, logDir string) (*Run, error) {
	return start(ctx, d, rb, who, logDir, time.Now)
}

func start(ctx context.Context, d DB, rb *Runbook, who Who, logDir string, now func() time.Time) (*Run, error) {
	if rb.Group != "" && rb.Group != who.Group {
		got := who.Group
		if got == "" {
			got = "no group"
		}
		return nil, fmt.Errorf("this runbook is for the group %s; this connection is in %s", rb.Group, got)
	}
	res, err := d.Query(ctx, "SELECT current_database(), current_user", 0)
	if err != nil {
		return nil, err
	}
	if len(res.Rows) != 1 || len(res.Rows[0]) != 2 {
		return nil, errors.New("the server did not say which database this is")
	}
	database, user := string(res.Rows[0][0]), string(res.Rows[0][1])
	if database != rb.Database {
		return nil, fmt.Errorf("this runbook is for the database %s; this session is on %s", rb.Database, database)
	}
	if err := rb.unchanged(); err != nil {
		return nil, err
	}
	l, err := openLog(logDir, rb, now)
	if err != nil {
		return nil, err
	}
	if err := d.Begin(ctx); err != nil {
		_ = l.close()
		_ = os.Remove(l.Path)
		return nil, err
	}
	r := &Run{Book: rb, Started: now(), log: l, db: d, now: now}
	if err := l.write(entry{Event: "start", Runbook: rb.Name, File: rb.File, SHA256: rb.SHA256,
		Connection: who.Connection, Database: database, User: user}, true); err != nil {
		_ = d.Rollback(ctx)
		_ = l.close()
		return nil, err
	}
	return r, nil
}

// LogPath is where this run is recorded.
func (r *Run) LogPath() string { return r.log.Path }

// Next is the index of the step to run next; len(Steps) when all are done.
func (r *Run) Next() int { return len(r.Done) }

// Step runs the next step inside SAVEPOINT s<n>. On error the step is
// rolled back to its savepoint, so the steps before it stay and it can be
// run again; the error is returned. The result is the step's last
// statement's, at most limit rows.
func (r *Run) Step(ctx context.Context, limit int) (db.Result, error) {
	if err := r.active(); err != nil {
		return db.Result{}, err
	}
	i := len(r.Done)
	if i == len(r.Book.Steps) {
		return db.Result{}, errors.New("every step is done: C commits, A aborts")
	}
	if err := r.Book.unchanged(); err != nil {
		return db.Result{}, err
	}
	n, step := i+1, r.Book.Steps[i]
	savepoint := fmt.Sprintf("s%d", n)
	if _, err := r.db.Query(ctx, "SAVEPOINT "+savepoint, 0); err != nil {
		return db.Result{}, r.lost(ctx, err)
	}
	began := r.now()
	res, err := r.run(ctx, step, limit)
	took := r.now().Sub(began)
	if err != nil {
		state := ""
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			state = pgErr.Code
		}
		_ = r.log.write(entry{Event: "step_error", N: n, Name: step.Name, SQLState: state, MS: ms(took)}, false)
		if _, rerr := r.db.Batch(ctx, "ROLLBACK TO SAVEPOINT "+savepoint+"; RELEASE SAVEPOINT "+savepoint, 0); rerr != nil {
			return db.Result{}, errors.Join(err, r.lost(ctx, rerr))
		}
		return db.Result{}, err
	}
	r.Done = append(r.Done, Done{Tag: res.Tag, Elapsed: took})
	_ = r.log.write(entry{Event: "step", N: n, Name: step.Name, Tag: res.Tag, MS: ms(took)}, false)
	return res, nil
}

func (r *Run) run(ctx context.Context, step Step, limit int) (db.Result, error) {
	if step.Load == nil {
		return r.db.Batch(ctx, step.SQL, limit)
	}
	f, err := os.Open(step.Load.File)
	if err != nil {
		return db.Result{}, err
	}
	defer func() { _ = f.Close() }()
	tag, err := r.db.CopyFrom(ctx, step.Load.SQL, f)
	return db.Result{Tag: tag}, err
}

// Undo rolls the last done step back to its savepoint.
func (r *Run) Undo(ctx context.Context) error {
	if err := r.active(); err != nil {
		return err
	}
	n := len(r.Done)
	if n == 0 {
		return errors.New("no step to undo")
	}
	savepoint := fmt.Sprintf("s%d", n)
	if _, err := r.db.Batch(ctx, "ROLLBACK TO SAVEPOINT "+savepoint+"; RELEASE SAVEPOINT "+savepoint, 0); err != nil {
		return r.lost(ctx, err)
	}
	r.Done = r.Done[:n-1]
	_ = r.log.write(entry{Event: "undo", N: n, Name: r.Book.Steps[n-1].Name}, false)
	return nil
}

// Abort rolls everything back.
func (r *Run) Abort(ctx context.Context) error {
	if err := r.active(); err != nil {
		return err
	}
	err := r.db.Rollback(ctx)
	r.end(RolledBack)
	return err
}

// Commit commits once every step is done. The intent is on disk before
// COMMIT is sent. A COMMIT the server answers with ROLLBACK, or refuses,
// is not a commit; a connection lost meanwhile leaves the outcome unknown.
func (r *Run) Commit(ctx context.Context) error {
	if err := r.active(); err != nil {
		return err
	}
	if done, all := len(r.Done), len(r.Book.Steps); done < all {
		return fmt.Errorf("only %d of %d steps done", done, all)
	}
	if r.db.TxStatus() == db.TxLost { // COMMIT was never sent: certain, not unknown
		r.end(RolledBack)
		return errors.New("the connection was lost before COMMIT: the server rolled back, nothing was saved")
	}
	if err := r.log.write(entry{Event: "commit_intent", OpenMS: ms(r.now().Sub(r.Started))}, true); err != nil {
		return err
	}
	tag, err := r.db.Commit(ctx)
	var pgErr *pgconn.PgError
	switch {
	case err == nil && tag == "COMMIT":
		r.end(Committed)
		return nil
	case err == nil:
		r.end(RolledBack)
		return fmt.Errorf("the server answered %s: nothing was saved", tag)
	case errors.As(err, &pgErr):
		r.end(RolledBack)
		return fmt.Errorf("commit refused, nothing was saved: %w", err)
	}
	r.end(Unknown)
	return fmt.Errorf("the connection was lost during COMMIT: whether it was saved is unknown; check the data: %w", err)
}

// lost ends the run when an error left no transaction: the session ended
// and the server rolled it back.
func (r *Run) lost(_ context.Context, err error) error {
	if s := r.db.TxStatus(); s == db.TxIdle || s == db.TxLost {
		r.end(RolledBack)
		return fmt.Errorf("%w; the session ended and nothing was saved", err)
	}
	return err
}

func (r *Run) active() error {
	if r.Ended != "" {
		return fmt.Errorf("the runbook has ended (%s)", r.Ended)
	}
	return nil
}

func (r *Run) end(result string) {
	r.Ended = result
	_ = r.log.write(entry{Event: "end", Result: result}, true)
	_ = r.log.close()
}

// unchanged refuses a file that changed on disk since it was parsed: the
// log's hash must name what ran.
func (rb *Runbook) unchanged() error {
	data, err := os.ReadFile(rb.File)
	if err != nil {
		return fmt.Errorf("the runbook file: %w", err)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != rb.SHA256 {
		return errors.New("the runbook file changed on disk since it was opened: abort (A) and open it again")
	}
	return nil
}

package db

import (
	"context"
	"fmt"
	"strconv"
	"time"
)

// Backend is one session on the server, from pg_stat_activity.
type Backend struct {
	PID         int
	Type        string // backend_type: client backend, autovacuum worker, checkpointer, …
	User        string
	Database    string
	Application string
	Client      string // address, or "local" for a Unix socket
	State       string // active, idle, idle in transaction, … ; "" when not visible
	Wait        string // e.g. "Lock: transactionid"; "" when not waiting
	Query       string // the running or last statement
	QueryAge    time.Duration
	XactAge     time.Duration // 0 outside a transaction
	Age         time.Duration // since the session connected
}

// PID is this session's server process id.
func (db *DB) PID() int { return int(db.conn.PID()) }

// Activity lists every process on the server except this session: client
// sessions first, the oldest transaction or query first, then the server's
// own processes (autovacuum, checkpointer, WAL writer, …). A role sees other roles' sessions
// without their details unless it has pg_read_all_stats.
//
// Read it from a session that is not inside a transaction: there,
// pg_stat_activity is a snapshot taken at the first read.
func (db *DB) Activity(ctx context.Context) ([]Backend, error) {
	res, err := db.Query(ctx, `SELECT pid, coalesce(backend_type, ''), coalesce(usename, ''), coalesce(datname, ''),
       coalesce(application_name, ''),
       coalesce(host(client_addr), client_hostname, CASE WHEN client_port = -1 THEN 'local' END, ''),
       coalesce(state, ''),
       coalesce(wait_event_type || ': ' || wait_event, ''),
       coalesce(query, ''),
       coalesce(extract(epoch FROM now() - query_start), 0),
       coalesce(extract(epoch FROM now() - xact_start), 0),
       coalesce(extract(epoch FROM now() - backend_start), 0)
  FROM pg_stat_activity
 WHERE pid <> pg_backend_pid()
 ORDER BY backend_type <> 'client backend', coalesce(xact_start, query_start, backend_start)`, 0)
	if err != nil {
		return nil, err
	}
	out := make([]Backend, 0, len(res.Rows))
	for _, r := range res.Rows {
		pid, _ := strconv.Atoi(string(r[0]))
		out = append(out, Backend{
			PID: pid, Type: string(r[1]), User: string(r[2]), Database: string(r[3]), Application: string(r[4]),
			Client: string(r[5]), State: string(r[6]), Wait: string(r[7]), Query: string(r[8]),
			QueryAge: seconds(r[9]), XactAge: seconds(r[10]), Age: seconds(r[11]),
		})
	}
	return out, nil
}

func seconds(v []byte) time.Duration {
	f, _ := strconv.ParseFloat(string(v), 64)
	return time.Duration(f * float64(time.Second))
}

// CancelBackend asks the server to cancel the query running in session
// pid (pg_cancel_backend); the session itself stays. It reports whether
// the signal was sent.
func (db *DB) CancelBackend(ctx context.Context, pid int) (bool, error) {
	return db.signal(ctx, "pg_cancel_backend", pid)
}

// TerminateBackend ends session pid (pg_terminate_backend): its open
// transaction rolls back and its client is disconnected.
func (db *DB) TerminateBackend(ctx context.Context, pid int) (bool, error) {
	return db.signal(ctx, "pg_terminate_backend", pid)
}

func (db *DB) signal(ctx context.Context, fn string, pid int) (bool, error) {
	res, err := db.Query(ctx, fmt.Sprintf("SELECT %s(%d)", fn, pid), 0)
	if err != nil {
		return false, err
	}
	return len(res.Rows) == 1 && string(res.Rows[0][0]) == "t", nil
}

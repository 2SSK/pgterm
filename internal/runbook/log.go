package runbook

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Log is one run's record: JSON Lines, private (0600). It holds names,
// command tags, SQLSTATEs, timings and the file's hash; never SQL text,
// values, error details or passwords. The file plus its hash is the record
// of what ran.
type Log struct {
	Path string
	f    *os.File
	now  func() time.Time
}

type entry struct {
	V          int    `json:"v"`
	At         string `json:"at"`
	Event      string `json:"event"`
	Runbook    string `json:"runbook,omitempty"`
	File       string `json:"file,omitempty"`
	SHA256     string `json:"sha256,omitempty"`
	Connection string `json:"connection,omitempty"`
	Database   string `json:"database,omitempty"`
	User       string `json:"user,omitempty"`
	N          int    `json:"n,omitempty"`
	Name       string `json:"name,omitempty"`
	Tag        string `json:"tag,omitempty"`
	MS         *int64 `json:"ms,omitempty"`
	SQLState   string `json:"sqlstate,omitempty"`
	OpenMS     *int64 `json:"open_ms,omitempty"`
	Result     string `json:"result,omitempty"`
}

// Results of a run, as the log's end line says them.
const (
	Committed  = "committed"
	RolledBack = "rolled_back" // aborted, a failed commit, or the session ended
	Unknown    = "unknown"     // the connection was lost during COMMIT
)

// openLog creates <dir>/<stem>-<YYYYMMDD-HHMMSS>.log; dir is made 0700.
func openLog(dir string, rb *Runbook, now func() time.Time) (*Log, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("runbook log: %w", err)
	}
	stem := strings.TrimSuffix(filepath.Base(rb.File), filepath.Ext(rb.File))
	path := filepath.Join(dir, stem+"-"+now().UTC().Format("20060102-150405")+".log")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, fmt.Errorf("runbook log: %w", err)
	}
	return &Log{Path: path, f: f, now: now}, nil
}

// write appends one line; sync waits until it is on disk.
func (l *Log) write(e entry, sync bool) error {
	e.V, e.At = 1, l.now().UTC().Format(time.RFC3339)
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if _, err := l.f.Write(append(b, '\n')); err != nil {
		return fmt.Errorf("runbook log: %w", err)
	}
	if sync {
		return l.f.Sync()
	}
	return nil
}

func (l *Log) close() error { return l.f.Close() }

func ms(d time.Duration) *int64 { v := d.Milliseconds(); return &v }

package history

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestHistory(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, "prod/eu", 5)
	if !strings.HasSuffix(s.Path(), "prod_eu.jsonl") {
		t.Errorf("the key is a file name: %s", s.Path())
	}
	if got, err := s.Load(); err != nil || len(got) != 0 {
		t.Fatalf("nothing yet: %v %v", got, err)
	}
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	for i, sql := range []string{"select 1", "select 2", "select 2", "select 3"} {
		if err := s.Append(Entry{Time: at.Add(time.Duration(i) * time.Second), Database: "app", SQL: sql, Millis: 4}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	var sqls []string
	for _, e := range got {
		sqls = append(sqls, e.SQL)
	}
	if strings.Join(sqls, ",") != "select 3,select 2,select 1" {
		t.Errorf("newest first, a repeat once: %v", sqls)
	}
	if got[1].Time != at.Add(2*time.Second) {
		t.Errorf("a repeat shows its latest run: %v", got[1].Time)
	}
	info, _ := os.Stat(s.Path())
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode().Perm())
	}

	t.Run("a torn line is skipped, the rest still loads", func(t *testing.T) {
		f, _ := os.OpenFile(s.Path(), os.O_APPEND|os.O_WRONLY, 0)
		_, _ = f.WriteString(`{"time":"2026-12-06T10:00:09Z","sql":"sel`)
		_ = f.Close()
		got, err := s.Load()
		if err != nil || len(got) != 3 {
			t.Errorf("got %d, %v", len(got), err)
		}
	})
	t.Run("size 0 records nothing", func(t *testing.T) {
		off := Open(dir, "off", 0)
		if err := off.Append(Entry{SQL: "select 1"}); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(off.Path()); !os.IsNotExist(err) {
			t.Error("no file")
		}
	})
}

func TestCompact(t *testing.T) {
	s := Open(t.TempDir(), "c", 10)
	add := func(n int) {
		for i := range n {
			_ = s.Append(Entry{SQL: fmt.Sprintf("select %d", i)})
		}
	}
	lines := func() int {
		data, _ := os.ReadFile(s.Path())
		return strings.Count(string(data), "\n")
	}
	add(12)
	if err := s.Compact(); err != nil || lines() != 12 {
		t.Fatalf("within a fifth over Size, no rewrite: %d lines, %v", lines(), err)
	}
	add(1)
	if err := s.Compact(); err != nil || lines() != 10 {
		t.Fatalf("over a fifth: the newest 10 stay: %d lines, %v", lines(), err)
	}
	got, _ := s.Load()
	if got[0].SQL != "select 0" || got[9].SQL != "select 3" {
		t.Errorf("kept the newest: first %q last %q", got[0].SQL, got[9].SQL)
	}
	if err := Open(t.TempDir(), "none", 10).Compact(); err != nil {
		t.Errorf("no file yet: %v", err)
	}
}

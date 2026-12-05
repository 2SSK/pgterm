package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStore(t *testing.T) {
	t.Run("a missing file is an empty workspace", func(t *testing.T) {
		ws, err := Open(t.TempDir(), "u@h:5432/app").Load()
		if err != nil || len(ws.Tabs) != 0 {
			t.Fatalf("got %+v, %v", ws, err)
		}
	})

	t.Run("save then load round-trips", func(t *testing.T) {
		s := Open(t.TempDir(), "u@h:5432/app")
		want := Workspace{Tabs: []Tab{{Name: "Query 1", SQL: "select 1;\nselect 2;"}, {Name: "List DBs", SQL: ""}}, Current: 1}
		if err := s.Save(want); err != nil {
			t.Fatal(err)
		}
		got, err := s.Load()
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Tabs) != 2 || got.Tabs[0] != want.Tabs[0] || got.Tabs[1] != want.Tabs[1] || got.Current != 1 {
			t.Errorf("got %+v, want %+v", got, want)
		}
	})

	t.Run("one file per connection, private", func(t *testing.T) {
		dir := t.TempDir()
		a, b := Open(dir, "u@h:5432/app"), Open(dir, "u@h:5432/other")
		if a.Path() == b.Path() {
			t.Fatal("different connections share a file")
		}
		if err := a.Save(Workspace{Tabs: []Tab{{Name: "x"}}}); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(a.Path())
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf("file mode = %v, want 0600: SQL can hold secrets", perm)
		}
		dirInfo, _ := os.Stat(filepath.Dir(a.Path()))
		if perm := dirInfo.Mode().Perm(); perm != 0o700 {
			t.Errorf("dir mode = %v, want 0700", perm)
		}
	})

	t.Run("the key cannot escape the directory", func(t *testing.T) {
		dir := t.TempDir()
		s := Open(dir, "../../etc/passwd")
		if filepath.Dir(s.Path()) != dir {
			t.Errorf("path %q is outside %q", s.Path(), dir)
		}
	})

	t.Run("a corrupt file is an error naming it", func(t *testing.T) {
		s := Open(t.TempDir(), "k")
		if err := os.WriteFile(s.Path(), []byte("{not json"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := s.Load()
		if err == nil || !strings.Contains(err.Error(), s.Path()) {
			t.Errorf("err = %v, want one naming the file", err)
		}
	})

	t.Run("save leaves no temp files", func(t *testing.T) {
		dir := t.TempDir()
		s := Open(dir, "k")
		for range 3 {
			if err := s.Save(Workspace{Tabs: []Tab{{Name: "x"}}}); err != nil {
				t.Fatal(err)
			}
		}
		entries, _ := os.ReadDir(dir)
		if len(entries) != 1 {
			t.Errorf("dir holds %d entries, want 1", len(entries))
		}
	})
}

func TestDefaultDir(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/xdg/state")
	if got, _ := DefaultDir(); got != "/xdg/state/pgterm/tabs" {
		t.Errorf("DefaultDir = %q", got)
	}
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("HOME", "/home/u")
	if got, _ := DefaultDir(); got != "/home/u/.local/state/pgterm/tabs" {
		t.Errorf("DefaultDir = %q", got)
	}
}

package export

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	write := func(s string) func(io.Writer) error {
		return func(w io.Writer) error { _, err := io.WriteString(w, s); return err }
	}
	abs, err := Save(path, false, write("first"))
	if err != nil || abs != path {
		t.Fatalf("%s %v", abs, err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode().Perm())
	}
	if _, err := Save(path, false, write("second")); !errors.Is(err, ErrExists) {
		t.Errorf("an existing file is refused: %v", err)
	}
	if _, err := Save(path, true, write("third")); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "third" {
		t.Errorf("force replaces it: %q", data)
	}

	t.Run("a failed write leaves nothing", func(t *testing.T) {
		failed := filepath.Join(dir, "failed.csv")
		_, err := Save(failed, false, func(io.Writer) error { return errors.New("cancelled") })
		if err == nil {
			t.Fatal("want the error")
		}
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.Name() != "out.csv" {
				t.Errorf("left %s behind", e.Name())
			}
		}
	})
}

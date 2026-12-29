package library

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestSlug(t *testing.T) {
	tests := map[string]string{
		"orders by day":    "orders-by-day",
		"List DBs":         "list-dbs",
		"  a/b\\c  ":       "a-b-c",
		"../../etc/passwd": "etc-passwd",
		"weird…name ✓":     "weird-name",
		"v1.2 report":      "v1.2-report",
		"___":              "___",
		"":                 "",
		"...":              "",
	}
	for in, want := range tests {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLibrary(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "queries")
	lib := Open(dir)

	if _, err := lib.Load("missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Load of a missing query: %v", err)
	}
	if lib.Exists("orders-by-day") {
		t.Error("Exists before Save")
	}
	if err := lib.Save("orders-by-day", "select 1;\n"); err != nil {
		t.Fatal(err)
	}
	got, err := lib.Load("orders-by-day")
	if err != nil || got != "select 1;\n" {
		t.Fatalf("Load = %q, %v", got, err)
	}
	if !lib.Exists("orders-by-day") {
		t.Error("Exists after Save")
	}
	info, _ := os.Stat(filepath.Join(dir, "orders-by-day.sql"))
	if info == nil || info.Mode().Perm() != 0o600 {
		t.Errorf("file must be a private .sql file, got %v", info)
	}
	if err := lib.Save("", "x"); err == nil {
		t.Error("an empty name must be refused")
	}
}

func TestListAndDelete(t *testing.T) {
	dir := t.TempDir()
	l := Open(filepath.Join(dir, "queries"))
	if got, err := l.List(); err != nil || len(got) != 0 {
		t.Fatalf("a missing folder is an empty library: %v, %v", got, err)
	}
	for _, slug := range []string{"old", "new"} {
		if err := l.Save(slug, "select 1"); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(l.File("old"), past, past); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "queries", "notes.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := l.List()
	if err != nil || len(got) != 2 || got[0].Slug != "new" || got[1].Slug != "old" {
		t.Fatalf("newest first, .sql only: %+v, %v", got, err)
	}
	if err := l.Delete("old"); err != nil || l.Exists("old") {
		t.Errorf("delete: %v", err)
	}
	if err := l.Delete("../escape"); err == nil {
		t.Error("a name is never a path")
	}
}

// TestBashScripts: a name ending in .sh is a bash script, kept as that file
// next to the queries; a query and a script may share a name.
func TestBashScripts(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir)
	if err := l.Save("tenants.sh", "echo hi\n"); err != nil {
		t.Fatal(err)
	}
	if err := l.Save("tenants", "select 1;\n"); err != nil {
		t.Fatal(err)
	}
	if l.File("tenants.sh") != filepath.Join(dir, "tenants.sh") || l.File("tenants") != filepath.Join(dir, "tenants.sql") {
		t.Errorf("files: %s %s", l.File("tenants.sh"), l.File("tenants"))
	}
	if got, err := l.Load("tenants.sh"); err != nil || got != "echo hi\n" {
		t.Errorf("load: %q %v", got, err)
	}
	if info, err := os.Stat(l.File("tenants.sh")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("a script is private: %v %v", info, err)
	}
	list, err := l.List()
	if err != nil {
		t.Fatal(err)
	}
	var slugs []string
	for _, e := range list {
		slugs = append(slugs, e.Slug)
	}
	sort.Strings(slugs)
	if strings.Join(slugs, ",") != "tenants,tenants.sh" {
		t.Errorf("list = %v", slugs)
	}
	if err := l.Delete("tenants.sh"); err != nil || l.Exists("tenants.sh") || !l.Exists("tenants") {
		t.Errorf("delete one kind: %v", err)
	}
}

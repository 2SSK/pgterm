package templates_test

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/2SSK/pgterm/internal/config"
	"github.com/2SSK/pgterm/internal/theme"
	"github.com/2SSK/pgterm/templates"
)

// options lists every key config.toml accepts, by walking the config
// types' toml tags: adding a field without documenting it fails here.
func options(t reflect.Type, seen map[reflect.Type]bool) []string {
	var out []string
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || seen[t] {
		return nil
	}
	seen[t] = true
	for i := range t.NumField() {
		f := t.Field(i)
		tag := strings.Split(f.Tag.Get("toml"), ",")[0]
		if tag == "" || tag == "-" {
			continue
		}
		ft := f.Type
		for ft.Kind() == reflect.Pointer || ft.Kind() == reflect.Map {
			ft = ft.Elem()
		}
		if ft.Kind() == reflect.Struct {
			out = append(out, options(ft, seen)...) // a table: its keys
			continue
		}
		if f.Type.Kind() == reflect.Map {
			continue // [colors]: checked against the theme's roles
		}
		out = append(out, tag)
	}
	return out
}

func TestTemplatesNameEveryOption(t *testing.T) {
	keys := options(reflect.TypeOf(config.Config{}), map[reflect.Type]bool{})
	if len(keys) < 10 {
		t.Fatalf("found only %v", keys)
	}
	for name, file := range map[string][]byte{"config.toml": templates.Config, "config.example.toml": templates.ConfigExample} {
		for _, k := range keys {
			if !regexp.MustCompile(`(?m)^#?\s*` + regexp.QuoteMeta(k) + `\s*=`).Match(file) {
				t.Errorf("%s does not show %s = …", name, k)
			}
		}
	}
	for _, role := range theme.Roles() {
		if !regexp.MustCompile(`\b` + regexp.QuoteMeta(role) + `\b`).Match(templates.Config) {
			t.Errorf("config.toml does not name the colour %s", role)
		}
	}
}

func TestRunbookTemplate(t *testing.T) {
	got, err := templates.Runbook("Backfill codes", "app")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "-- runbook: Backfill codes\n-- database: app\n") || !strings.Contains(got, "-- step: ") {
		t.Errorf("runbook:\n%s", got)
	}
}

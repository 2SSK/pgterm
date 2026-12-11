package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/2SSK/pgterm/internal/theme"
	"github.com/2SSK/pgterm/templates"
)

func write(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFirstRunWritesTheTemplate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pgterm", "config.toml")
	cfg, created, err := Load(path)
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if cfg.Main.Theme != "tokyonight" || cfg.Main.NullString != "NULL" {
		t.Errorf("defaults = %+v", cfg.Main)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the template must be a private file: %v %v", info, err)
	}
	data, _ := os.ReadFile(path)
	for _, want := range []string{"[main]", "theme", "[editor]", "relative_number", "insert_escape", "[colors]", "[connections.", "sslmode", ".ssh]", "known_hosts"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("template lacks %q", want)
		}
	}

	again, created, err := Load(path)
	if err != nil || created || again.Main.Theme != "tokyonight" {
		t.Errorf("the template must load as the defaults: created=%v err=%v", created, err)
	}
}

func TestLoad(t *testing.T) {
	cfg, _, err := Load(write(t, `
[main]
theme = "terminal"
null_string = "∅"
default_connection = "local"

[editor]
relative_number = true
insert_escape = "jk"

[colors]
keyword = "#ff0000"
error = "1"

[connections.local]
url = "postgres://ssk@localhost:5432/testdb"

[connections.prod]
url = "postgres://app@db.internal/app"

[connections.prod.ssh]
host = "bastion"
user = "me"
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Main.Theme != "terminal" || cfg.Main.NullString != "∅" || !cfg.Editor.RelativeNumber || cfg.Editor.InsertEscape != "jk" {
		t.Errorf("cfg = %+v", cfg)
	}
	if cfg.Colors["keyword"] != "#ff0000" || len(cfg.Connections) != 2 || cfg.Connections["prod"].SSH.Host != "bastion" {
		t.Errorf("cfg = %+v", cfg)
	}
}

func TestLoadRefuses(t *testing.T) {
	tests := []struct {
		name, body, want string
	}{
		{"a typo in a key", "[editor]\nrelativ_number = true\n", "unknown key editor.relativ_number"},
		{"bad TOML", "[main]\ntheme =\n", "line 2"},
		{"wrong type", "[editor]\nrelative_number = \"yes\"\n", "relative_number"},
		{"unknown theme", "[main]\ntheme = \"dracula\"\n", `theme "dracula"`},
		{"empty null_string", "[main]\nnull_string = \"\"\n", "null_string"},
		{"insert_escape of one key", "[editor]\ninsert_escape = \"j\"\n", "insert_escape"},
		{"unknown colour role", "[colors]\nkeywords = \"#fff000\"\n", `colour role "keywords"`},
		{"bad colour", "[colors]\nkeyword = \"purple\"\n", `"purple"`},
		{"connection without url", "[connections.x]\n[connections.x.ssh]\nhost = \"b\"\n", "connections.x: url is required"},
		{"ssh without user", "[connections.x]\nurl = \"postgres://h/d\"\n[connections.x.ssh]\nhost = \"b\"\n", "ssh.user is required"},
		{"password_command is gone", "[connections.x]\nurl = \"postgres://h/d\"\npassword_command = \"x\"\n", "unknown key"},
		{"password in the url", "[connections.x]\nurl = \"postgres://u:secret@h/db\"\n", "password"},
		{"password in key=value form", "[connections.x]\nurl = \"host=h password=secret\"\n", "password"},
		{"negative row_limit", "[main]\nrow_limit = -5\n", "row_limit"},
		{"negative history_size", "[main]\nhistory_size = -1\n", "history_size"},
		{"unknown default", "[main]\ndefault_connection = \"nope\"\n", `default_connection "nope"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := write(t, tt.body)
			_, _, err := Load(path)
			if err == nil {
				t.Fatal("want an error")
			}
			if !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), path) {
				t.Errorf("error %q must name the file and contain %q", err, tt.want)
			}
		})
	}
}

func TestDefaultPath(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	if p, _ := DefaultPath(); p != "/xdg/pgterm/config.toml" {
		t.Errorf("DefaultPath = %q", p)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/home/u")
	if p, _ := DefaultPath(); p != "/home/u/.config/pgterm/config.toml" {
		t.Errorf("DefaultPath = %q", p)
	}
}

// TestExampleConfig keeps templates/config.example.toml loadable.
func TestExampleConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, templates.ConfigExample, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, created, err := Load(path)
	if err != nil || created {
		t.Fatalf("the example must load as it is: %v", err)
	}
	if cfg.Main.RowLimit != 1000 || cfg.Main.HistorySize != 10000 || cfg.Editor.InsertEscape != "jk" || !cfg.Editor.RelativeNumber {
		t.Errorf("main/editor: %+v %+v", cfg.Main, cfg.Editor)
	}
	prod := cfg.Connections["prod"]
	if !prod.ReadOnly || prod.Group != "work" || prod.SSH == nil || prod.SSH.Host != "bastion.example.com" || len(cfg.Connections) != 3 {
		t.Errorf("connections: %+v", cfg.Connections)
	}
}

func writeColors(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "colors.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestColorsFile: colors_file sets roles over the theme, [colors] in
// config.toml wins over the file, and a file that isn't there yet (before the
// desktop theme first renders it) leaves the theme as it is.
func TestColorsFile(t *testing.T) {
	colors := writeColors(t, "[colors]\nkeyword = \"#111111\"\nerror = \"#222222\"\n")
	cfg, _, err := Load(write(t, "[main]\ncolors_file = \""+colors+"\"\n\n[colors]\nerror = \"#333333\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	th, err := cfg.Theme()
	if err != nil {
		t.Fatal(err)
	}
	if th.Keyword != lipgloss.Color("#111111") {
		t.Errorf("keyword = %v, want the file's #111111", th.Keyword)
	}
	if th.Error != lipgloss.Color("#333333") {
		t.Errorf("error = %v, want config.toml's #333333 over the file's", th.Error)
	}

	cfg, _, err = Load(write(t, "[main]\ncolors_file = \""+filepath.Join(t.TempDir(), "none.toml")+"\"\n"))
	if err != nil {
		t.Fatalf("a missing colors_file must not stop start-up: %v", err)
	}
	if th, err := cfg.Theme(); err != nil || th.Keyword != theme.TokyoNight().Keyword {
		t.Errorf("missing colors_file: keyword %v err %v, want the theme's own", th.Keyword, err)
	}
}

func TestColorsFileHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, "c.toml"), []byte("[colors]\nnumber = \"5\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(write(t, "[main]\ncolors_file = \"~/c.toml\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if th, err := cfg.Theme(); err != nil || th.Number != lipgloss.Color("5") {
		t.Errorf("~ in colors_file: number %v err %v", th.Number, err)
	}
}

func TestColorsFileErrorsNameTheFile(t *testing.T) {
	for name, body := range map[string]string{
		"unknown role": "[colors]\nkeywrd = \"#111111\"\n",
		"bad colour":   "[colors]\nkeyword = \"red\"\n",
		"unknown key":  "[main]\ntheme = \"terminal\"\n",
		"bad toml":     "[colors\n",
	} {
		t.Run(name, func(t *testing.T) {
			colors := writeColors(t, body)
			_, _, err := Load(write(t, "[main]\ncolors_file = \""+colors+"\"\n"))
			if err == nil || !strings.Contains(err.Error(), colors) {
				t.Errorf("err = %v, want one naming %s", err, colors)
			}
		})
	}
}

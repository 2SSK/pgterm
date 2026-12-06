package config

import (
	"os"
	"strings"
	"testing"
)

const commented = `# my notes about pgterm
[main]
default_connection = "local" # the one I use

[editor]
insert_escape = "jk"

# Connections below.

[connections.local]
url = "postgres://me@localhost/app" # laptop

# staging comes next
[connections.staging]
url = "postgres://me@stage/app"

[connections.staging.ssh] # through the bastion
host = "bastion"
user = "me"
`

func TestSaveConnection(t *testing.T) {
	t.Run("add keeps every comment", func(t *testing.T) {
		path := write(t, commented)
		cfg, err := SaveConnection(path, "", "prod", Connection{URL: "postgres://app@db/app", Group: "production", ReadOnly: true, SSH: &SSH{Host: "jump", Port: 2222, User: "me", Key: `~/.ssh/"odd"`}})
		if err != nil {
			t.Fatal(err)
		}
		if s := cfg.Connections["prod"].SSH; !cfg.Connections["prod"].ReadOnly || cfg.Connections["prod"].Group != "production" || s == nil || *s != (SSH{Host: "jump", Port: 2222, User: "me", Key: `~/.ssh/"odd"`}) {
			t.Errorf("cfg = %+v", cfg.Connections["prod"])
		}
		data, _ := os.ReadFile(path)
		if !strings.HasPrefix(string(data), commented) {
			t.Errorf("the existing text must stay as it was:\n%s", data)
		}
		if !strings.HasSuffix(string(data), "\n[connections.prod]\nurl = \"postgres://app@db/app\"\ngroup = \"production\"\nread_only = true\n\n[connections.prod.ssh]\nhost = \"jump\"\nport = 2222\nuser = \"me\"\nkey = \"~/.ssh/\\\"odd\\\"\"\n") {
			t.Errorf("new table:\n%s", data)
		}
	})

	t.Run("edit replaces only that table", func(t *testing.T) {
		path := write(t, commented)
		if _, err := SaveConnection(path, "local", "local", Connection{URL: "postgres://me@localhost/other"}); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(path)
		got := string(data)
		for _, keep := range []string{"# my notes about pgterm", "# the one I use", "# Connections below.", "# staging comes next", `host = "bastion"`} {
			if !strings.Contains(got, keep) {
				t.Errorf("lost %q:\n%s", keep, got)
			}
		}
		if !strings.Contains(got, "[connections.local]\nurl = \"postgres://me@localhost/other\"\n\n# staging comes next") {
			t.Errorf("edited table:\n%s", got)
		}
	})

	t.Run("rename carries default_connection", func(t *testing.T) {
		path := write(t, commented)
		cfg, err := SaveConnection(path, "local", "laptop", Connection{URL: "postgres://me@localhost/app"})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Main.DefaultConnection != "laptop" || cfg.Connections["local"].URL != "" {
			t.Errorf("cfg = %+v", cfg)
		}
		data, _ := os.ReadFile(path)
		if !strings.Contains(string(data), `default_connection = "laptop" # the one I use`) {
			t.Errorf("default_connection not renamed:\n%s", data)
		}
	})

	t.Run("refusals leave the file untouched", func(t *testing.T) {
		for name, try := range map[string]func(path string) error{
			"duplicate name": func(p string) error {
				_, err := SaveConnection(p, "", "staging", Connection{URL: "postgres://x@y/z"})
				return err
			},
			"bad name": func(p string) error {
				_, err := SaveConnection(p, "", "my db", Connection{URL: "postgres://x@y/z"})
				return err
			},
			"password in the url": func(p string) error {
				_, err := SaveConnection(p, "", "x", Connection{URL: "postgres://x:pw@y/z"})
				return err
			},
			"missing url": func(p string) error {
				_, err := SaveConnection(p, "", "x", Connection{})
				return err
			},
			"delete the default": func(p string) error {
				_, err := DeleteConnection(p, "local")
				return err
			},
			"delete a missing one": func(p string) error {
				_, err := DeleteConnection(p, "nope")
				return err
			},
		} {
			t.Run(name, func(t *testing.T) {
				path := write(t, commented)
				if err := try(path); err == nil {
					t.Fatal("want an error")
				}
				if data, _ := os.ReadFile(path); string(data) != commented {
					t.Errorf("file changed:\n%s", data)
				}
			})
		}
	})

	t.Run("delete removes the table and its blank line", func(t *testing.T) {
		path := write(t, commented)
		cfg, err := DeleteConnection(path, "staging")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := cfg.Connections["staging"]; ok {
			t.Error("staging still loaded")
		}
		data, _ := os.ReadFile(path)
		if strings.Contains(string(data), "stage") || !strings.Contains(string(data), "# staging comes next") {
			t.Errorf("after delete:\n%s", data)
		}
	})
}

func TestTOMLString(t *testing.T) {
	if got := tomlString("a\"b\\c\nd"); got != `"a\"b\\c\u000Ad"` {
		t.Errorf("tomlString = %s", got)
	}
}

func TestSSHTableGoesWithItsConnection(t *testing.T) {
	t.Run("edit replaces the ssh table too", func(t *testing.T) {
		path := write(t, commented)
		cfg, err := SaveConnection(path, "staging", "staging", Connection{URL: "postgres://me@stage/app"})
		if err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(path)
		if cfg.Connections["staging"].SSH != nil || strings.Contains(string(data), "bastion") {
			t.Errorf("the old ssh table stays:\n%s", data)
		}
	})
	t.Run("delete removes the ssh table too", func(t *testing.T) {
		path := write(t, commented)
		if _, err := DeleteConnection(path, "staging"); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(path)
		if strings.Contains(string(data), "[connections.staging") || strings.Contains(string(data), "bastion") {
			t.Errorf("left behind:\n%s", data)
		}
		if !strings.Contains(string(data), "[connections.local]") {
			t.Errorf("deleted too much:\n%s", data)
		}
	})
}

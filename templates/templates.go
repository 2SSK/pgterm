// Package templates holds the files pgterm writes or prints for you, kept
// as files so they read as what they are and are edited as such:
//
//   - config.toml: written on first run and printed by --default-config;
//     every option at its default, commented out, explained;
//   - config.example.toml: a filled-in config (SSL, an SSH tunnel, a
//     read-only production connection), printed by --example-config;
//   - runbook.sql: a new runbook (ctrl+n in the runbooks window);
//   - scripts/: new scripts (:script, ctrl+n in the scripts window):
//     every-database.sh with its .sql, dump.sh, empty.sh. The first run
//     seeds the scripts folder with every-database.
//
// Tests check both configs load and name every option there is.
package templates

import (
	"embed"
	"strings"
	"text/template"
)

var (
	//go:embed config.toml
	Config []byte

	//go:embed config.example.toml
	ConfigExample []byte

	//go:embed runbook.sql
	runbookText string

	// Scripts holds the script templates, as scripts/<name>.
	//go:embed scripts
	Scripts embed.FS

	runbook = template.Must(template.New("runbook.sql").Parse(runbookText))
)

// Runbook is a new runbook file for name, on database.
func Runbook(name, database string) (string, error) {
	var b strings.Builder
	err := runbook.Execute(&b, struct{ Name, Database string }{name, database})
	return b.String(), err
}

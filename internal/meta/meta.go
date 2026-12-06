// Package meta turns psql's backslash commands into catalog queries, so
// \dt and friends work in pgterm's editor. The queries follow what psql
// sends (see psql -E), trimmed to the columns people read.
//
// Patterns use psql's rules: * matches any text, ? one character, a dot
// separates schema and name, and double quotes keep case and wildcards
// literal. They reach the SQL only as quoted literals.
package meta

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Command is what a backslash line asks for: a query to run, or a display
// change.
type Command struct {
	SQL      string // the catalog query; empty for the commands below
	Record   bool   // \x: toggle the one-row record view
	Connect  bool   // \c: switch database; Database empty opens the window
	Database string
	Copy     *Copy // \copy … to 'file'
}

// Help lists the supported commands, for error messages and :help.
const Help = `\l \c [db] \d [name] \dt \dv \dm \di \ds \dn \df \du \x \copy`

// Parse reads one meta-command line such as `\dt public.*`.
func Parse(line string) (Command, error) {
	line = strings.TrimSpace(line)
	if name, rest, _ := strings.Cut(line, " "); name == `\copy` {
		return parseCopy(rest)
	}
	fields := strings.Fields(line)
	if len(fields) == 0 || !strings.HasPrefix(fields[0], `\`) {
		return Command{}, errors.New("not a meta-command")
	}
	name := strings.TrimSuffix(fields[0], "+") // \dt+ shows sizes; ours always do
	switch name {
	case `\c`, `\connect`:
		if len(fields) > 2 {
			return Command{}, errors.New(`\c takes one database name; other connections are in the window (\c alone)`)
		}
		cmd := Command{Connect: true}
		if len(fields) == 2 {
			cmd.Database = strings.Trim(fields[1], `"`)
		}
		return cmd, nil
	case `\copy`:
		return parseCopy("")
	}
	args := fields[1:]
	if len(args) > 1 {
		return Command{}, fmt.Errorf("%s takes at most one pattern", fields[0])
	}
	pattern := ""
	if len(args) == 1 {
		pattern = args[0]
	}

	switch name {
	case `\l`, `\list`:
		return query(databases(pattern))
	case `\d`:
		if pattern != "" && !strings.ContainsAny(pattern, "*?") {
			return query(describe(pattern))
		}
		return query(relations(pattern, "r", "p", "v", "m", "S", "f"))
	case `\dt`:
		return query(relations(pattern, "r", "p"))
	case `\dv`:
		return query(relations(pattern, "v"))
	case `\dm`:
		return query(relations(pattern, "m"))
	case `\di`:
		return query(relations(pattern, "i", "I"))
	case `\ds`:
		return query(relations(pattern, "S"))
	case `\dn`:
		return query(schemas(pattern))
	case `\df`:
		return query(functions(pattern))
	case `\du`, `\dg`:
		return query(roles(pattern))
	case `\x`:
		return Command{Record: true}, nil
	}
	return Command{}, fmt.Errorf("%s is not supported. Try: %s", fields[0], Help)
}

func query(sql string, err error) (Command, error) {
	if err != nil {
		return Command{}, err
	}
	return Command{SQL: sql}, nil
}

// literal quotes s as an SQL string literal (standard_conforming_strings,
// on by default since PostgreSQL 9.1).
func literal(s string) (string, error) {
	if strings.ContainsRune(s, 0) {
		return "", errors.New("a pattern cannot contain a NUL byte")
	}
	return "'" + strings.ReplaceAll(s, "'", "''") + "'", nil
}

// part is one side of a schema.name pattern, as an anchored regex.
func part(p string) string {
	if len(p) >= 2 && strings.HasPrefix(p, `"`) && strings.HasSuffix(p, `"`) {
		return "^(" + regexp.QuoteMeta(p[1:len(p)-1]) + ")$"
	}
	var b strings.Builder
	for _, r := range strings.ToLower(p) {
		switch r {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	return "^(" + b.String() + ")$"
}

// split separates schema and name at the first dot outside double quotes.
func split(pattern string) (schema, name string) {
	quoted := false
	for i, r := range pattern {
		switch {
		case r == '"':
			quoted = !quoted
		case r == '.' && !quoted:
			return pattern[:i], pattern[i+1:]
		}
	}
	return "", pattern
}

// filter is the WHERE clause for a pattern over a name column and, when
// given, a schema column. With no pattern, visible decides what shows.
func filter(pattern, nameCol, schemaCol, visible string) (string, error) {
	if pattern == "" {
		return visible, nil
	}
	schema, name := split(pattern)
	conds := []string{}
	if name != "" {
		lit, err := literal(part(name))
		if err != nil {
			return "", err
		}
		conds = append(conds, nameCol+" ~ "+lit)
	}
	if schema != "" && schemaCol != "" {
		lit, err := literal(part(schema))
		if err != nil {
			return "", err
		}
		conds = append(conds, schemaCol+" ~ "+lit)
	} else if schemaCol != "" {
		conds = append(conds, visible)
	}
	if len(conds) == 0 {
		return "true", nil
	}
	return strings.Join(conds, " AND "), nil
}

const userSchemas = `n.nspname <> 'pg_catalog' AND n.nspname <> 'information_schema' AND n.nspname !~ '^pg_toast'`

func databases(pattern string) (string, error) {
	where, err := filter(pattern, "d.datname", "", "true")
	if err != nil {
		return "", err
	}
	return `SELECT d.datname AS "Name",
       pg_get_userbyid(d.datdba) AS "Owner",
       pg_encoding_to_char(d.encoding) AS "Encoding",
       d.datcollate AS "Collate",
       CASE WHEN has_database_privilege(d.oid, 'CONNECT')
            THEN pg_size_pretty(pg_database_size(d.oid))
            ELSE 'No Access' END AS "Size"
  FROM pg_database d
 WHERE ` + where + `
 ORDER BY 1`, nil
}

func relations(pattern string, kinds ...string) (string, error) {
	where, err := filter(pattern, "c.relname", "n.nspname", userSchemas+" AND pg_table_is_visible(c.oid)")
	if err != nil {
		return "", err
	}
	return `SELECT n.nspname AS "Schema",
       c.relname AS "Name",
       CASE c.relkind WHEN 'r' THEN 'table' WHEN 'p' THEN 'partitioned table'
                      WHEN 'v' THEN 'view' WHEN 'm' THEN 'materialized view'
                      WHEN 'i' THEN 'index' WHEN 'I' THEN 'partitioned index'
                      WHEN 'S' THEN 'sequence' WHEN 'f' THEN 'foreign table' END AS "Type",
       pg_get_userbyid(c.relowner) AS "Owner",
       pg_size_pretty(pg_table_size(c.oid)) AS "Size"
  FROM pg_class c
  JOIN pg_namespace n ON n.oid = c.relnamespace
 WHERE c.relkind IN ('` + strings.Join(kinds, "', '") + `')
   AND ` + where + `
 ORDER BY 1, 2`, nil
}

func describe(name string) (string, error) {
	lit, err := literal(name)
	if err != nil {
		return "", err
	}
	// ::regclass resolves the name like the server does (search_path,
	// quoting) and fails with 42P01 when there is no such relation.
	return `SELECT a.attname AS "Column",
       format_type(a.atttypid, a.atttypmod) AS "Type",
       CASE WHEN a.attnotnull THEN 'not null' ELSE '' END AS "Nullable",
       coalesce(pg_get_expr(d.adbin, d.adrelid), '') AS "Default"
  FROM pg_attribute a
  LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
 WHERE a.attrelid = ` + lit + `::regclass
   AND a.attnum > 0 AND NOT a.attisdropped
 ORDER BY a.attnum`, nil
}

func schemas(pattern string) (string, error) {
	where, err := filter(pattern, "n.nspname", "", `n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'`)
	if err != nil {
		return "", err
	}
	return `SELECT n.nspname AS "Name", pg_get_userbyid(n.nspowner) AS "Owner"
  FROM pg_namespace n
 WHERE ` + where + `
 ORDER BY 1`, nil
}

func functions(pattern string) (string, error) {
	where, err := filter(pattern, "p.proname", "n.nspname", userSchemas+" AND pg_function_is_visible(p.oid)")
	if err != nil {
		return "", err
	}
	return `SELECT n.nspname AS "Schema",
       p.proname AS "Name",
       pg_get_function_result(p.oid) AS "Result data type",
       pg_get_function_arguments(p.oid) AS "Argument data types",
       CASE p.prokind WHEN 'a' THEN 'agg' WHEN 'w' THEN 'window' WHEN 'p' THEN 'proc' ELSE 'func' END AS "Type"
  FROM pg_proc p
  JOIN pg_namespace n ON n.oid = p.pronamespace
 WHERE ` + where + `
 ORDER BY 1, 2, 4`, nil
}

func roles(pattern string) (string, error) {
	where, err := filter(pattern, "r.rolname", "", `r.rolname !~ '^pg_'`)
	if err != nil {
		return "", err
	}
	return `SELECT r.rolname AS "Role name",
       concat_ws(', ',
         CASE WHEN r.rolsuper THEN 'Superuser' END,
         CASE WHEN r.rolcreaterole THEN 'Create role' END,
         CASE WHEN r.rolcreatedb THEN 'Create DB' END,
         CASE WHEN NOT r.rolcanlogin THEN 'Cannot login' END,
         CASE WHEN r.rolreplication THEN 'Replication' END,
         CASE WHEN r.rolbypassrls THEN 'Bypass RLS' END) AS "Attributes"
  FROM pg_roles r
 WHERE ` + where + `
 ORDER BY 1`, nil
}

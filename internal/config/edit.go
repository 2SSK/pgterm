package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var bareKey = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// ValidName checks a connection name: it becomes a TOML key and a file
// name, so letters, digits, - and _ only.
func ValidName(name string) error {
	if !bareKey.MatchString(name) {
		return fmt.Errorf("name %q: use letters, digits, - and _", name)
	}
	return nil
}

// SaveConnection writes the table [connections.<name>] into the config
// file, replacing the table named old (empty old: add a new one). Only those
// lines change: comments and everything else stay. Renaming also renames
// default_connection. The file must still load afterwards; if it would not,
// it is left as it was.
func SaveConnection(path, old, name string, c Connection) (Config, error) {
	if err := ValidName(name); err != nil {
		return Config{}, err
	}
	if err := c.validate(); err != nil {
		return Config{}, err
	}
	return rewrite(path, func(lines []string) ([]string, error) {
		if name != old {
			if _, _, ok := findTable(lines, name); ok {
				return nil, fmt.Errorf("a connection named %q already exists", name)
			}
		}
		table := connectionTable(name, c)
		if old == "" {
			for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
				lines = lines[:len(lines)-1]
			}
			return append(append(lines, ""), table...), nil
		}
		start, end, ok := findTable(lines, old)
		if !ok {
			return nil, fmt.Errorf("no connection named %q", old)
		}
		out := append(append(append([]string{}, lines[:start]...), table...), lines[end:]...)
		if name != old {
			out = renameDefault(out, old, name)
		}
		return out, nil
	})
}

// DeleteConnection removes the table [connections.<name>]. The default
// connection cannot be deleted: change default_connection first.
func DeleteConnection(path, name string) (Config, error) {
	return rewrite(path, func(lines []string) ([]string, error) {
		start, end, ok := findTable(lines, name)
		if !ok {
			return nil, fmt.Errorf("no connection named %q", name)
		}
		if start > 0 && strings.TrimSpace(lines[start-1]) == "" {
			start-- // the blank line that separated it
		}
		return append(append([]string{}, lines[:start]...), lines[end:]...), nil
	})
}

// rewrite applies edit to the file's lines, writes the result atomically and
// loads it strictly. A result that does not load is rolled back.
func rewrite(path string, edit func([]string) ([]string, error)) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read %s: %w", path, err)
	}
	lines, err := edit(strings.Split(strings.TrimRight(string(data), "\n"), "\n"))
	if err != nil {
		return Config{}, err
	}
	if err := writeAtomic(path, []byte(strings.Join(lines, "\n")+"\n")); err != nil {
		return Config{}, err
	}
	cfg, _, err := Load(path)
	if err != nil {
		if rerr := writeAtomic(path, data); rerr != nil {
			return Config{}, errors.Join(err, fmt.Errorf("restore %s: %w", path, rerr))
		}
		return Config{}, fmt.Errorf("not saved, the file would not load: %w", err)
	}
	if d := cfg.Main.DefaultConnection; d != "" {
		if _, ok := cfg.Connections[d]; !ok {
			_ = writeAtomic(path, data)
			return Config{}, fmt.Errorf("%q is default_connection: change that in [main] first", d)
		}
	}
	return cfg, nil
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // no-op after the rename
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return os.Rename(tmp.Name(), path)
}

// findTable locates the lines of [connections.<name>]: its header up to the
// next table header. Comment and blank lines just before the next header
// belong to what follows, so they stay.
func findTable(lines []string, name string) (start, end int, ok bool) {
	q := regexp.QuoteMeta(name)
	header := regexp.MustCompile(`^\s*\[\s*connections\.(?:` + q + `|"` + q + `")\s*\]\s*(?:#.*)?$`)
	sub := regexp.MustCompile(`^\s*\[\s*connections\.(?:` + q + `|"` + q + `")\.`) // its [connections.<name>.ssh]
	start = -1
	for i, l := range lines {
		if header.MatchString(l) {
			start = i
			break
		}
	}
	if start < 0 {
		return 0, 0, false
	}
	end = len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "[") && !sub.MatchString(lines[i]) {
			end = i
			break
		}
	}
	for end > start+1 {
		t := strings.TrimSpace(lines[end-1])
		if t != "" && !strings.HasPrefix(t, "#") {
			break
		}
		end--
	}
	return start, end, true
}

func connectionTable(name string, c Connection) []string {
	out := []string{"[connections." + name + "]", "url = " + tomlString(c.URL)}
	if c.Group != "" {
		out = append(out, "group = "+tomlString(c.Group))
	}
	if c.ReadOnly {
		out = append(out, "read_only = true")
	}
	if s := c.SSH; s != nil {
		out = append(out, "", "[connections."+name+".ssh]", "host = "+tomlString(s.Host))
		if s.Port != 0 {
			out = append(out, fmt.Sprintf("port = %d", s.Port))
		}
		out = append(out, "user = "+tomlString(s.User))
		if s.Key != "" {
			out = append(out, "key = "+tomlString(s.Key))
		}
	}
	return out
}

func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func renameDefault(lines []string, old, name string) []string {
	re := regexp.MustCompile(`^(\s*default_connection\s*=\s*)"` + regexp.QuoteMeta(old) + `"(.*)$`)
	for i, l := range lines {
		lines[i] = re.ReplaceAllString(l, `${1}"`+name+`"${2}`)
	}
	return lines
}

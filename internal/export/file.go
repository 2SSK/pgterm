package export

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ErrExists is a file that is already there: exports never overwrite one
// unless asked.
var ErrExists = errors.New("exists")

// Save writes a file through write: to a temporary file next to it, made
// private (0600), then renamed into place, so an export that fails or is
// cancelled leaves nothing half-written. An existing file is refused unless
// force. ~/ is the home directory. It returns the absolute path.
func Save(path string, force bool, write func(io.Writer) error) (string, error) {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("find home directory: %w", err)
		}
		path = filepath.Join(home, rest)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("export: %w", err)
	}
	if _, err := os.Stat(abs); err == nil && !force {
		return abs, fmt.Errorf("%s %w", abs, ErrExists)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return abs, fmt.Errorf("export: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(abs), ".pgterm-export-*")
	if err != nil {
		return abs, fmt.Errorf("export: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // no-op after the rename
	if err := write(tmp); err != nil {
		_ = tmp.Close()
		return abs, err
	}
	if err := tmp.Close(); err != nil {
		return abs, fmt.Errorf("export: %w", err)
	}
	if err := os.Rename(tmp.Name(), abs); err != nil {
		return abs, fmt.Errorf("export: %w", err)
	}
	return abs, nil
}

package tui

import (
	"os"
	"strings"
	"testing"
)

// TestKeybindingsDoc keeps docs/KEYBINDINGS.md in step with the ? window.
func TestKeybindingsDoc(t *testing.T) {
	data, err := os.ReadFile("../../docs/KEYBINDINGS.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	for _, b := range bindings {
		if !strings.Contains(doc, "`"+b.keys+"`") {
			t.Errorf("docs/KEYBINDINGS.md lacks `%s` (%s)", b.keys, b.what)
		}
	}
}

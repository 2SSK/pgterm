package theme

import (
	"strings"
	"testing"
)

func TestSet(t *testing.T) {
	th := TokyoNight()
	if err := th.Set("keyword", "#ff0000"); err != nil {
		t.Fatal(err)
	}
	if err := th.Set("error", "196"); err != nil {
		t.Fatal(err)
	}
	for role, value := range map[string]string{"keywords": "#ff0000", "keyword": "red", "error": "256", "number": "#fff"} {
		if err := th.Set(role, value); err == nil {
			t.Errorf("Set(%q, %q) must fail", role, value)
		}
	}
	if !strings.Contains(strings.Join(Roles(), " "), "keyword") {
		t.Error("Roles must list keyword")
	}
}

func TestByName(t *testing.T) {
	for _, name := range []string{"tokyonight", "terminal"} {
		if th, err := ByName(name); err != nil || th.Name != name {
			t.Errorf("ByName(%q) = %v, %v", name, th.Name, err)
		}
	}
	if _, err := ByName("dracula"); err == nil {
		t.Error("an unknown theme must fail")
	}
}

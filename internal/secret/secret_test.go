package secret

import (
	"testing"

	"github.com/zalando/go-keyring"
)

func TestSecret(t *testing.T) {
	keyring.MockInit()

	if p, err := Get("prod"); err != nil || p != "" {
		t.Fatalf("nothing saved: %q, %v", p, err)
	}
	if err := Set("prod", "s3cret"); err != nil {
		t.Fatal(err)
	}
	if p, _ := Get("prod"); p != "s3cret" {
		t.Errorf("Get = %q", p)
	}

	t.Run("rename moves it", func(t *testing.T) {
		if err := Rename("prod", "production"); err != nil {
			t.Fatal(err)
		}
		if p, _ := Get("prod"); p != "" {
			t.Error("the old name keeps nothing")
		}
		if p, _ := Get("production"); p != "s3cret" {
			t.Errorf("the new name has it: %q", p)
		}
		if err := Rename("nothing-saved", "x"); err != nil {
			t.Errorf("renaming without a saved password: %v", err)
		}
	})
	t.Run("delete, twice", func(t *testing.T) {
		if err := Delete("production"); err != nil {
			t.Fatal(err)
		}
		if err := Delete("production"); err != nil {
			t.Errorf("deleting nothing is fine: %v", err)
		}
	})
}

// Package secret keeps connection passwords in the operating system's
// keyring (Secret Service on Linux, Keychain on macOS, Credential Manager on
// Windows), under the service "pgterm" and the connection's name. Passwords
// never go in config.toml.
package secret

import (
	"errors"
	"fmt"

	"github.com/zalando/go-keyring"
)

const service = "pgterm"

// Get returns the saved password for a connection, or "" when there is none.
func Get(name string) (string, error) {
	p, err := keyring.Get(service, name)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the keyring: %w", err)
	}
	return p, nil
}

// Set saves the password for a connection, replacing any saved one.
func Set(name, password string) error {
	if err := keyring.Set(service, name, password); err != nil {
		return fmt.Errorf("save the password in the keyring: %w", err)
	}
	return nil
}

// Delete forgets the password for a connection; none saved is not an error.
func Delete(name string) error {
	err := keyring.Delete(service, name)
	if err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return fmt.Errorf("remove the password from the keyring: %w", err)
	}
	return nil
}

// Rename moves a saved password to a connection's new name.
func Rename(old, name string) error {
	p, err := Get(old)
	if err != nil || p == "" || old == name {
		return err
	}
	if err := Set(name, p); err != nil {
		return err
	}
	return Delete(old)
}

package github

import (
	"encoding/json"
	"errors"

	"github.com/zalando/go-keyring"
)

// Keyring keeps credentials in the system's secure storage: Credential Manager on
// Windows, Keychain on macOS, and the Secret Service on Linux.
type Keyring struct{ Service string }

const keyringUser = "github.com"

func (k Keyring) Load() (*Credentials, error) {
	text, err := keyring.Get(k.Service, keyringUser)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var creds Credentials
	if err := json.Unmarshal([]byte(text), &creds); err != nil || creds.AccessToken == "" {
		return nil, nil // unusable, so treat it as signed out
	}
	return &creds, nil
}

func (k Keyring) Save(creds *Credentials) error {
	text, err := json.Marshal(creds)
	if err != nil {
		return err
	}
	return keyring.Set(k.Service, keyringUser, string(text))
}

func (k Keyring) Delete() error {
	if err := keyring.Delete(k.Service, keyringUser); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return err
	}
	return nil
}

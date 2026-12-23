package app

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"

	"github.com/zalando/go-keyring"

	"github.com/vxpzr/slipstream/internal/pair"
)

const computerKeyUser = "this-computer"

// computerKey is what paired computers know this one by. It stays in the system's
// password store, and is made the first time it is needed.
func computerKey() (ed25519.PrivateKey, error) {
	text, err := keyring.Get(keyringService, computerKeyUser)
	if err == nil {
		if seed, err := base64.StdEncoding.DecodeString(text); err == nil && len(seed) == ed25519.SeedSize {
			return ed25519.NewKeyFromSeed(seed), nil
		}
	} else if !errors.Is(err, keyring.ErrNotFound) {
		return nil, err
	}
	key, err := pair.NewKey()
	if err != nil {
		return nil, err
	}
	return key, keyring.Set(keyringService, computerKeyUser, base64.StdEncoding.EncodeToString(key.Seed()))
}

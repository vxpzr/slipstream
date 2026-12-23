// Package pair connects two of somebody's computers, so that one can work for the other.
//
// Each computer has a key of its own, and they only ever talk over TLS 1.3 with both keys
// checked. The first time, neither knows the other's key. One shows a code and the other
// is given it. Both then prove that they know the code, in a way that only counts for the
// connection they have. Somebody in between has two connections instead of one, so
// passing on what they hear doesn't help them, and the code is too long to work out from it
// while it is good.
package pair

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"errors"
	"math/big"
	"strings"
	"time"
)

const (
	linkProtocol = "slipstream-link/1" // between computers that are paired
	pairProtocol = "slipstream-pair/1" // to become so

	codeLength = 10 // 5 bits each
	codeRounds = 600_000
	letters    = "0123456789ABCDEFGHJKMNPQRSTVWXYZ" // none that look alike
)

// NewKey makes the key that a computer is known by.
func NewKey() (ed25519.PrivateKey, error) {
	_, key, err := ed25519.GenerateKey(nil)
	return key, err
}

// idOf names a key. Whoever has another key has another name.
func idOf(key ed25519.PublicKey) string {
	sum := sha256.Sum256(key)
	return hex.EncodeToString(sum[:])
}

func newCode() string {
	raw := make([]byte, codeLength)
	rand.Read(raw)
	for i, b := range raw {
		raw[i] = letters[b%32]
	}
	return string(raw)
}

// cleanCode reads a code the way people type them.
func cleanCode(text string) (string, error) {
	text = strings.NewReplacer("O", "0", "I", "1", "L", "1", "-", "", " ", "").Replace(strings.ToUpper(text))
	if len(text) != codeLength || strings.Trim(text, letters) != "" {
		return "", errors.New("The code has 10 letters and numbers. Check it, then try again.")
	}
	return text, nil
}

// proofs are what each side shows to prove that it knows the code. They depend on the
// connection and on both keys.
func proofs(code string, state tls.ConnectionState, client, server string) (byClient, byServer []byte, err error) {
	salt, err := state.ExportKeyingMaterial("EXPORTER-slipstream-pair", []byte(client+server), 32)
	if err != nil {
		return nil, nil, err
	}
	key, err := pbkdf2.Key(sha256.New, code, salt, codeRounds, 32)
	if err != nil {
		return nil, nil, err
	}
	sign := func(who string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(who))
		return h.Sum(nil)
	}
	return sign("client"), sign("server"), nil
}

// certificate wraps a key in the form TLS wants. Nothing but the key in it matters.
func certificate(key ed25519.PrivateKey) (tls.Certificate, error) {
	about := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Slipstream"},
		NotBefore: time.Unix(0, 0), NotAfter: time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	der, err := x509.CreateCertificate(rand.Reader, about, about, key.Public(), key)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, err
}

// settings are for either end. check decides about the other one before anything is said,
// in place of the authorities that vouch for websites.
func settings(own tls.Certificate, check func(id, protocol string) error, protocols ...string) *tls.Config {
	return &tls.Config{
		MinVersion:             tls.VersionTLS13,
		Certificates:           []tls.Certificate{own},
		ClientAuth:             tls.RequireAnyClientCert,
		InsecureSkipVerify:     true, // the keys are checked below instead
		SessionTicketsDisabled: true,
		NextProtos:             protocols,
		VerifyConnection: func(state tls.ConnectionState) error {
			id, err := peerOf(state)
			if err != nil {
				return err
			}
			return check(id, state.NegotiatedProtocol)
		},
	}
}

func peerOf(state tls.ConnectionState) (string, error) {
	if len(state.PeerCertificates) != 1 {
		return "", errors.New("no key")
	}
	key, ok := state.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
	if !ok {
		return "", errors.New("another kind of key")
	}
	return idOf(key), nil
}

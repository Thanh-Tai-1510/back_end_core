// Package token makes and checks the credentials this API issues:
//
//   - opaque tokens (sessions, integration keys): random, prefixed, stored only as SHA-256;
//   - delegation tokens: short-lived Ed25519 JWTs that let the agent service and n8n
//     call /internal routes on behalf of one user, one session and one run.
package token

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
)

// Prefixes tell token kinds apart at a glance (logs, secret scanners) and let an
// authenticator skip tokens that are not its own.
const (
	PrefixSession     = "fss_"
	PrefixIntegration = "fsi_"
)

// opaqueBytes of randomness: 256 bits, far beyond guessing.
const opaqueBytes = 32

// encodedLen is the length of the base64url (no padding) of opaqueBytes.
var encodedLen = base64.RawURLEncoding.EncodedLen(opaqueBytes)

// ErrMalformed is returned for a string that cannot be a token of the expected kind.
var ErrMalformed = errors.New("token: malformed")

// NewOpaque returns a new token with prefix and the SHA-256 hash to store. The token
// itself is shown to its owner once and never stored or logged.
func NewOpaque(prefix string) (tok string, hash []byte) {
	b := make([]byte, opaqueBytes)
	_, _ = rand.Read(b) // crypto/rand.Read never fails (Go ≥ 1.24)
	tok = prefix + base64.RawURLEncoding.EncodeToString(b)
	return tok, Hash(tok)
}

// ParseOpaque checks that tok has prefix and the right shape, and returns the hash to
// look up. Checking the shape first means garbage never reaches the database.
func ParseOpaque(prefix, tok string) ([]byte, error) {
	rest, ok := strings.CutPrefix(tok, prefix)
	if !ok || len(rest) != encodedLen {
		return nil, ErrMalformed
	}
	if _, err := base64.RawURLEncoding.DecodeString(rest); err != nil {
		return nil, ErrMalformed
	}
	return Hash(tok), nil
}

// Hash is the stored form of an opaque token. A plain SHA-256 is enough: the token
// has 256 bits of entropy, so there is nothing to brute-force (unlike a password).
func Hash(tok string) []byte {
	h := sha256.Sum256([]byte(tok))
	return h[:]
}

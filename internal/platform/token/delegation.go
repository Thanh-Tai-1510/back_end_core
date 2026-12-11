package token

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/auth"
	"github.com/golang-jwt/jwt/v5"
)

// Delegation is what a delegation token grants: act for one user, inside one of that
// user's sessions, for one agent run, with a small set of scopes.
type Delegation struct {
	UserID    string
	SessionID string
	RunID     string
	Scopes    []string
}

// claims is the JWT payload. Names follow RFC 7519 / RFC 8693 where one exists.
type claims struct {
	jwt.RegisteredClaims
	SessionID string `json:"sid"`
	RunID     string `json:"run_id,omitempty"`
	Scope     string `json:"scope"` // space-separated (RFC 8693)
}

// Signer issues delegation tokens.
type Signer struct {
	key      ed25519.PrivateKey
	kid      string
	issuer   string
	audience string
	ttl      time.Duration
	now      func() time.Time
}

// NewSigner returns a signer. audience is who will accept the token: this API itself,
// since the agent service presents it back on /internal routes.
func NewSigner(key ed25519.PrivateKey, kid, issuer, audience string, ttl time.Duration) (*Signer, error) {
	if len(key) != ed25519.PrivateKeySize {
		return nil, errors.New("token: delegation key not configured")
	}
	if ttl <= 0 || ttl > 5*time.Minute {
		return nil, fmt.Errorf("token: delegation TTL %s must be in (0, 5m]", ttl)
	}
	return &Signer{key: key, kid: kid, issuer: issuer, audience: audience, ttl: ttl, now: time.Now}, nil
}

// Sign returns a token for d and its expiry.
func (s *Signer) Sign(d Delegation) (string, time.Time, error) {
	if d.UserID == "" || d.SessionID == "" || len(d.Scopes) == 0 {
		return "", time.Time{}, errors.New("token: delegation needs a user, a session and at least one scope")
	}
	for _, sc := range d.Scopes {
		if sc == "" || strings.ContainsAny(sc, " \t\n") {
			return "", time.Time{}, fmt.Errorf("token: invalid scope %q", sc)
		}
	}
	now := s.now()
	exp := now.Add(s.ttl)
	c := claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    s.issuer,
			Subject:   d.UserID,
			Audience:  jwt.ClaimStrings{s.audience},
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
			ID:        rand.Text(),
		},
		SessionID: d.SessionID,
		RunID:     d.RunID,
		Scope:     strings.Join(d.Scopes, " "),
	}
	t := jwt.NewWithClaims(jwt.SigningMethodEdDSA, c)
	t.Header["kid"] = s.kid
	signed, err := t.SignedString(s.key)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("token: sign: %w", err)
	}
	return signed, exp, nil
}

// PublicKey is one verification key, identified by its kid.
type PublicKey struct {
	ID  string
	Key ed25519.PublicKey
}

// SessionCheck reports whether a user's session is still valid, so that signing out
// also cuts off the agents acting for it. It returns an error when it is not.
type SessionCheck func(ctx context.Context, userID, sessionID string) error

// Verifier checks delegation tokens. It is an auth.Authenticator for internal routes.
type Verifier struct {
	keys     map[string]ed25519.PublicKey
	issuer   string
	audience string
	check    SessionCheck
	parser   *jwt.Parser
}

var _ auth.Authenticator = (*Verifier)(nil)

// NewVerifier accepts tokens signed by any of keys (several during a key rotation).
// check may be nil until sessions exist.
func NewVerifier(issuer, audience string, check SessionCheck, keys ...PublicKey) *Verifier {
	m := make(map[string]ed25519.PublicKey, len(keys))
	for _, k := range keys {
		m[k.ID] = k.Key
	}
	return &Verifier{
		keys: m, issuer: issuer, audience: audience, check: check,
		parser: jwt.NewParser(
			jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}), // never "none", never HMAC
			jwt.WithIssuer(issuer),
			jwt.WithAudience(audience),
			jwt.WithExpirationRequired(),
			jwt.WithIssuedAt(),
			jwt.WithLeeway(5*time.Second),
		),
	}
}

// Verify checks tok and returns what it grants.
func (v *Verifier) Verify(ctx context.Context, tok string) (Delegation, error) {
	var c claims
	_, err := v.parser.ParseWithClaims(tok, &c, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		k, ok := v.keys[kid]
		if !ok {
			return nil, fmt.Errorf("unknown key id %q", kid)
		}
		return k, nil
	})
	if err != nil {
		return Delegation{}, fmt.Errorf("token: invalid delegation: %w", err)
	}
	// Defence in depth on top of the 5m signer cap: refuse long-lived tokens even if a
	// signing key leaked into a tool that sets its own expiry.
	if c.ExpiresAt.Sub(c.IssuedAt.Time) > 5*time.Minute+5*time.Second {
		return Delegation{}, errors.New("token: delegation lifetime too long")
	}
	if c.Subject == "" || c.SessionID == "" || c.Scope == "" {
		return Delegation{}, errors.New("token: delegation missing sub, sid or scope")
	}
	d := Delegation{UserID: c.Subject, SessionID: c.SessionID, RunID: c.RunID, Scopes: strings.Fields(c.Scope)}
	if v.check != nil {
		if err := v.check(ctx, d.UserID, d.SessionID); err != nil {
			return Delegation{}, fmt.Errorf("token: session no longer valid: %w", err)
		}
	}
	return d, nil
}

// Authenticate implements auth.Authenticator. Tokens that are not JWTs are left to
// the next authenticator in an auth.Chain.
func (v *Verifier) Authenticate(ctx context.Context, cred auth.Credentials) (*auth.Principal, error) {
	if cred.FromCookie || strings.Count(cred.Token, ".") != 2 {
		return nil, auth.ErrNoCredentials
	}
	d, err := v.Verify(ctx, cred.Token)
	if err != nil {
		// Log the reason server-side, answer a plain 401.
		return nil, apperror.Unauthorized("invalid or expired credentials").WithCause(err)
	}
	return &auth.Principal{
		Kind:        auth.KindService,
		SubjectID:   d.UserID,
		SessionID:   d.SessionID,
		RunID:       d.RunID,
		Permissions: slices.Clone(d.Scopes),
	}, nil
}

// JWKS is the JSON Web Key Set of the public keys, served at
// /.well-known/jwks.json for services that verify tokens themselves.
type JWKS struct {
	Keys []JWK `json:"keys"`
}

// JWK is one Ed25519 public key (RFC 8037).
type JWK struct {
	Kty string `json:"kty"` // "OKP"
	Crv string `json:"crv"` // "Ed25519"
	X   string `json:"x"`
	Kid string `json:"kid"`
	Use string `json:"use"` // "sig"
	Alg string `json:"alg"` // "EdDSA"
}

// KeySet returns the verifier's public keys as a JWKS, sorted by kid.
func (v *Verifier) KeySet() JWKS {
	ids := make([]string, 0, len(v.keys))
	for id := range v.keys {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	set := JWKS{Keys: make([]JWK, 0, len(ids))}
	for _, id := range ids {
		set.Keys = append(set.Keys, JWK{
			Kty: "OKP", Crv: "Ed25519", X: base64.RawURLEncoding.EncodeToString(v.keys[id]),
			Kid: id, Use: "sig", Alg: "EdDSA",
		})
	}
	return set
}

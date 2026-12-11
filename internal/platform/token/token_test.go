package token

import (
	"context"
	"crypto/ed25519"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/auth"
	"github.com/golang-jwt/jwt/v5"
)

func TestOpaque(t *testing.T) {
	tok, hash := NewOpaque(PrefixSession)
	if !strings.HasPrefix(tok, "fss_") || len(tok) != 4+43 {
		t.Fatalf("token %q has the wrong shape", tok)
	}
	got, err := ParseOpaque(PrefixSession, tok)
	if err != nil || string(got) != string(hash) {
		t.Fatalf("ParseOpaque = %x, %v", got, err)
	}
	other, _ := NewOpaque(PrefixSession)
	if other == tok {
		t.Error("two tokens are equal")
	}
	for _, bad := range []string{"", tok[4:], "fsi_" + tok[4:], tok + "a", tok[:len(tok)-1] + "!"} {
		if _, err := ParseOpaque(PrefixSession, bad); !errors.Is(err, ErrMalformed) {
			t.Errorf("ParseOpaque(%q) accepted", bad)
		}
	}
}

func FuzzParseOpaque(f *testing.F) {
	tok, _ := NewOpaque(PrefixSession)
	f.Add(tok)
	f.Add("fss_")
	f.Fuzz(func(t *testing.T, s string) {
		if h, err := ParseOpaque(PrefixSession, s); err == nil && len(h) != 32 {
			t.Fatalf("hash of %q has length %d", s, len(h))
		}
	})
}

func keys(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

var grant = Delegation{UserID: "u1", SessionID: "s1", RunID: "r1", Scopes: []string{"runs.write", "reports.read"}}

func TestDelegationRoundTrip(t *testing.T) {
	pub, priv := keys(t)
	s, err := NewSigner(priv, "k1", "api", "api", 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	tok, exp, err := s.Sign(grant)
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(exp) > 2*time.Minute {
		t.Errorf("expiry %v is beyond the TTL", exp)
	}

	v := NewVerifier("api", "api", nil, PublicKey{ID: "k1", Key: pub})
	p, err := v.Authenticate(context.Background(), auth.Credentials{Token: tok})
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != auth.KindService || p.SubjectID != "u1" || p.SessionID != "s1" || p.RunID != "r1" || !p.Has("runs.write") || p.Has("admin") {
		t.Errorf("principal = %+v", p)
	}
}

func TestDelegationRejects(t *testing.T) {
	pub, priv := keys(t)
	_, otherPriv := keys(t)
	ctx := context.Background()
	v := NewVerifier("api", "api", nil, PublicKey{ID: "k1", Key: pub})

	sign := func(priv ed25519.PrivateKey, kid, aud string, ttl time.Duration, shift time.Duration) string {
		s, err := NewSigner(priv, kid, "api", aud, ttl)
		if err != nil {
			t.Fatal(err)
		}
		s.now = func() time.Time { return time.Now().Add(shift) }
		tok, _, err := s.Sign(grant)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	valid := sign(priv, "k1", "api", time.Minute, 0)
	parts := strings.Split(valid, ".")

	// A token signed with HMAC using the public key as secret (algorithm confusion).
	hs := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"iss": "api", "aud": "api", "sub": "u1", "sid": "s1", "scope": "x",
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix()})
	hs.Header["kid"] = "k1"
	confused, _ := hs.SignedString([]byte(pub))

	// A long-lived token signed with the real key by a tool that ignores the 5m cap.
	long := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims{RegisteredClaims: jwt.RegisteredClaims{
		Issuer: "api", Audience: jwt.ClaimStrings{"api"}, Subject: "u1",
		IssuedAt: jwt.NewNumericDate(time.Now()), ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}, SessionID: "s1", Scope: "x"})
	long.Header["kid"] = "k1"
	longTok, _ := long.SignedString(priv)

	tests := map[string]string{
		"expired":           sign(priv, "k1", "api", time.Minute, -2*time.Minute),
		"wrong audience":    sign(priv, "k1", "n8n", time.Minute, 0),
		"unknown key id":    sign(priv, "k9", "api", time.Minute, 0),
		"wrong key":         sign(otherPriv, "k1", "api", time.Minute, 0),
		"tampered payload":  parts[0] + "." + strings.TrimRight(parts[1], "A") + "B." + parts[2],
		"alg none":          parts[0][:0] + "eyJhbGciOiJub25lIiwia2lkIjoiazEifQ." + parts[1] + ".",
		"HMAC confusion":    confused,
		"lifetime too long": longTok,
	}
	for name, tok := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := v.Verify(ctx, tok); err == nil {
				t.Error("accepted")
			}
		})
	}

	t.Run("revoked session", func(t *testing.T) {
		revoked := errors.New("signed out")
		v := NewVerifier("api", "api", func(context.Context, string, string) error { return revoked }, PublicKey{ID: "k1", Key: pub})
		if _, err := v.Verify(ctx, valid); !errors.Is(err, revoked) {
			t.Errorf("err = %v, want the session check's error", err)
		}
	})

	t.Run("not a JWT is left to the next authenticator", func(t *testing.T) {
		sess, _ := NewOpaque(PrefixSession)
		if _, err := v.Authenticate(ctx, auth.Credentials{Token: sess}); !errors.Is(err, auth.ErrNoCredentials) {
			t.Errorf("err = %v, want ErrNoCredentials", err)
		}
		if _, err := v.Authenticate(ctx, auth.Credentials{Token: valid, FromCookie: true}); !errors.Is(err, auth.ErrNoCredentials) {
			t.Errorf("a delegation token was accepted from a cookie: %v", err)
		}
	})
}

func TestSignerLimits(t *testing.T) {
	_, priv := keys(t)
	if _, err := NewSigner(priv, "k1", "api", "api", time.Hour); err == nil {
		t.Error("TTL of 1h accepted")
	}
	if _, err := NewSigner(nil, "k1", "api", "api", time.Minute); err == nil {
		t.Error("missing key accepted")
	}
	s, _ := NewSigner(priv, "k1", "api", "api", time.Minute)
	for _, d := range []Delegation{{SessionID: "s", Scopes: []string{"x"}}, {UserID: "u", Scopes: []string{"x"}}, {UserID: "u", SessionID: "s"}, {UserID: "u", SessionID: "s", Scopes: []string{"a b"}}} {
		if _, _, err := s.Sign(d); err == nil {
			t.Errorf("Sign(%+v) accepted", d)
		}
	}
}

func TestKeySet(t *testing.T) {
	pub, _ := keys(t)
	set := NewVerifier("api", "api", nil, PublicKey{ID: "k1", Key: pub}).KeySet()
	if len(set.Keys) != 1 || set.Keys[0].Kty != "OKP" || set.Keys[0].Crv != "Ed25519" || len(set.Keys[0].X) != 43 {
		t.Errorf("JWKS = %+v", set)
	}
}

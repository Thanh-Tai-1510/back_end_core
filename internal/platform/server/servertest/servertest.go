// Package servertest builds a real server (huma, middleware, error conventions) for
// handler tests, without a database or network listener.
package servertest

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/auth"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/config"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/server"
	"github.com/gin-gonic/gin"
)

// Token is the bearer token the fake authenticators accept.
const Token = "test-token"

// Origin is the browser origin the test config allows.
const Origin = "http://app.test"

// Config returns a minimal valid dev config.
func Config() *config.Config {
	loc, _ := time.LoadLocation("Asia/Ho_Chi_Minh")
	return &config.Config{
		App:  config.App{Env: "dev", HTTPPort: "0", CORSAllowedOrigins: []string{Origin}, Location: loc},
		Auth: config.Auth{SessionCookieName: "session"},
	}
}

// User returns an authenticator that accepts Token as a user holding perms.
func User(perms ...string) auth.Authenticator {
	return fake(auth.KindUser, perms)
}

// Service returns an authenticator that accepts Token as a service holding scopes.
func Service(scopes ...string) auth.Authenticator {
	return fake(auth.KindService, scopes)
}

func fake(kind auth.Kind, perms []string) auth.Authenticator {
	return auth.AuthenticatorFunc(func(_ context.Context, c auth.Credentials) (*auth.Principal, error) {
		if c.Token != Token {
			return nil, auth.ErrNoCredentials
		}
		return &auth.Principal{Kind: kind, SubjectID: "u1", SessionID: "s1", Permissions: perms}, nil
	})
}

// New builds the server with modules. a may be the zero value (nobody can sign in).
func New(t testing.TB, a auth.Config, modules ...server.Module) *server.API {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cfg := Config()
	if a.CookieName == "" {
		a.CookieName = cfg.Auth.SessionCookieName
	}
	if a.AllowedOrigins == nil {
		a.AllowedOrigins = cfg.App.CORSAllowedOrigins
	}
	api, err := server.New(server.Options{
		Config: cfg, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Auth: a,
	}, modules...)
	if err != nil {
		t.Fatalf("build server: %v", err)
	}
	return api
}

// Do sends one request to h. A non-empty body is sent as JSON. With authed true it
// carries "Authorization: Bearer Token".
func Do(h http.Handler, method, path, body string, authed bool) *httptest.ResponseRecorder {
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if authed {
		req.Header.Set("Authorization", "Bearer "+Token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

package auth_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/auth"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/httpx"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/server"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/server/servertest"
	"github.com/danielgtaylor/huma/v2"
)

type out struct{ Subject string }

// testModule registers one operation per audience, plus optionally an undeclared one.
type testModule struct{ undeclared bool }

func (m testModule) RegisterRoutes(api huma.API) {
	h := func(ctx context.Context, _ *struct{}) (*httpx.Response[out], error) {
		p := auth.FromContext(ctx)
		if p == nil {
			return httpx.OK(out{Subject: "anonymous"}), nil
		}
		return httpx.OK(out{Subject: string(p.Kind)}), nil
	}
	huma.Register(api, huma.Operation{OperationID: "pub", Method: http.MethodGet, Path: "/pub", Metadata: auth.Public()}, h)
	huma.Register(api, huma.Operation{OperationID: "user", Method: http.MethodPost, Path: "/user", Metadata: auth.Require("x.write")}, h)
	huma.Register(api, huma.Operation{OperationID: "internal", Method: http.MethodPost, Path: "/internal/x", Metadata: auth.Internal("runs.write")}, h)
	if m.undeclared {
		huma.Register(api, huma.Operation{OperationID: "oops", Method: http.MethodGet, Path: "/oops"}, h)
	}
}

func TestUndeclaredOperationFailsStartup(t *testing.T) {
	_, err := server.New(server.Options{
		Config: servertest.Config(), Log: slog.New(slog.DiscardHandler),
	}, testModule{undeclared: true})
	if err == nil || !strings.Contains(err.Error(), "GET /oops") {
		t.Fatalf("server.New error = %v, want it to name GET /oops", err)
	}
}

func TestMiddleware(t *testing.T) {
	cfg := auth.Config{Users: servertest.User("x.write"), Services: servertest.Service("runs.write")}

	tests := []struct {
		name   string
		method string
		path   string
		setup  func(r *http.Request)
		authn  auth.Config
		want   int
	}{
		{"public, anonymous", http.MethodGet, "/api/v1/pub", nil, cfg, 200},
		{"user route, no token", http.MethodPost, "/api/v1/user", nil, cfg, 401},
		{"user route, bad token", http.MethodPost, "/api/v1/user", bearer("nope"), cfg, 401},
		{"user route, user token", http.MethodPost, "/api/v1/user", bearer(servertest.Token), cfg, 200},
		{"user route, missing permission", http.MethodPost, "/api/v1/user", bearer(servertest.Token),
			auth.Config{Users: servertest.User("other")}, 403},
		{"internal route, user session refused (GO6)", http.MethodPost, "/api/v1/internal/x", bearer(servertest.Token),
			auth.Config{Users: servertest.User("runs.write"), Services: servertest.User("runs.write")}, 403},
		{"internal route, service token", http.MethodPost, "/api/v1/internal/x", bearer(servertest.Token), cfg, 200},
		{"user route, service token refused", http.MethodPost, "/api/v1/user", bearer(servertest.Token),
			auth.Config{Users: servertest.Service("x.write")}, 403},
		{"cookie write from allowed origin", http.MethodPost, "/api/v1/user", cookie(servertest.Origin), cfg, 200},
		{"cookie write from other origin (CSRF)", http.MethodPost, "/api/v1/user", cookie("http://evil.test"), cfg, 403},
		{"cookie write with no origin", http.MethodPost, "/api/v1/user", cookie(""), cfg, 403},
		{"cookie never accepted on internal route", http.MethodPost, "/api/v1/internal/x", cookie(servertest.Origin), cfg, 401},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := servertest.New(t, tt.authn, testModule{}).Server.Handler
			req := httptest.NewRequest(tt.method, tt.path, nil)
			if tt.setup != nil {
				tt.setup(req)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != tt.want {
				t.Errorf("status = %d, want %d (%s)", w.Code, tt.want, w.Body.String())
			}
		})
	}
}

func bearer(tok string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) }
}

func cookie(origin string) func(*http.Request) {
	return func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "session", Value: servertest.Token})
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
	}
}

func TestDocumentedSecurity(t *testing.T) {
	api := servertest.New(t, auth.Config{}, testModule{}).Huma
	op := api.OpenAPI().Paths["/internal/x"].Post
	if op.Extensions["x-permission"] != "runs.write" || len(op.Security) != 1 {
		t.Errorf("internal op security = %v %v", op.Security, op.Extensions)
	}
}

func TestChain(t *testing.T) {
	never := auth.AuthenticatorFunc(func(context.Context, auth.Credentials) (*auth.Principal, error) {
		return nil, auth.ErrNoCredentials
	})
	c := auth.Chain(nil, never, servertest.Service("x"))
	if p, err := c.Authenticate(context.Background(), auth.Credentials{Token: servertest.Token}); err != nil || p.Kind != auth.KindService {
		t.Errorf("Chain = %+v, %v", p, err)
	}
	if _, err := auth.Chain(never).Authenticate(context.Background(), auth.Credentials{Token: "x"}); !errors.Is(err, auth.ErrNoCredentials) {
		t.Errorf("empty match = %v, want ErrNoCredentials", err)
	}
}

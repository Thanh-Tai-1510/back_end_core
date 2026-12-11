package httpx_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/auth"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/httpx"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/server"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/server/servertest"
	"github.com/danielgtaylor/huma/v2"
)

// errModule has one operation per kind of error a handler can return.
type errModule struct{}

func (errModule) RegisterRoutes(api huma.API) {
	reg := func(path string, err error) {
		huma.Register(api, huma.Operation{OperationID: strings.Trim(path, "/"), Method: http.MethodGet, Path: path, Metadata: auth.Public()},
			func(context.Context, *struct{}) (*httpx.Response[string], error) { return nil, err })
	}
	reg("/plain", errors.New("pq: password authentication failed for 10.0.0.1"))
	reg("/notfound", apperror.NotFound("thing not found"))
	reg("/internal", apperror.Internal("secret detail").WithCause(errors.New("root cause")))
	reg("/unavailable", apperror.ServiceUnavailable("database is not reachable").WithCause(errors.New("dial 10.0.0.1")))

	huma.Register(api, huma.Operation{OperationID: "ok", Method: http.MethodPost, Path: "/ok", Metadata: auth.Public(), DefaultStatus: http.StatusCreated},
		func(context.Context, *struct{}) (*httpx.Response[httpx.PageResult[int]], error) {
			return httpx.OK(httpx.NewPageResult[int](nil, httpx.PageQuery{Page: 1, PageSize: 20}, 0)), nil
		})
}

func TestErrors(t *testing.T) {
	var logs bytes.Buffer
	api, err := server.New(server.Options{Config: servertest.Config(), Log: slog.New(slog.NewTextHandler(&logs, nil))}, errModule{})
	if err != nil {
		t.Fatal(err)
	}
	h := api.Server.Handler

	tests := []struct {
		path     string
		status   int
		body     string
		mustHide string
		logged   string
	}{
		{"/plain", 500, `{"error":{"code":"INTERNAL","message":"internal server error, please try again later"}}`, "10.0.0.1", "password authentication failed"},
		{"/notfound", 404, `{"error":{"code":"NOT_FOUND","message":"thing not found"}}`, "", ""},
		{"/internal", 500, `"code":"INTERNAL"`, "secret detail", "root cause"},
		{"/unavailable", 503, `{"error":{"code":"SERVICE_UNAVAILABLE","message":"database is not reachable"}}`, "10.0.0.1", "dial 10.0.0.1"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			logs.Reset()
			w := servertest.Do(h, http.MethodGet, "/api/v1"+tt.path, "", false)
			if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.body) {
				t.Errorf("got %d %s, want %d containing %s", w.Code, w.Body.String(), tt.status, tt.body)
			}
			if tt.mustHide != "" && strings.Contains(w.Body.String(), tt.mustHide) {
				t.Errorf("internal detail %q leaked: %s", tt.mustHide, w.Body.String())
			}
			if tt.logged != "" && !strings.Contains(logs.String(), tt.logged) {
				t.Errorf("log %q does not record the cause %q", logs.String(), tt.logged)
			}
		})
	}
}

func TestOKShape(t *testing.T) {
	api := servertest.New(t, auth.Config{}, errModule{})
	w := servertest.Do(api.Server.Handler, http.MethodPost, "/api/v1/ok", "", false)
	want := `{"data":{"items":[],"page":1,"page_size":20,"total":0}}`
	if w.Code != http.StatusCreated || strings.TrimSpace(w.Body.String()) != want {
		t.Errorf("got %d %s, want 201 %s", w.Code, w.Body.String(), want)
	}
}

func TestPageOffset(t *testing.T) {
	if got := (httpx.PageQuery{Page: 3, PageSize: 20}).Offset(); got != 40 {
		t.Errorf("Offset = %d, want 40", got)
	}
}

// Package httpclient is the only way code calls other services over HTTP (rule GO8):
// the agent service, FinAnalystLM, n8n webhooks. http.DefaultClient has no timeout
// and reads responses of any size; this client fixes both and carries the request ID.
//
//	c := httpclient.New(httpclient.Options{BaseURL: cfg.Agent.URL, Name: "agent"})
//	var out runResponse
//	err := c.JSON(ctx, http.MethodPost, "/runs", in, &out)
package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/middleware"
)

// Options configures a client. Zero values get safe defaults.
type Options struct {
	// Name identifies the remote service in errors and logs, e.g. "agent".
	Name string
	// BaseURL is prefixed to relative paths. Must be http or https.
	BaseURL string
	// Timeout bounds a whole call, body included (default 30s). For streams,
	// use Stream, which is bounded by ctx instead.
	Timeout time.Duration
	// MaxResponseBytes caps a response body read by JSON (default 10 MiB).
	MaxResponseBytes int64
	// Header is added to every request, e.g. an integration key.
	Header http.Header
	// Transport replaces the default transport (tests).
	Transport http.RoundTripper
}

// Client calls one remote service.
type Client struct {
	name    string
	base    *url.URL
	header  http.Header
	max     int64
	timeout time.Duration
	hc      *http.Client
}

// New builds a client. It panics on an invalid BaseURL: that is a config bug that
// config.Load should already have rejected.
func New(o Options) *Client {
	if o.Timeout <= 0 {
		o.Timeout = 30 * time.Second
	}
	if o.MaxResponseBytes <= 0 {
		o.MaxResponseBytes = 10 << 20
	}
	var base *url.URL
	if o.BaseURL != "" {
		u, err := url.Parse(o.BaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			panic(fmt.Sprintf("httpclient %s: invalid base URL %q", o.Name, o.BaseURL))
		}
		base = u
	}
	tr := o.Transport
	if tr == nil {
		tr = &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: o.Timeout,
			MaxIdleConns:          100,
			MaxIdleConnsPerHost:   20,
			IdleConnTimeout:       90 * time.Second,
			ForceAttemptHTTP2:     true,
		}
	}
	return &Client{
		name: o.Name, base: base, header: o.Header.Clone(), max: o.MaxResponseBytes, timeout: o.Timeout,
		hc: &http.Client{
			Transport: tr,
			// A redirect to another host would carry our headers (keys) there: refuse it.
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 3 || req.URL.Host != via[0].URL.Host {
					return http.ErrUseLastResponse
				}
				return nil
			},
		},
	}
}

// StatusError is returned when the remote service answers with a non-2xx status.
type StatusError struct {
	Service string
	Status  int
	// Body is the start of the response body (at most 2 KiB), for logs only:
	// never show it to the client, it may contain internal details.
	Body string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("%s: HTTP %d: %s", e.Service, e.Status, e.Body)
}

// ErrTooLarge is returned when a response exceeds MaxResponseBytes.
var ErrTooLarge = errors.New("httpclient: response too large")

// NewRequest builds a request for path (relative to BaseURL, or absolute).
func (c *Client) NewRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	u, err := c.resolve(path)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, fmt.Errorf("%s: build request: %w", c.name, err)
	}
	for k, vs := range c.header {
		req.Header[k] = append([]string(nil), vs...)
	}
	if id := middleware.RequestIDFromContext(ctx); id != "" {
		req.Header.Set(middleware.HeaderRequestID, id)
	}
	return req, nil
}

// Do sends req with the client's timeout and returns the response for a 2xx status.
// Any other status becomes a *StatusError and the body is closed. The caller closes
// the body of a successful response.
func (c *Client) Do(req *http.Request) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(req.Context(), c.timeout)
	resp, err := c.hc.Do(req.WithContext(ctx))
	if err != nil {
		cancel()
		return nil, fmt.Errorf("%s: %s %s: %w", c.name, req.Method, req.URL.Path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		defer cancel()
		defer func() { _ = resp.Body.Close() }()
		head, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<10))
		return nil, &StatusError{Service: c.name, Status: resp.StatusCode, Body: strings.TrimSpace(string(head))}
	}
	resp.Body = cancelOnClose{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

// Stream sends req without the client's timeout, for long responses such as SSE:
// only ctx (the caller's request) bounds it. The caller closes the body.
func (c *Client) Stream(req *http.Request) (*http.Response, error) {
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %s %s: %w", c.name, req.Method, req.URL.Path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		defer func() { _ = resp.Body.Close() }()
		head, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<10))
		return nil, &StatusError{Service: c.name, Status: resp.StatusCode, Body: strings.TrimSpace(string(head))}
	}
	return resp, nil
}

// JSON sends in (nil = no body) as JSON and decodes the response into out (nil = ignore).
func (c *Client) JSON(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("%s: encode request: %w", c.name, err)
		}
		body = bytes.NewReader(b)
	}
	req, err := c.NewRequest(ctx, method, path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	b, err := io.ReadAll(io.LimitReader(resp.Body, c.max+1))
	if err != nil {
		return fmt.Errorf("%s: read response: %w", c.name, err)
	}
	if int64(len(b)) > c.max {
		return fmt.Errorf("%s: %w (limit %d bytes)", c.name, ErrTooLarge, c.max)
	}
	if out == nil || len(b) == 0 {
		return nil
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("%s: decode response: %w", c.name, err)
	}
	return nil
}

func (c *Client) resolve(path string) (string, error) {
	u, err := url.Parse(path)
	if err != nil {
		return "", fmt.Errorf("%s: invalid path %q: %w", c.name, path, err)
	}
	if u.IsAbs() {
		return u.String(), nil
	}
	if c.base == nil {
		return "", fmt.Errorf("%s: relative path %q without BaseURL", c.name, path)
	}
	// Join instead of ResolveReference, so a base of "http://x/api" keeps its "/api".
	return c.base.JoinPath(u.Path).String() + query(u), nil
}

func query(u *url.URL) string {
	if u.RawQuery == "" {
		return ""
	}
	return "?" + u.RawQuery
}

// cancelOnClose releases the call's timeout when the caller closes the body.
type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c cancelOnClose) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}

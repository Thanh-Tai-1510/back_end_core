package config

import (
	"slices"
	"strings"
	"testing"
)

// setRequired sets the minimum valid environment; each test then breaks one thing.
// t.Setenv restores the original values when the test ends.
func setRequired(t *testing.T) {
	t.Helper()
	t.Setenv("APP_ENV", "dev")
	t.Setenv("PG_USER", "app")
	t.Setenv("PG_HOST", "localhost")
	t.Setenv("PG_DATABASE", "app")
	t.Setenv("PG_SSLMODE", "disable")
	t.Setenv("TRUSTED_PROXIES", "")
	t.Setenv("CORS_ALLOWED_ORIGINS", "")
	// Optional settings are cleared so a developer's shell cannot change the result.
	for _, k := range []string{"HTTP_PORT", "METRICS_PORT", "APP_TIMEZONE", "PG_SCHEMA", "REDIS_URL",
		"STORAGE_DRIVER", "STORAGE_LOCAL_DIR", "SESSION_COOKIE_NAME", "DELEGATION_PRIVATE_KEY",
		"DELEGATION_KEY_ID", "DELEGATION_ISSUER", "DELEGATION_TTL", "WORKER_CONCURRENCY"} {
		t.Setenv(k, "")
	}
}

func TestLoadValid(t *testing.T) {
	setRequired(t)
	t.Setenv("CORS_ALLOWED_ORIGINS", " http://a.test , ,http://b.test")
	t.Setenv("TRUSTED_PROXIES", "10.0.0.1,172.16.0.0/12")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !slices.Equal(cfg.App.CORSAllowedOrigins, []string{"http://a.test", "http://b.test"}) {
		t.Errorf("CORS origins = %q", cfg.App.CORSAllowedOrigins)
	}
	if len(cfg.App.TrustedProxies) != 2 {
		t.Errorf("trusted proxies = %q", cfg.App.TrustedProxies)
	}
}

func TestLoadRejectsBadConfig(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		value   string
		wantErr string
	}{
		{"missing host", "PG_HOST", "", "PG_HOST"},
		{"missing user", "PG_USER", "", "PG_USER"},
		{"unknown env", "APP_ENV", "staging", "APP_ENV"},
		{"bad sslmode", "PG_SSLMODE", "on", "PG_SSLMODE"},
		{"bad proxy", "TRUSTED_PROXIES", "nginx.local", "TRUSTED_PROXIES"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setRequired(t)
			t.Setenv(tt.key, tt.value)

			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("got %v, want an error mentioning %s", err, tt.wantErr)
			}
		})
	}
}

// TestLoadRejectsUnsafeProd: each case starts from a valid prod config and breaks one thing.
func TestLoadRejectsUnsafeProd(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		value   string
		wantErr string
	}{
		{"weak sslmode", "PG_SSLMODE", "prefer", "PG_SSLMODE"},
		{"cors wildcard", "CORS_ALLOWED_ORIGINS", "*", "CORS_ALLOWED_ORIGINS"},
		{"bad max conns", "PG_MAX_CONNS", "0", "PG_MAX_CONNS"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setRequired(t)
			t.Setenv("APP_ENV", "prod")
			t.Setenv("PG_SSLMODE", "require") // setRequired uses "disable", which prod rejects
			t.Setenv(tt.key, tt.value)

			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("got %v, want an error mentioning %s", err, tt.wantErr)
			}
		})
	}
}

func TestLoadPlatformSettings(t *testing.T) {
	setRequired(t)
	t.Setenv("PG_SCHEMA", "web_app, llm ,public")
	t.Setenv("REDIS_URL", "redis://localhost:6379/0")
	t.Setenv("METRICS_PORT", "9090")
	// base64 of a 32-byte seed (all zero bytes): a valid key shape, never a real key.
	t.Setenv("DELEGATION_PRIVATE_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	t.Setenv("DELEGATION_TTL", "2m")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.App.Location.String() != "Asia/Ho_Chi_Minh" {
		t.Errorf("default time zone = %s", cfg.App.Location)
	}
	if !slices.Equal(cfg.DB.PGSearchPath, []string{"web_app", "llm", "public"}) {
		t.Errorf("search path = %q", cfg.DB.PGSearchPath)
	}
	if !cfg.Redis.Enabled() || cfg.App.MetricsPort != "9090" {
		t.Errorf("redis/metrics not loaded: %+v %q", cfg.Redis, cfg.App.MetricsPort)
	}
	if cfg.Delegation.PrivateKey == nil || cfg.Delegation.TTL.Minutes() != 2 || cfg.Delegation.KeyID != "k1" {
		t.Errorf("delegation = kid %q ttl %v key set %v", cfg.Delegation.KeyID, cfg.Delegation.TTL, cfg.Delegation.PrivateKey != nil)
	}
	if cfg.Storage.Driver != "local" || !strings.HasSuffix(strings.ReplaceAll(cfg.Storage.LocalDir, "\\", "/"), "data/files") {
		t.Errorf("storage = %+v", cfg.Storage)
	}
	if cfg.Worker.Concurrency != 10 || cfg.Auth.SessionCookieName != "session" {
		t.Errorf("worker/auth defaults = %d %q", cfg.Worker.Concurrency, cfg.Auth.SessionCookieName)
	}
}

func TestLoadRejectsBadPlatformSettings(t *testing.T) {
	tests := []struct{ key, value string }{
		{"APP_TIMEZONE", "Mars/Olympus"},
		{"PG_SCHEMA", "public;drop"},
		{"PG_SCHEMA", "Web_App"},
		{"REDIS_URL", "http://localhost:6379"},
		{"METRICS_PORT", "8765"}, // same as HTTP_PORT
		{"METRICS_PORT", "70000"},
		{"STORAGE_DRIVER", "s3"},
		{"SESSION_COOKIE_NAME", "bad name"},
		{"DELEGATION_PRIVATE_KEY", "c2hvcnQ="},
		{"DELEGATION_TTL", "1h"},
		{"WORKER_CONCURRENCY", "0"},
	}
	for _, tt := range tests {
		t.Run(tt.key+"="+tt.value, func(t *testing.T) {
			setRequired(t)
			t.Setenv(tt.key, tt.value)
			_, err := Load()
			if err == nil {
				t.Fatal("expected an error")
			}
			if tt.key == "DELEGATION_PRIVATE_KEY" && strings.Contains(err.Error(), tt.value) {
				t.Error("error message echoes the private key")
			}
		})
	}
}

func TestProdRequiresTLSForRemoteRedis(t *testing.T) {
	setRequired(t)
	t.Setenv("APP_ENV", "prod")
	t.Setenv("PG_SSLMODE", "require")
	t.Setenv("REDIS_URL", "redis://:secret@cache.example.com:6379/0")
	_, err := Load()
	if err == nil {
		t.Fatal("plain redis:// to a public host accepted in prod")
	}
	if strings.Contains(err.Error(), "secret") {
		t.Error("error message echoes the Redis password")
	}
	t.Setenv("REDIS_URL", "redis://10.0.0.5:6379/0")
	if _, err := Load(); err != nil {
		t.Errorf("private-network Redis rejected: %v", err)
	}
}

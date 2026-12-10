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

// Package config loads and validates all settings that come from the environment.
// It is read once at startup; changing a value means restarting the server.
// Runtime-changeable values live in the database (settings module), never here.
package config

import (
	"fmt"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

// App holds application-level settings.
type App struct {
	Env      string // always "dev" or "prod" after Load()
	HTTPPort string

	// CORSAllowedOrigins lists browser origins allowed to call the API.
	// Empty disables CORS (fine for server-to-server callers like n8n); "*" allows any origin (dev only).
	CORSAllowedOrigins []string

	// TrustedProxies lists proxy IPs/CIDRs (nginx, load balancer) whose X-Forwarded-For
	// header is believed. Empty means trust none: the client IP is the TCP peer address.
	TrustedProxies []string
}

// DB holds PostgreSQL connection settings.
type DB struct {
	PGUser     string
	PGPassword string
	PGHost     string
	PGPort     string
	PGDatabase string
	PGSchema   string
	PGSSLMode  string

	// PGMaxConns caps the pool size of ONE app instance. Keep
	// (instances × PGMaxConns) below PostgreSQL's max_connections (default 100).
	PGMaxConns int32
}

// Config is the full application configuration.
type Config struct {
	App App
	DB  DB
}

// sslModes are the values pgx accepts for sslmode.
var sslModes = []string{"disable", "allow", "prefer", "require", "verify-ca", "verify-full"}

// weakSSLModes either never encrypt or silently fall back to plaintext, and none of
// them verify the server certificate. Prod refuses them (see validateProd).
var weakSSLModes = []string{"disable", "allow", "prefer"}

// maxPoolConns is a sanity ceiling: a value above it is almost certainly a typo.
const maxPoolConns = 1000

// getEnv returns the value of key, or fallback when it is unset or empty.
func getEnv(key, fallback string) string {
	v := os.Getenv(key)
	if v != "" {
		return v
	}
	return fallback
}

// getList splits a comma-separated variable ("a, b,,c" → [a b c]), dropping empty items.
func getList(key string) []string {
	var out []string
	for _, item := range strings.Split(os.Getenv(key), ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// getPositiveInt reads key as an integer > 0, or returns fallback when it is unset.
// A non-numeric or non-positive value fails startup instead of being ignored.
func getPositiveInt(key string, fallback int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid %s %q: must be a positive integer", key, raw)
	}
	return n, nil
}

// parseEnv normalizes APP_ENV to exactly "dev" or "prod".
// Unknown values fail fast so prod never silently runs as dev (exposing swagger).
func parseEnv(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "dev", "develop", "development":
		return "dev", nil
	case "prod", "production":
		return "prod", nil
	default:
		return "", fmt.Errorf("invalid APP_ENV %q: must be dev or prod", raw)
	}
}

// validateProxies checks every entry is an IP or a CIDR, so a typo fails at startup
// instead of silently trusting (or not trusting) the wrong proxy.
func validateProxies(proxies []string) error {
	for _, p := range proxies {
		if net.ParseIP(p) != nil {
			continue
		}
		if _, _, err := net.ParseCIDR(p); err != nil {
			return fmt.Errorf("invalid TRUSTED_PROXIES entry %q: must be an IP or CIDR", p)
		}
	}
	return nil
}

// validateProd rejects settings that are fine on a laptop but unsafe in production.
// Failing at startup is deliberate: a misconfigured prod must not boot "mostly working".
func validateProd(cfg *Config) error {
	if !cfg.App.IsProd() {
		return nil
	}
	if slices.Contains(weakSSLModes, cfg.DB.PGSSLMode) {
		return fmt.Errorf("PG_SSLMODE %q is not allowed in prod: use require, verify-ca or verify-full", cfg.DB.PGSSLMode)
	}
	if slices.Contains(cfg.App.CORSAllowedOrigins, "*") {
		return fmt.Errorf(`CORS_ALLOWED_ORIGINS="*" is not allowed in prod: list the real browser origins`)
	}
	return nil
}

// IsProd reports whether the app runs in production.
// Every other package asks through this method instead of comparing strings.
func (a App) IsProd() bool { return a.Env == "prod" }

// Load reads .env (if present) and environment variables, then validates them.
// Real environment variables take precedence over .env.
func Load() (*Config, error) {
	_ = godotenv.Load() // a missing .env is fine: prod injects real env vars

	env, err := parseEnv(getEnv("APP_ENV", "dev"))
	if err != nil {
		return nil, err
	}

	maxConns, err := getPositiveInt("PG_MAX_CONNS", 10)
	if err != nil {
		return nil, err
	}
	if maxConns > maxPoolConns {
		return nil, fmt.Errorf("invalid PG_MAX_CONNS %d: must be at most %d", maxConns, maxPoolConns)
	}

	cfg := &Config{
		App: App{
			Env:                env,
			HTTPPort:           getEnv("HTTP_PORT", "8765"),
			CORSAllowedOrigins: getList("CORS_ALLOWED_ORIGINS"),
			TrustedProxies:     getList("TRUSTED_PROXIES"),
		},
		DB: DB{
			PGUser:     os.Getenv("PG_USER"),
			PGPassword: os.Getenv("PG_PASSWORD"),
			PGHost:     os.Getenv("PG_HOST"),
			PGPort:     getEnv("PG_PORT", "5432"),
			PGDatabase: os.Getenv("PG_DATABASE"),
			PGSchema:   getEnv("PG_SCHEMA", "public"),
			// "prefer" keeps local setups working; validateProd forbids it in prod.
			PGSSLMode: getEnv("PG_SSLMODE", "prefer"),
			// Safe: maxConns is checked to be within 1..maxPoolConns above.
			PGMaxConns: int32(maxConns),
		},
	}

	// Without PG_HOST pgx silently tries localhost / a unix socket, which gives confusing errors.
	if cfg.DB.PGUser == "" || cfg.DB.PGHost == "" || cfg.DB.PGDatabase == "" {
		return nil, fmt.Errorf("missing PG_USER, PG_HOST or PG_DATABASE in environment")
	}
	if !slices.Contains(sslModes, cfg.DB.PGSSLMode) {
		return nil, fmt.Errorf("invalid PG_SSLMODE %q: must be one of %s", cfg.DB.PGSSLMode, strings.Join(sslModes, ", "))
	}
	if err := validateProxies(cfg.App.TrustedProxies); err != nil {
		return nil, err
	}
	if err := validateProd(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

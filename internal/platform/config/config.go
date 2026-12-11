// Package config loads and validates all settings that come from the environment.
// It is read once at startup; changing a value means restarting the server.
// Runtime-changeable values live in the database (settings module), never here.
package config

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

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

	// Location is the time zone of the process and of every DB connection
	// (APP_TIMEZONE, default Asia/Ho_Chi_Minh). Timestamps are written with its offset.
	Location *time.Location

	// MetricsPort serves /metrics on its own listener, so Prometheus data never
	// shares the public port. Empty disables metrics.
	MetricsPort string
}

// DB holds PostgreSQL connection settings.
type DB struct {
	PGUser     string
	PGPassword string
	PGHost     string
	PGPort     string
	PGDatabase string
	// PGSearchPath is the search_path of every connection, e.g. [web_app llm public].
	// Unqualified table names resolve to the first schema that has them.
	PGSearchPath []string
	PGSSLMode    string

	// PGMaxConns caps the pool size of ONE app instance. Keep
	// (instances × PGMaxConns) below PostgreSQL's max_connections (default 100).
	PGMaxConns int32
}

// Redis holds the cache / rate limit / pub-sub connection. Redis is optional:
// with REDIS_URL empty the app runs on in-memory fallbacks (single instance only).
type Redis struct {
	URL string // redis://[:password@]host:6379/0 or rediss:// for TLS
}

// Enabled reports whether a Redis server is configured.
func (r Redis) Enabled() bool { return r.URL != "" }

// Storage selects where uploaded and generated files live.
type Storage struct {
	Driver   string // "local" for now; an S3/R2 driver is added when the app runs on several servers
	LocalDir string // root folder of the local driver; shared by api and worker
}

// Auth holds settings of the access-control layer.
type Auth struct {
	// SessionCookieName is the cookie the web client sends its session token in.
	SessionCookieName string
}

// Delegation holds the key that signs short-lived tokens for agents and n8n.
type Delegation struct {
	// PrivateKey is nil when DELEGATION_PRIVATE_KEY is unset: internal routes then accept
	// integration API keys only, and no delegation token can be issued.
	PrivateKey ed25519.PrivateKey
	KeyID      string
	Issuer     string
	TTL        time.Duration
}

// Worker holds settings of cmd/worker.
type Worker struct {
	Concurrency int // jobs run at the same time by one worker process
}

// Config is the full application configuration.
type Config struct {
	App        App
	DB         DB
	Redis      Redis
	Storage    Storage
	Auth       Auth
	Delegation Delegation
	Worker     Worker
}

// sslModes are the values pgx accepts for sslmode.
var sslModes = []string{"disable", "allow", "prefer", "require", "verify-ca", "verify-full"}

// weakSSLModes either never encrypt or silently fall back to plaintext, and none of
// them verify the server certificate. Prod refuses them (see validateProd).
var weakSSLModes = []string{"disable", "allow", "prefer"}

// maxPoolConns is a sanity ceiling: a value above it is almost certainly a typo.
const maxPoolConns = 1000

// maxDelegationTTL caps delegation tokens: they are bearer credentials handed to other
// services, so a leaked one must expire quickly.
const maxDelegationTTL = 5 * time.Minute

// schemaNameRe guards PG_SCHEMA: each name ends up in the search_path parameter.
var schemaNameRe = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// cookieNameRe is the RFC 6265 token charset, minus characters that need care.
var cookieNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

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
	if cfg.Redis.URL != "" && strings.HasPrefix(cfg.Redis.URL, "redis://") && !isLocalRedis(cfg.Redis.URL) {
		return fmt.Errorf("REDIS_URL must use rediss:// (TLS) in prod unless Redis runs on the same host or private network")
	}
	return nil
}

// getListOr is getList with a default for an unset or empty variable.
func getListOr(key, fallback string) []string {
	if l := getList(key); len(l) > 0 {
		return l
	}
	return []string{fallback}
}

// validatePort accepts an empty value (feature off) or a TCP port number.
func validatePort(key, v string) error {
	if v == "" {
		return nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("invalid %s %q: must be a port number", key, v)
	}
	return nil
}

// loadDelegation reads the Ed25519 signing key for delegation tokens.
// DELEGATION_PRIVATE_KEY is the base64 (std or URL) encoding of the 32-byte seed;
// generate one with: go run ./cmd/keygen
func loadDelegation() (Delegation, error) {
	d := Delegation{
		KeyID:  getEnv("DELEGATION_KEY_ID", "k1"),
		Issuer: getEnv("DELEGATION_ISSUER", "back_end_core"),
	}
	ttl, err := time.ParseDuration(getEnv("DELEGATION_TTL", "5m"))
	if err != nil || ttl <= 0 || ttl > maxDelegationTTL {
		return d, fmt.Errorf("invalid DELEGATION_TTL: must be a duration between 1s and %s", maxDelegationTTL)
	}
	d.TTL = ttl

	raw := strings.TrimSpace(os.Getenv("DELEGATION_PRIVATE_KEY"))
	if raw == "" {
		return d, nil
	}
	seed, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		seed, err = base64.RawURLEncoding.DecodeString(strings.TrimRight(raw, "="))
	}
	// Never echo the value: it is a private key.
	if err != nil || len(seed) != ed25519.SeedSize {
		return d, fmt.Errorf("invalid DELEGATION_PRIVATE_KEY: must be base64 of a %d-byte Ed25519 seed", ed25519.SeedSize)
	}
	d.PrivateKey = ed25519.NewKeyFromSeed(seed)
	return d, nil
}

// isLocalRedis reports whether a plain redis:// URL points at a loopback or private
// address (e.g. the Docker network), where TLS adds little.
func isLocalRedis(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate()
	}
	// A bare service name ("redis") only resolves inside a private Docker/compose network.
	return !strings.Contains(host, ".")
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

	loc, err := time.LoadLocation(getEnv("APP_TIMEZONE", "Asia/Ho_Chi_Minh"))
	if err != nil {
		return nil, fmt.Errorf("invalid APP_TIMEZONE: %w", err)
	}

	workerConc, err := getPositiveInt("WORKER_CONCURRENCY", 10)
	if err != nil {
		return nil, err
	}

	delegation, err := loadDelegation()
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		App: App{
			Env:                env,
			HTTPPort:           getEnv("HTTP_PORT", "8765"),
			CORSAllowedOrigins: getList("CORS_ALLOWED_ORIGINS"),
			TrustedProxies:     getList("TRUSTED_PROXIES"),
			Location:           loc,
			MetricsPort:        os.Getenv("METRICS_PORT"),
		},
		DB: DB{
			PGUser:       os.Getenv("PG_USER"),
			PGPassword:   os.Getenv("PG_PASSWORD"),
			PGHost:       os.Getenv("PG_HOST"),
			PGPort:       getEnv("PG_PORT", "5432"),
			PGDatabase:   os.Getenv("PG_DATABASE"),
			PGSearchPath: getListOr("PG_SCHEMA", "public"),
			// "prefer" keeps local setups working; validateProd forbids it in prod.
			PGSSLMode: getEnv("PG_SSLMODE", "prefer"),
			// Safe: maxConns is checked to be within 1..maxPoolConns above.
			PGMaxConns: int32(maxConns),
		},
		Redis: Redis{URL: os.Getenv("REDIS_URL")},
		Storage: Storage{
			Driver:   getEnv("STORAGE_DRIVER", "local"),
			LocalDir: getEnv("STORAGE_LOCAL_DIR", "./data/files"),
		},
		Auth: Auth{
			SessionCookieName: getEnv("SESSION_COOKIE_NAME", "session"),
		},
		Delegation: delegation,
		Worker:     Worker{Concurrency: workerConc},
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
	for _, schema := range cfg.DB.PGSearchPath {
		if !schemaNameRe.MatchString(schema) {
			return nil, fmt.Errorf("invalid PG_SCHEMA entry %q: use lowercase letters, digits and _", schema)
		}
	}
	if err := validatePort("METRICS_PORT", cfg.App.MetricsPort); err != nil {
		return nil, err
	}
	if cfg.App.MetricsPort != "" && cfg.App.MetricsPort == cfg.App.HTTPPort {
		return nil, fmt.Errorf("METRICS_PORT must differ from HTTP_PORT: metrics must not be public")
	}
	if cfg.Redis.URL != "" {
		u, err := url.Parse(cfg.Redis.URL)
		if err != nil || (u.Scheme != "redis" && u.Scheme != "rediss") || u.Host == "" {
			// Never echo the URL: it may hold the Redis password.
			return nil, fmt.Errorf("invalid REDIS_URL: must be a redis:// or rediss:// URL with a host")
		}
	}
	if cfg.Storage.Driver != "local" {
		return nil, fmt.Errorf("invalid STORAGE_DRIVER %q: only local is supported", cfg.Storage.Driver)
	}
	if cfg.Storage.LocalDir, err = filepath.Abs(cfg.Storage.LocalDir); err != nil {
		return nil, fmt.Errorf("invalid STORAGE_LOCAL_DIR: %w", err)
	}
	if !cookieNameRe.MatchString(cfg.Auth.SessionCookieName) {
		return nil, fmt.Errorf("invalid SESSION_COOKIE_NAME %q", cfg.Auth.SessionCookieName)
	}
	if err := validateProd(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

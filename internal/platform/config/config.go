package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/joho/godotenv"
)

// App holds application-level settings.
type App struct {
	Env      string // always "dev" or "prod" after Load()
	HTTPPort string
}

// DB holds PostgreSQL connection settings.
type DB struct {
	PGUser     string
	PGPassword string
	PGHost     string
	PGPort     string
	PGDatabase string
	PGSchema   string
}

// Config is the full application configuration.
type Config struct {
	App App
	DB  DB
}

// getEnv returns the value of key, or fallback when it is unset or empty.
func getEnv(key, fallback string) string {
	v := os.Getenv(key)
	if v != "" {
		return v
	}
	return fallback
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
		return "", fmt.Errorf("APP_ENV không hợp lệ: %q (chỉ nhận dev hoặc prod)", raw)
	}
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

	cfg := &Config{
		App: App{
			Env:      env,
			HTTPPort: getEnv("HTTP_PORT", "8765"),
		},
		DB: DB{
			PGUser:     os.Getenv("PG_USER"),
			PGPassword: os.Getenv("PG_PASSWORD"),
			PGHost:     os.Getenv("PG_HOST"),
			PGPort:     getEnv("PG_PORT", "5445"),
			PGDatabase: os.Getenv("PG_DATABASE"),
			PGSchema:   getEnv("PG_SCHEMA", "public"),
		},
	}

	if cfg.DB.PGUser == "" || cfg.DB.PGDatabase == "" {
		return nil, fmt.Errorf("thiếu PG_USER hoặc PG_DATABASE trong .env")
	}
	return cfg, nil
}

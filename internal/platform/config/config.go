package config

import (
	"fmt"
	"os"

	"github.com/joho/godotenv"
)

type App struct {
	Env      string
	HTTPPort string
}
type DB struct {
	PGUser     string
	PGPassword string
	PGHost     string
	PGPort     string
	PGDatabase string
	PGSchema   string
}

type Config struct {
	App App
	DB  DB
}

func getEnv(key, fallback string) string {
	v := os.Getenv(key)
	if v != "" {
		return v
	}
	return fallback
}

func Load() (*Config, error) {
	_ = godotenv.Load()

	cfg := &Config{
		App: App{
			Env:      getEnv("APP_ENV", "dev"),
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

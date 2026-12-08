package logger

import (
	"log/slog"
	"os"
)

// New returns a JSON logger at Info level in prod (for log collectors)
// and a human-readable text logger at Debug level otherwise.
// It takes a bool so the logger never has to interpret APP_ENV itself.
func New(isProd bool) *slog.Logger {
	if isProd {
		return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

package logging

import (
	"log/slog"
	"os"

	"github.com/anxhukumar/reattempt-ai/internal/config"
)

// NewLogger creates a new logger.
func NewLogger(cfg *config.Config) *slog.Logger {

	level := slog.LevelDebug // Keep the minimum level of logs at debug by default.
	addSource := true        // This ensures that the logs also contains context about code.

	// If the application is running in production.
	if cfg.IsProduction {
		level = slog.LevelInfo
		addSource = false
	}

	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level:     level,
		AddSource: addSource,
	})

	return slog.New(handler)
}

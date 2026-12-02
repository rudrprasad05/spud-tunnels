package agent

import (
	"context"
	"log/slog"
)

func Run(ctx context.Context, logger *slog.Logger, name, version, environment string) {
	logger.Info("agent started", "name", name, "version", version, "environment", environment)
	<-ctx.Done()
	logger.Info("agent stopped", "name", name)
}

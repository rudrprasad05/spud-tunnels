package agent

import (
	"context"
	"log/slog"
	"time"

	"github.com/spud/spudshell/internal/network"
)

func Run(ctx context.Context, logger *slog.Logger, name, version, environment string) {
	logger.Info("agent started", "name", name, "version", version, "environment", environment)
	if id, err := network.Load(network.StateDir()); err == nil {
		logger.Info("cached network state loaded", "device_id", id.DeviceID, "network", id.Membership.NetworkName, "revision", id.Membership.Revision)
	} else {
		logger.Warn("network is not initialized", "reason", err.Error())
	}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			logger.Debug("network heartbeat", "state", "cached")
		case <-ctx.Done():
			logger.Info("agent stopped", "name", name)
			return
		}
	}
}

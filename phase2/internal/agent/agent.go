package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/spud/spudshell/phase2/internal/management"
	"github.com/spud/spudshell/phase2/internal/network"
)

const heartbeatInterval = 15 * time.Second

func Run(ctx context.Context, logger *slog.Logger, name, version, environment string) error {
	stateDir := network.StateDir()
	id, err := network.Load(stateDir)
	if err != nil {
		return fmt.Errorf("network is not initialized in %s: %w", stateDir, err)
	}
	changed, err := network.EnsureTunnelKey(id)
	if err != nil {
		return fmt.Errorf("prepare WireGuard identity: %w", err)
	}
	if changed {
		if err := network.Save(stateDir, id); err != nil {
			return fmt.Errorf("persist upgraded tunnel identity: %w", err)
		}
	}
	interfaceName := envOr("SPUDSHELL_INTERFACE", "spud0")
	port, err := strconv.Atoi(envOr("SPUDSHELL_WG_PORT", "51820"))
	if err != nil {
		return errors.New("SPUDSHELL_WG_PORT must be a valid port number")
	}
	manager, err := network.NewTunnelManager(stateDir, interfaceName, port)
	if err != nil {
		return err
	}
	status := network.RuntimeStatus{Interface: interfaceName, Peers: map[string]network.PeerRuntime{}}
	networkReady := true
	if err := manager.EnsureLocal(ctx, id); err != nil {
		networkReady = false
		status.Local = network.PeerRuntime{State: "error", Path: "none", Error: err.Error()}
		_ = network.SaveRuntime(stateDir, status)
		logger.Warn("network data plane unavailable; management heartbeat will continue", "error", err)
	}
	if networkReady {
		status.Local = network.PeerRuntime{State: "connected", Path: "local"}
	}
	if err := network.SaveRuntime(stateDir, status); err != nil {
		return fmt.Errorf("persist runtime status: %w", err)
	}
	if networkReady {
		if cachedPresence, err := network.LoadPresence(stateDir); err == nil {
			if err := manager.ConfigurePeers(ctx, id, cachedPresence); err != nil {
				return fmt.Errorf("restore cached peer configuration: %w", err)
			}
		}
	}
	logger.Info("agent management telemetry enabled", "name", name, "version", version, "environment", environment, "interface", interfaceName, "overlay", localOverlay(id), "listen_port", port, "heartbeat_interval", heartbeatInterval)

	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := manager.Cleanup(cleanupCtx); err != nil {
			logger.Error("tunnel cleanup failed", "error", err)
			status.Local = network.PeerRuntime{State: "error", Path: "none", Error: err.Error()}
		} else {
			status.Local = network.PeerRuntime{State: "stopped", Path: "none"}
		}
		status.Peers = map[string]network.PeerRuntime{}
		if err := network.SaveRuntime(stateDir, status); err != nil {
			logger.Error("persist stopped runtime status", "error", err)
		}
	}()

	sync := func() {
		telemetry, telemetryErr := management.Collect(version, localOverlay(id))
		if telemetryErr == nil {
			_ = management.SaveTelemetry(stateDir, telemetry)
		} else {
			logger.Warn("telemetry collection incomplete", "error", telemetryErr)
		}
		if err := synchronize(ctx, logger, manager, id, port, version, telemetry, &status); err != nil {
			logger.Error("network synchronization failed", "error", err)
			status.Local.Error = err.Error()
			_ = network.SaveRuntime(stateDir, status)
		}
	}
	sync()
	ticker := time.NewTicker(heartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			sync()
		case <-ctx.Done():
			logger.Info("agent stopped", "name", name)
			return nil
		}
	}
}

func synchronize(ctx context.Context, logger *slog.Logger, manager *network.TunnelManager, id *network.Identity, port int, version string, telemetry management.Telemetry, status *network.RuntimeStatus) error {
	publicKey, err := network.TunnelPublicKey(id.TunnelKey)
	if err != nil {
		return err
	}
	heartbeat, err := network.NewHeartbeat(id, publicKey, port, time.Now())
	if err != nil {
		return err
	}
	heartbeat.AgentVersion = version
	heartbeat.Telemetry, _ = json.Marshal(telemetry)
	if err := network.SignHeartbeat(&heartbeat, id); err != nil {
		return err
	}
	var response network.HeartbeatResponse
	if err := postJSON(ctx, id.ControlURL+"/v1/heartbeat", heartbeat, &response); err != nil {
		return fmt.Errorf("coordination heartbeat: %w", err)
	}
	if response.Membership.NetworkID != id.NetworkID {
		return errors.New("coordination returned membership for another network")
	}
	if err := network.VerifyMembership(response.Membership); err != nil {
		return fmt.Errorf("coordination returned invalid membership: %w", err)
	}
	for _, action := range response.Actions {
		if action.DeviceID == id.DeviceID {
			if err := network.VerifyAction(action, id.OwnerKey, time.Now()); err != nil {
				logger.Warn("rejected unauthorized device action", "action_id", action.ID, "reason", err.Error())
				continue
			}
			result := management.ExecuteAction(management.Action(action.Action))
			logger.Info("device action processed", "action_id", action.ID, "action", action.Action, "status", result.Status)
		}
	}
	if response.Membership.Revision > id.Membership.Revision ||
		(response.Membership.Revision == id.Membership.Revision && len(response.Membership.Devices) > len(id.Membership.Devices)) {
		id.Membership = response.Membership
		if changed, err := network.EnsureTunnelKey(id); err != nil {
			return err
		} else if changed {
			logger.Info("restored local tunnel key into refreshed membership")
		}
		if err := network.Save(network.StateDir(), id); err != nil {
			return fmt.Errorf("persist refreshed membership: %w", err)
		}
	}
	presence := make(map[string]network.PeerPresence, len(response.Peers))
	for _, peer := range response.Peers {
		presence[peer.DeviceID] = peer
	}
	if err := network.SavePresence(network.StateDir(), presence); err != nil {
		return fmt.Errorf("persist peer endpoint cache: %w", err)
	}
	if err := manager.ConfigurePeers(ctx, id, presence); err != nil {
		return err
	}
	handshakes, err := manager.LatestHandshakes(ctx)
	if err != nil {
		return fmt.Errorf("read WireGuard handshake state: %w", err)
	}
	status.Local = network.PeerRuntime{State: "connected", Path: "local"}
	status.Peers = map[string]network.PeerRuntime{}
	now := time.Now()
	for _, device := range id.Membership.Devices {
		if device.ID == id.DeviceID || device.Revoked {
			continue
		}
		peerPresence := presence[device.ID]
		peer := network.PeerRuntime{State: "waiting_for_endpoint", Path: "unknown", Endpoint: peerPresence.Endpoint}
		key := peerPresence.TunnelPublicKey
		if key == "" {
			key = device.TunnelPublicKey
		}
		if peerPresence.Endpoint != "" && key != "" {
			peer.State, peer.Path = "connecting", "direct"
			if handshake, ok := handshakes[key]; ok {
				peer.LastHandshake = handshake.Format(time.RFC3339Nano)
				if now.Sub(handshake) <= 2*heartbeatInterval {
					peer.State = "connected"
				}
			}
		}
		status.Peers[device.ID] = peer
	}
	status.Local.Error = ""
	return network.SaveRuntime(network.StateDir(), *status)
}

func postJSON(ctx context.Context, url string, body, result any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 10 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var payload struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(res.Body).Decode(&payload)
		if payload.Error == "" {
			payload.Error = res.Status
		}
		return errors.New(payload.Error)
	}
	return json.NewDecoder(res.Body).Decode(result)
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func localOverlay(id *network.Identity) string {
	for _, device := range id.Membership.Devices {
		if device.ID == id.DeviceID {
			return device.OverlayIP
		}
	}
	return "unknown"
}

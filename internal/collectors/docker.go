package collectors

import (
	"context"
	"errors"
	"time"

	"github.com/spud/spudshell/internal/helper"
)

// DockerContainer is DCK-002: monitoring only.
type DockerContainer struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Image        string   `json:"image"`
	State        string   `json:"state"`
	Status       string   `json:"status"`
	Health       string   `json:"health,omitempty"`
	RestartCount int      `json:"restartCount"`
	CPUPercent   *float64 `json:"cpuPercent"`
	MemoryBytes  *uint64  `json:"memoryBytes"`
	MemoryLimit  *uint64  `json:"memoryLimit,omitempty"`
	Ports        []string `json:"ports"`
}

type DockerSnapshot struct {
	Available  bool              `json:"available"`
	Reason     string            `json:"reason,omitempty"`
	Containers []DockerContainer `json:"containers"`
}

// Docker reads through the helper only (DCK-005): the agent has no socket access.
type Docker struct{}

func (Docker) Name() string             { return "docker" }
func (Docker) OptIn() string            { return "docker" }
func (Docker) Interval() time.Duration  { return 30 * time.Second }
func (Docker) Platform() (bool, string) { return Linux() }
func (Docker) Storage() Storage {
	return Storage{SeriesPrefixes: []string{"docker."}, SnapshotKinds: []string{"docker"}}
}

func (Docker) Collect(ctx context.Context, env *Env) error {
	now := env.Now().Unix()
	if env.Helper == nil || !env.Helper.Available() {
		return errors.New("the privileged helper is not running, so Docker cannot be read")
	}
	var pong map[string]any
	if err := env.Helper.Call(ctx, helper.OpDockerQuery, helper.DockerParams{Query: "ping"}, &pong); err != nil {
		return SaveSnapshot(ctx, env.DB, now, "docker", DockerSnapshot{Available: false, Reason: "The Docker daemon is not reachable on this host", Containers: []DockerContainer{}})
	}
	var list []helper.ContainerSummary
	if err := env.Helper.Call(ctx, helper.OpDockerQuery, helper.DockerParams{Query: "list"}, &list); err != nil {
		return err
	}
	snap := DockerSnapshot{Available: true, Containers: []DockerContainer{}}
	var pts []Point
	for i, c := range list {
		dc := DockerContainer{ID: c.ID, Name: c.Name, Image: c.Image, State: c.State, Status: c.Status, Health: c.Health, Ports: c.Ports}
		if c.State == "running" && i < 40 {
			var in helper.ContainerSummary
			if env.Helper.Call(ctx, helper.OpDockerQuery, helper.DockerParams{Query: "inspect", ID: c.ID}, &in) == nil {
				dc.RestartCount = in.RestartCount
				if in.Health != "" {
					dc.Health = in.Health
				}
			}
			var st helper.StatsSummary
			if env.Helper.Call(ctx, helper.OpDockerQuery, helper.DockerParams{Query: "stats", ID: c.ID}, &st) == nil {
				cpu, mem, lim := st.CPUPercent, st.MemoryBytes, st.MemoryLimit
				dc.CPUPercent, dc.MemoryBytes, dc.MemoryLimit = &cpu, &mem, &lim
				pts = append(pts, Point{"docker.cpu", c.Name, cpu}, Point{"docker.mem", c.Name, float64(mem)})
			}
		}
		snap.Containers = append(snap.Containers, dc)
	}
	if err := AddSeries(ctx, env.DB, now, pts); err != nil {
		return err
	}
	return SaveSnapshot(ctx, env.DB, now, "docker", snap)
}

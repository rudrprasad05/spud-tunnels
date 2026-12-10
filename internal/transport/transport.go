// Package transport defines how agents reach each other. Phase 1 has one
// implementation (tailscale); Phase 2 adds {kind:"spud"} without touching
// callers. Nothing outside this package tree may know about Tailscale.
package transport

import (
	"context"
	"errors"
	"net"
)

// Endpoint is a typed address stored in peer records. New kinds need no
// schema change.
type Endpoint struct {
	Kind    string `json:"kind"`
	Address string `json:"address"`
}

// Path describes how traffic to a peer travels.
type Path string

const (
	PathDirect  Path = "direct"
	PathRelayed Path = "relayed"
	PathOffline Path = "offline"
	PathUnknown Path = "unknown"
)

// Peer is what a transport needs to reach a device.
type Peer struct {
	ID        string
	Name      string
	Endpoints []Endpoint
}

// PeerInfo is the transport's own view of one peer.
type PeerInfo struct {
	Name      string   `json:"name"`
	Addresses []string `json:"addresses"`
	Path      Path     `json:"path"`
	Online    bool     `json:"online"`
	LastSeen  string   `json:"lastSeen,omitempty"`
	OS        string   `json:"os,omitempty"`
}

// Status is a transport-neutral status report (OSS-001).
type Status struct {
	Kind      string     `json:"kind"`
	Available bool       `json:"available"`
	Running   bool       `json:"running"`
	State     string     `json:"state"`
	Addresses []string   `json:"addresses"`
	DNSName   string     `json:"dnsName,omitempty"`
	Version   string     `json:"version,omitempty"`
	Error     string     `json:"error,omitempty"`
	Peers     []PeerInfo `json:"peers"`
}

// PeerTransport is the only way agent-to-agent traffic leaves the process.
type PeerTransport interface {
	Kind() string
	// DialContext connects to the peer, trying its endpoints of this kind.
	DialContext(ctx context.Context, p Peer) (net.Conn, error)
	// Path reports how this host currently reaches the peer.
	Path(ctx context.Context, p Peer) Path
	// Status reports the local transport's state.
	Status(ctx context.Context) Status
	// ListenAddresses lists the local addresses to bind (port is added by the
	// caller). An empty list means the transport is unavailable.
	ListenAddresses(ctx context.Context) ([]string, error)
	// BrowserCertificate obtains a CA-trusted certificate for the browser-facing
	// name, writing it under dir. It returns (certFile, keyFile, name).
	BrowserCertificate(ctx context.Context, dir string) (string, string, string, error)
}

var ErrNoEndpoint = errors.New("peer has no endpoint for this transport")

// Mux routes by endpoint kind, so Phase 2 can register a second transport.
type Mux struct{ byKind map[string]PeerTransport }

func NewMux(ts ...PeerTransport) *Mux {
	m := &Mux{byKind: map[string]PeerTransport{}}
	for _, t := range ts {
		m.byKind[t.Kind()] = t
	}
	return m
}

func (m *Mux) Transports() []PeerTransport {
	out := make([]PeerTransport, 0, len(m.byKind))
	for _, t := range m.byKind {
		out = append(out, t)
	}
	return out
}

func (m *Mux) DialContext(ctx context.Context, p Peer) (net.Conn, error) {
	var last error = ErrNoEndpoint
	for _, e := range p.Endpoints {
		t, ok := m.byKind[e.Kind]
		if !ok {
			continue
		}
		c, err := t.DialContext(ctx, Peer{ID: p.ID, Name: p.Name, Endpoints: []Endpoint{e}})
		if err == nil {
			return c, nil
		}
		last = err
	}
	return nil, last
}

func (m *Mux) Path(ctx context.Context, p Peer) Path {
	for _, e := range p.Endpoints {
		if t, ok := m.byKind[e.Kind]; ok {
			return t.Path(ctx, Peer{ID: p.ID, Name: p.Name, Endpoints: []Endpoint{e}})
		}
	}
	return PathUnknown
}

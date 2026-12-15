// Package fleet owns peer records, pairing, heartbeats and the hub's proxy.
package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/spud/spudshell/internal/audit"
	"github.com/spud/spudshell/internal/identity"
	"github.com/spud/spudshell/internal/records"
	"github.com/spud/spudshell/internal/store"
	"github.com/spud/spudshell/internal/transport"
	"github.com/spud/spudshell/internal/wol"
)

// PeerRecord is the fleet-shared record of one device.
type PeerRecord struct {
	ID        string               `json:"id"`
	Name      string               `json:"name"`
	PublicKey string               `json:"publicKey"`
	Endpoints []transport.Endpoint `json:"endpoints"`
	PairedAt  int64                `json:"pairedAt"`
	Removed   bool                 `json:"removed,omitempty"`
	// Icon is "" (initials), "preset:<name>" or a small data:image URL.
	Icon string `json:"icon,omitempty"`
	// LAN lists the device's wired/wireless LAN interfaces, published by the
	// device itself so others can wake it and pick it as a wake relay.
	LAN []wol.Iface `json:"lan,omitempty"`
	// WoL names the interface armed for Wake-on-LAN; empty when off.
	WoL string `json:"wol,omitempty"`
}

type Fleet struct {
	Self  *identity.Device
	DB    *store.DB
	Recs  *records.Store
	Audit *audit.Log
	Tr    *transport.Mux
	Now   func() time.Time
	// StateDir is where device.json lives (renames are persisted there).
	StateDir string
}

func New(self *identity.Device, db *store.DB, recs *records.Store, a *audit.Log, tr *transport.Mux) *Fleet {
	f := &Fleet{Self: self, DB: db, Recs: recs, Audit: a, Tr: tr, Now: time.Now}
	recs.Resolve = f.ResolveKey
	return f
}

// ResolveKey is the records.KeyResolver: self and non-removed peers.
func (f *Fleet) ResolveKey(id string) (string, bool) {
	if id == f.Self.ID {
		return f.Self.PublicKey, true
	}
	p, err := f.Peer(context.Background(), id)
	if err != nil || p.Removed {
		return "", false
	}
	return p.PublicKey, true
}

var ErrUnknownDevice = errors.New("unknown device")

func (f *Fleet) Peer(ctx context.Context, id string) (PeerRecord, error) {
	r, err := f.Recs.Get(ctx, records.KindPeer, id)
	if err != nil {
		if errors.Is(err, records.ErrNotFound) {
			return PeerRecord{}, ErrUnknownDevice
		}
		return PeerRecord{}, err
	}
	var p PeerRecord
	if err := json.Unmarshal(r.Value, &p); err != nil {
		return PeerRecord{}, err
	}
	return p, nil
}

// Peers returns every non-removed device, including this one, sorted by name.
func (f *Fleet) Peers(ctx context.Context) ([]PeerRecord, error) {
	rs, err := f.Recs.List(ctx, records.KindPeer)
	if err != nil {
		return nil, err
	}
	var out []PeerRecord
	for _, r := range rs {
		var p PeerRecord
		if json.Unmarshal(r.Value, &p) == nil && !p.Removed {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// PeerByKey finds a non-removed device by public key (mTLS pin check).
func (f *Fleet) PeerByKey(ctx context.Context, pub string) (PeerRecord, bool) {
	ps, _ := f.Peers(ctx)
	for _, p := range ps {
		if p.PublicKey == pub {
			return p, true
		}
	}
	return PeerRecord{}, false
}

// Others returns peers other than this device.
func (f *Fleet) Others(ctx context.Context) []PeerRecord {
	ps, _ := f.Peers(ctx)
	out := ps[:0:0]
	for _, p := range ps {
		if p.ID != f.Self.ID {
			out = append(out, p)
		}
	}
	return out
}

func (f *Fleet) Put(ctx context.Context, p PeerRecord) error {
	_, err := f.Recs.Put(ctx, records.KindPeer, p.ID, p)
	return err
}

// EnsureSelf creates or refreshes this device's own peer record.
func (f *Fleet) EnsureSelf(ctx context.Context, endpoints []transport.Endpoint) error {
	cur, err := f.Peer(ctx, f.Self.ID)
	rec := PeerRecord{ID: f.Self.ID, Name: f.Self.DisplayName, PublicKey: f.Self.PublicKey, Endpoints: endpoints, PairedAt: f.Now().Unix(), LAN: wol.Interfaces()}
	if err == nil {
		rec.PairedAt = cur.PairedAt
		rec.Icon = cur.Icon
		rec.WoL = cur.WoL
		if cur.Name == rec.Name && sameEndpoints(cur.Endpoints, rec.Endpoints) && sameLAN(cur.LAN, rec.LAN) && !cur.Removed {
			return nil
		}
	}
	return f.Put(ctx, rec)
}

// RefreshLAN republishes this device's LAN interfaces when they changed (a
// new DHCP subnet, a cable plugged in). Interfaces are only known while the
// device is awake, so the last published list is what wakes it.
func (f *Fleet) RefreshLAN(ctx context.Context) error {
	cur, err := f.Peer(ctx, f.Self.ID)
	if err != nil {
		return err
	}
	lan := wol.Interfaces()
	if sameLAN(cur.LAN, lan) || len(lan) == 0 {
		return nil
	}
	cur.LAN = lan
	return f.Put(ctx, cur)
}

// SetWoL records which interface is armed for Wake-on-LAN ("" = off).
func (f *Fleet) SetWoL(ctx context.Context, iface string) error {
	p, err := f.Peer(ctx, f.Self.ID)
	if err != nil {
		return err
	}
	if lan := wol.Interfaces(); len(lan) > 0 {
		p.LAN = lan
	}
	p.WoL = iface
	return f.Put(ctx, p)
}

func sameLAN(a, b []wol.Iface) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sameEndpoints(a, b []transport.Endpoint) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func validEndpoints(eps []transport.Endpoint) error {
	if len(eps) > 8 {
		return errors.New("too many endpoints")
	}
	for _, e := range eps {
		if e.Kind == "" || strings.TrimSpace(e.Address) == "" || len(e.Address) > 255 {
			return errors.New("each endpoint needs a kind and an address")
		}
	}
	return nil
}

// Rename changes a device's display name fleet-wide.
func (f *Fleet) Rename(ctx context.Context, id, name, actor string) error {
	if err := identity.ValidateName(name); err != nil {
		return err
	}
	p, err := f.Peer(ctx, id)
	if err != nil {
		return err
	}
	old := p.Name
	p.Name = strings.TrimSpace(name)
	if err := f.Put(ctx, p); err != nil {
		return err
	}
	if id == f.Self.ID {
		f.Self.DisplayName = p.Name
		_ = identity.Save(f.StateDir, f.Self)
	}
	f.Audit.Write(ctx, actor, "", "fleet.rename", id, "ok", fmt.Sprintf("%q -> %q", old, p.Name))
	return nil
}

// SetIcon changes a device's icon fleet-wide. An empty icon goes back to
// initials.
func (f *Fleet) SetIcon(ctx context.Context, id, icon, actor string) error {
	if err := ValidateIcon(icon); err != nil {
		return err
	}
	p, err := f.Peer(ctx, id)
	if err != nil {
		return err
	}
	if p.Icon == icon {
		return nil
	}
	p.Icon = icon
	if err := f.Put(ctx, p); err != nil {
		return err
	}
	kind := "initials"
	switch {
	case strings.HasPrefix(icon, "preset:"):
		kind = icon
	case icon != "":
		kind = "image"
	}
	f.Audit.Write(ctx, actor, "", "fleet.icon", id, "ok", kind)
	return nil
}

// SetEndpoints edits a peer's typed endpoints.
func (f *Fleet) SetEndpoints(ctx context.Context, id string, eps []transport.Endpoint, actor string) error {
	if err := validEndpoints(eps); err != nil {
		return err
	}
	p, err := f.Peer(ctx, id)
	if err != nil {
		return err
	}
	p.Endpoints = eps
	if err := f.Put(ctx, p); err != nil {
		return err
	}
	f.Audit.Write(ctx, actor, "", "fleet.endpoints", id, "ok", "")
	return nil
}

// Remove unpairs a device fleet-wide. The record stays as a tombstone so the
// removal propagates and the key is rejected on /peer/v1.
func (f *Fleet) Remove(ctx context.Context, id, actor string) error {
	if id == f.Self.ID {
		return errors.New("a device cannot remove itself from the fleet here; use `spudshell uninstall` on that device")
	}
	p, err := f.Peer(ctx, id)
	if err != nil {
		return err
	}
	p.Removed = true
	if err := f.Put(ctx, p); err != nil {
		return err
	}
	f.Audit.Write(ctx, actor, "", "fleet.remove", id, "ok", p.Name)
	return nil
}

// TransportPeer converts a record to what the transport dials.
func (p PeerRecord) TransportPeer() transport.Peer {
	return transport.Peer{ID: p.ID, Name: p.Name, Endpoints: p.Endpoints}
}

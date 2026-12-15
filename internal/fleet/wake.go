package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"sort"
	"strings"

	"github.com/spud/spudshell/internal/identity"
	"github.com/spud/spudshell/internal/wol"
)

// KindWakeTarget is a fleet-shared Wake-on-LAN target that does not run
// Spudshell (a NAS, a desktop): a name and a MAC, optionally a subnet.
const KindWakeTarget = "wol_target"

type WakeTarget struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	MAC     string `json:"mac"`
	Subnet  string `json:"subnet,omitempty"` // CIDR; picks relays and the broadcast address
	Removed bool   `json:"removed,omitempty"`
}

// Normalise validates a target and fills canonical forms.
func (t *WakeTarget) Normalise() error {
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" || len(t.Name) > 64 {
		return errors.New("a wake target needs a name (64 characters at most)")
	}
	mac, err := wol.ParseMAC(t.MAC)
	if err != nil {
		return err
	}
	t.MAC = mac
	t.Subnet = strings.TrimSpace(t.Subnet)
	if t.Subnet != "" {
		ip, n, err := net.ParseCIDR(t.Subnet)
		if err != nil || ip.To4() == nil {
			return errors.New("the subnet looks like 192.168.1.0/24")
		}
		t.Subnet = n.String()
	}
	return nil
}

func (f *Fleet) WakeTargets(ctx context.Context) ([]WakeTarget, error) {
	rs, err := f.Recs.List(ctx, KindWakeTarget)
	if err != nil {
		return nil, err
	}
	out := []WakeTarget{}
	for _, r := range rs {
		var t WakeTarget
		if json.Unmarshal(r.Value, &t) == nil && !t.Removed {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

func (f *Fleet) WakeTarget(ctx context.Context, id string) (WakeTarget, error) {
	r, err := f.Recs.Get(ctx, KindWakeTarget, id)
	if err != nil {
		return WakeTarget{}, ErrUnknownDevice
	}
	var t WakeTarget
	if json.Unmarshal(r.Value, &t) != nil || t.Removed {
		return WakeTarget{}, ErrUnknownDevice
	}
	return t, nil
}

// PutWakeTarget creates (empty ID) or replaces a target.
func (f *Fleet) PutWakeTarget(ctx context.Context, t WakeTarget, actor string) (WakeTarget, error) {
	if err := t.Normalise(); err != nil {
		return t, err
	}
	action := "wol.target.update"
	if t.ID == "" {
		t.ID, action = identity.NewUUID(), "wol.target.create"
	} else if _, err := f.WakeTarget(ctx, t.ID); err != nil {
		return t, err
	}
	if _, err := f.Recs.Put(ctx, KindWakeTarget, t.ID, t); err != nil {
		return t, err
	}
	f.Audit.Write(ctx, actor, "", action, t.ID, "ok", t.Name+" "+t.MAC)
	return t, nil
}

// RemoveWakeTarget leaves a tombstone so the removal replicates.
func (f *Fleet) RemoveWakeTarget(ctx context.Context, id, actor string) error {
	t, err := f.WakeTarget(ctx, id)
	if err != nil {
		return err
	}
	t.Removed = true
	if _, err := f.Recs.Put(ctx, KindWakeTarget, id, t); err != nil {
		return err
	}
	f.Audit.Write(ctx, actor, "", "wol.target.remove", id, "ok", t.Name)
	return nil
}

// Wake describes how to wake one target: its MAC and the network it sleeps on.
type Wake struct {
	TargetID  string `json:"targetId"`
	Name      string `json:"name"`
	MAC       string `json:"mac"`
	Subnet    string `json:"subnet,omitempty"`
	Broadcast string `json:"broadcast,omitempty"`
	IsDevice  bool   `json:"isDevice"`
}

// ResolveWake finds a fleet device (armed for WoL) or a manual target by ID.
func (f *Fleet) ResolveWake(ctx context.Context, id string) (Wake, error) {
	if p, err := f.Peer(ctx, id); err == nil && !p.Removed {
		if p.WoL == "" {
			return Wake{}, errors.New(p.Name + " does not have Wake-on-LAN enabled. Turn it on in its settings while it is awake.")
		}
		for _, ifc := range p.LAN {
			if ifc.Name == p.WoL {
				return Wake{TargetID: p.ID, Name: p.Name, MAC: ifc.MAC, Subnet: ifc.Subnet, Broadcast: ifc.Broadcast, IsDevice: true}, nil
			}
		}
		return Wake{}, errors.New(p.Name + " has not published the network card it wakes on")
	}
	t, err := f.WakeTarget(ctx, id)
	if err != nil {
		return Wake{}, err
	}
	w := Wake{TargetID: t.ID, Name: t.Name, MAC: t.MAC, Subnet: t.Subnet}
	if _, n, err := net.ParseCIDR(t.Subnet); err == nil {
		w.Broadcast = wol.BroadcastOf(n).String()
	}
	return w, nil
}

// Relays lists the devices that can send a wake for w, best first: awake
// devices with an interface on the target's subnet, this device first. With
// no subnet known (a manual target without one) every awake device qualifies.
func (f *Fleet) Relays(ctx context.Context, w Wake) []PeerRecord {
	peers, _ := f.Peers(ctx)
	var out []PeerRecord
	for _, p := range peers {
		if p.Removed || p.ID == w.TargetID {
			continue
		}
		if p.ID != f.Self.ID && f.Reach(ctx, p.ID) != Online {
			continue
		}
		if w.Subnet != "" && !onSubnet(p, w.Subnet) {
			continue
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID == f.Self.ID && out[j].ID != f.Self.ID })
	return out
}

// RelayCapable reports whether p has an interface on subnet (any, if empty).
func RelayCapable(p PeerRecord, subnet string) bool { return subnet == "" || onSubnet(p, subnet) }

func onSubnet(p PeerRecord, subnet string) bool {
	for _, ifc := range p.LAN {
		if wol.SameSubnet(ifc.Subnet, subnet) {
			return true
		}
	}
	return false
}

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/spud/spudshell/internal/fleet"
	"github.com/spud/spudshell/internal/helper"
	"github.com/spud/spudshell/internal/wol"
)

// Wake-on-LAN. A magic packet is a LAN broadcast: it does not cross Tailscale
// and a sleeping device is not on Tailscale anyway. So the hub asks a relay,
// an awake fleet device on the target's subnet, to broadcast it there.

// ---- device routes (run on the device itself, proxied by the hub) ----

type wolIface struct {
	wol.Iface
	Status *helper.WoLStatus `json:"status,omitempty"`
}

func (s *Server) devWoLGet(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	self, _ := s.Fleet.Peer(ctx, s.Self.ID)
	out := map[string]any{"enabledIface": self.WoL, "helper": s.Helper != nil && s.Helper.Available()}
	ifs := []wolIface{}
	for _, ifc := range wol.Interfaces() {
		e := wolIface{Iface: ifc}
		if s.Helper != nil && s.Helper.Available() {
			var st helper.WoLStatus
			if err := s.Helper.Call(ctx, helper.OpWoL, helper.WoLParams{Iface: ifc.Name, Action: "status"}, &st); err == nil {
				e.Status = &st
			} else {
				e.Status = &helper.WoLStatus{Iface: ifc.Name, Reason: helperReason(err)}
			}
		}
		ifs = append(ifs, e)
	}
	out["interfaces"] = ifs
	writeJSON(w, 200, out)
}

// helperReason turns a helper error into text for the owner. An older helper
// that predates Wake-on-LAN refuses the operation as unknown.
func helperReason(err error) string {
	if strings.Contains(err.Error(), "unknown operation") || strings.Contains(err.Error(), "not allowed") {
		return "the privileged helper on this device is too old for Wake-on-LAN; update the device"
	}
	return err.Error()
}

type wolPut struct {
	Enabled bool   `json:"enabled"`
	Iface   string `json:"iface"`
}

func (s *Server) devWoLPut(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req wolPut
	if err := decode(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if s.Helper == nil || !s.Helper.Available() {
		writeError(w, 503, "The privileged helper is not running on this device, so it can't change Wake-on-LAN.")
		return
	}
	self, err := s.Fleet.Peer(ctx, s.Self.ID)
	if err != nil {
		writeError(w, 500, "could not read this device's fleet record")
		return
	}
	if req.Enabled {
		found := false
		for _, ifc := range wol.Interfaces() {
			found = found || ifc.Name == req.Iface
		}
		if !found {
			writeError(w, 400, "choose one of this device's LAN interfaces")
			return
		}
		// Moving to another interface: disarm the old one first.
		if self.WoL != "" && self.WoL != req.Iface {
			_ = s.Helper.Call(ctx, helper.OpWoL, helper.WoLParams{Iface: self.WoL, Action: "disable"}, nil)
		}
		var st helper.WoLStatus
		if err := s.Helper.Call(ctx, helper.OpWoL, helper.WoLParams{Iface: req.Iface, Action: "enable"}, &st); err != nil {
			s.auditReq(r, "wol.enable", req.Iface, "failed", err.Error())
			writeError(w, 400, "Wake-on-LAN could not be enabled: "+helperReason(err))
			return
		}
		if err := s.Fleet.SetWoL(ctx, req.Iface); err != nil {
			writeError(w, 500, "could not save the fleet record")
			return
		}
		detail := req.Iface
		if st.DryRun {
			detail += " (helper dry-run: NIC not changed)"
		}
		s.auditReq(r, "wol.enable", s.Self.DisplayName, "ok", detail)
	} else {
		if self.WoL != "" {
			if err := s.Helper.Call(ctx, helper.OpWoL, helper.WoLParams{Iface: self.WoL, Action: "disable"}, nil); err != nil {
				s.Log.Warn("could not disarm Wake-on-LAN on the NIC", "iface", self.WoL, "err", err)
			}
		}
		if err := s.Fleet.SetWoL(ctx, ""); err != nil {
			writeError(w, 500, "could not save the fleet record")
			return
		}
		s.auditReq(r, "wol.disable", s.Self.DisplayName, "ok", self.WoL)
	}
	s.pushRecords(ctx)
	s.devWoLGet(w, r)
}

type wolSendReq struct {
	MAC       string `json:"mac"`
	Broadcast string `json:"broadcast"`
	Target    string `json:"target"` // display name, for the audit log
}

// devWoLSend broadcasts a magic packet from this device. The broadcast
// address must belong to one of this device's own LANs, so a relay cannot be
// used to send UDP anywhere else; empty means every LAN this device is on.
func (s *Server) devWoLSend(w http.ResponseWriter, r *http.Request) {
	var req wolSendReq
	if err := decode(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	mac, err := wol.ParseMAC(req.MAC)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	var dests []string
	for _, ifc := range wol.Interfaces() {
		if req.Broadcast == "" || ifc.Broadcast == req.Broadcast {
			dests = append(dests, ifc.Broadcast)
		}
	}
	if len(dests) == 0 {
		if req.Broadcast != "" {
			writeError(w, 400, s.Self.DisplayName+" is not on the target's network ("+req.Broadcast+"). Pick a device on that LAN.")
			return
		}
		dests = []string{"255.255.255.255"}
	}
	subject := req.Target
	if subject == "" {
		subject = mac
	}
	for _, d := range dests {
		if err := wol.Send(mac, d); err != nil {
			s.auditReq(r, "wol.send", subject, "failed", err.Error())
			writeError(w, 502, err.Error())
			return
		}
	}
	s.auditReq(r, "wol.send", subject, "ok", fmt.Sprintf("%s via %s", mac, strings.Join(dests, ", ")))
	writeJSON(w, 200, map[string]any{"sent": true, "relayId": s.Self.ID, "relay": s.Self.DisplayName, "broadcast": dests})
}

// ---- fleet routes (hub) ----

type relayRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type wakeEntry struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Kind         string     `json:"kind"` // device | manual
	MAC          string     `json:"mac,omitempty"`
	Subnet       string     `json:"subnet,omitempty"`
	Icon         string     `json:"icon,omitempty"`
	Enabled      bool       `json:"enabled"`
	Reachability string     `json:"reachability,omitempty"`
	Reason       string     `json:"reason,omitempty"`
	Relays       []relayRef `json:"relays"`
}

func refs(ps []fleet.PeerRecord) []relayRef {
	out := []relayRef{}
	for _, p := range ps {
		out = append(out, relayRef{p.ID, p.Name})
	}
	return out
}

func (s *Server) wolList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	peers, err := s.Fleet.Peers(ctx)
	if err != nil {
		writeError(w, 500, "could not read the fleet")
		return
	}
	out := []wakeEntry{}
	awake := []relayRef{}
	for _, p := range peers {
		if p.Removed {
			continue
		}
		reach := "online"
		if p.ID != s.Self.ID {
			reach = string(s.Fleet.Reach(ctx, p.ID))
		}
		if reach == "online" {
			awake = append(awake, relayRef{p.ID, p.Name})
		}
		e := wakeEntry{ID: p.ID, Name: p.Name, Kind: "device", Icon: p.Icon, Reachability: reach, Relays: []relayRef{}}
		if wk, err := s.Fleet.ResolveWake(ctx, p.ID); err == nil {
			e.Enabled, e.MAC, e.Subnet = true, wk.MAC, wk.Subnet
			e.Relays = refs(s.Fleet.Relays(ctx, wk))
		} else {
			e.Reason = err.Error()
		}
		out = append(out, e)
	}
	targets, _ := s.Fleet.WakeTargets(ctx)
	for _, t := range targets {
		e := wakeEntry{ID: t.ID, Name: t.Name, Kind: "manual", MAC: t.MAC, Subnet: t.Subnet, Enabled: true, Relays: []relayRef{}}
		if wk, err := s.Fleet.ResolveWake(ctx, t.ID); err == nil {
			e.Relays = refs(s.Fleet.Relays(ctx, wk))
		}
		out = append(out, e)
	}
	writeJSON(w, 200, map[string]any{"targets": out, "awake": awake, "hubId": s.Self.ID})
}

func (s *Server) wolTargetCreate(w http.ResponseWriter, r *http.Request) {
	var t fleet.WakeTarget
	if err := decode(r, &t); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	t.ID, t.Removed = "", false
	t, err := s.Fleet.PutWakeTarget(r.Context(), t, "owner")
	if err != nil {
		writeError(w, statusFor(err), err.Error())
		return
	}
	s.pushRecords(r.Context())
	writeJSON(w, 200, t)
}

func (s *Server) wolTargetUpdate(w http.ResponseWriter, r *http.Request) {
	var t fleet.WakeTarget
	if err := decode(r, &t); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	t.ID, t.Removed = r.PathValue("tid"), false
	t, err := s.Fleet.PutWakeTarget(r.Context(), t, "owner")
	if err != nil {
		writeError(w, statusFor(err), err.Error())
		return
	}
	s.pushRecords(r.Context())
	writeJSON(w, 200, t)
}

func (s *Server) wolTargetDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.Fleet.RemoveWakeTarget(r.Context(), r.PathValue("tid"), "owner"); err != nil {
		writeError(w, statusFor(err), err.Error())
		return
	}
	s.pushRecords(r.Context())
	writeJSON(w, 200, map[string]bool{"removed": true})
}

type wakeReq struct {
	Target string `json:"target"`
	Relay  string `json:"relay"` // optional override
}

// wolWake picks a relay and has it broadcast the packet, by running the
// relay's /wol/send device route: locally, or proxied over /peer/v1.
func (s *Server) wolWake(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req wakeReq
	if err := decode(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	wk, err := s.Fleet.ResolveWake(ctx, req.Target)
	if err != nil {
		writeError(w, statusFor(err), err.Error())
		return
	}
	relay, err := s.pickRelay(ctx, wk, req.Relay)
	if err != nil {
		s.auditReq(r, "wol.wake", wk.Name, "refused", err.Error())
		writeError(w, 409, err.Error())
		return
	}
	bcast := wk.Broadcast
	if !fleet.RelayCapable(relay, wk.Subnet) {
		bcast = "" // a manual override off the subnet: try every LAN the relay is on
	}
	s.auditReq(r, "wol.wake", wk.Name, "ok", "relay "+relay.Name)
	body, _ := json.Marshal(wolSendReq{MAC: wk.MAC, Broadcast: bcast, Target: wk.Name})
	r2 := r.Clone(ctx)
	r2.Method = "POST"
	r2.URL.Path = "/api/v1/devices/" + relay.ID + "/wol/send"
	r2.URL.RawPath, r2.URL.RawQuery = "", ""
	r2.Body = io.NopCloser(bytes.NewReader(body))
	r2.ContentLength = int64(len(body))
	r2.Header.Set("Content-Type", "application/json")
	r2.SetPathValue("id", relay.ID)
	s.deviceBrowser(w, r2)
}

func (s *Server) pickRelay(ctx context.Context, wk fleet.Wake, want string) (fleet.PeerRecord, error) {
	if want != "" {
		p, err := s.Fleet.Peer(ctx, want)
		if err != nil || p.Removed {
			return p, fmt.Errorf("unknown relay device")
		}
		if p.ID != s.Self.ID && s.Fleet.Reach(ctx, p.ID) != fleet.Online {
			return p, fmt.Errorf("%s is not reachable, so it can't send the wake packet", p.Name)
		}
		if p.ID == wk.TargetID {
			return p, fmt.Errorf("a device can't wake itself")
		}
		return p, nil
	}
	rs := s.Fleet.Relays(ctx, wk)
	if len(rs) == 0 {
		where := "its network"
		if wk.Subnet != "" {
			where = wk.Subnet
		}
		return fleet.PeerRecord{}, fmt.Errorf("no awake fleet device is on %s to send the wake packet; a magic packet can't cross Tailscale", where)
	}
	return rs[0], nil
}

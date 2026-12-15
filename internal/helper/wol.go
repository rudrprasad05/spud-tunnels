package helper

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"strings"
)

// OpWoL reads or changes Wake-on-LAN on one network interface.
const OpWoL = "net.wol"

type WoLParams struct {
	Iface  string `json:"iface"`
	Action string `json:"action"` // status | enable | disable
}

// WoLStatus is what ethtool reports for an interface.
type WoLStatus struct {
	Iface     string `json:"iface"`
	Supported bool   `json:"supported"` // the card can wake on a magic packet ("g")
	Enabled   bool   `json:"enabled"`   // magic-packet wake is armed now
	Persisted bool   `json:"persisted"` // re-armed at every boot by spudshell-wol@
	Modes     string `json:"modes"`     // ethtool "Supports Wake-on", e.g. pumbg
	Reason    string `json:"reason,omitempty"`
	DryRun    bool   `json:"dryRun,omitempty"`
}

// WoLUnitTemplate re-arms magic-packet wake at boot; drivers forget it.
const WoLUnitTemplate = "spudshell-wol@.service"

var ifaceRe = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,15}$`)

func (s *Server) wol(ctx context.Context, p WoLParams) (WoLStatus, error) {
	if !ifaceRe.MatchString(p.Iface) {
		return WoLStatus{}, fmt.Errorf("%w: not an interface name", ErrRefused)
	}
	if _, err := net.InterfaceByName(p.Iface); err != nil {
		return WoLStatus{}, fmt.Errorf("%w: no such interface on this host", ErrRefused)
	}
	switch p.Action {
	case "status", "enable", "disable":
	default:
		return WoLStatus{}, fmt.Errorf("%w: unknown action", ErrRefused)
	}
	// The helper installs ethtool at startup (EnsureTools); installing it
	// here would outlast the request.
	ethtool := findTool("ethtool")
	if ethtool == "" {
		st := WoLStatus{Iface: p.Iface, Reason: "ethtool is not installed; install the ethtool package"}
		if p.Action == "enable" {
			return st, errors.New(st.Reason)
		}
		return st, nil
	}
	st := s.wolStatus(ctx, ethtool, p.Iface)
	switch p.Action {
	case "enable":
		if !st.Supported {
			if st.Reason == "" {
				st.Reason = "this network card cannot wake on a magic packet (Wi-Fi cards usually can't)"
			}
			return st, errors.New(st.Reason)
		}
		if s.DryRun {
			s.Log.Warn("DRY RUN: would enable Wake-on-LAN", "iface", p.Iface)
			st.DryRun = true
			return st, nil
		}
		if _, err := s.Exec(ctx, ethtool, "-s", p.Iface, "wol", "g"); err != nil {
			return st, fmt.Errorf("ethtool could not enable wake: %v", err)
		}
		if err := s.persistWoL(ctx, ethtool, p.Iface, true); err != nil {
			s.Log.Warn("Wake-on-LAN is on but will not survive a reboot", "iface", p.Iface, "err", err)
		}
	case "disable":
		if s.DryRun {
			s.Log.Warn("DRY RUN: would disable Wake-on-LAN", "iface", p.Iface)
			st.DryRun = true
			return st, nil
		}
		_ = s.persistWoL(ctx, ethtool, p.Iface, false)
		if st.Supported {
			if _, err := s.Exec(ctx, ethtool, "-s", p.Iface, "wol", "d"); err != nil {
				return st, fmt.Errorf("ethtool could not disable wake: %v", err)
			}
		}
	default:
		return st, nil
	}
	return s.wolStatus(ctx, ethtool, p.Iface), nil
}

func (s *Server) wolStatus(ctx context.Context, ethtool, iface string) WoLStatus {
	st := WoLStatus{Iface: iface}
	out, err := s.Exec(ctx, ethtool, iface)
	if len(out) == 0 && err != nil {
		st.Reason = "ethtool could not read this interface: " + err.Error()
		return st
	}
	cur := ""
	for _, line := range strings.Split(string(out), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "Supports Wake-on":
			st.Modes = strings.TrimSpace(v)
		case "Wake-on":
			cur = strings.TrimSpace(v)
		}
	}
	st.Supported = strings.Contains(st.Modes, "g")
	st.Enabled = strings.Contains(cur, "g")
	if st.Modes == "" {
		st.Reason = "this network card does not report Wake-on-LAN support (Wi-Fi and virtual cards usually can't wake)"
	}
	_, err = os.Stat("/etc/systemd/system/multi-user.target.wants/spudshell-wol@" + iface + ".service")
	st.Persisted = err == nil
	return st
}

// persistWoL keeps magic-packet wake armed across reboots with a systemd
// unit, and tells NetworkManager (when it manages the interface) so it does
// not reset the setting when the connection comes up.
func (s *Server) persistWoL(ctx context.Context, ethtool, iface string, on bool) error {
	unit := "spudshell-wol@" + iface + ".service"
	if nm := findTool("nmcli"); nm != "" {
		if out, err := s.Exec(ctx, nm, "-g", "GENERAL.CONNECTION", "device", "show", iface); err == nil {
			if conn := strings.TrimSpace(string(out)); conn != "" && conn != "--" {
				val := "default"
				if on {
					val = "magic"
				}
				if _, err := s.Exec(ctx, nm, "connection", "modify", conn, "802-3-ethernet.wake-on-lan", val); err != nil {
					s.Log.Warn("NetworkManager did not take the Wake-on-LAN setting", "connection", conn, "err", err)
				}
			}
		}
	}
	if !on {
		_, err := s.Exec(ctx, "systemctl", "disable", "--", unit)
		return err
	}
	body := fmt.Sprintf(`[Unit]
Description=Spudshell: keep Wake-on-LAN armed on %%i
After=network.target NetworkManager.service systemd-networkd.service

[Service]
Type=oneshot
ExecStart=%s -s %%i wol g

[Install]
WantedBy=multi-user.target
`, ethtool)
	if err := os.WriteFile("/etc/systemd/system/"+WoLUnitTemplate, []byte(body), 0o644); err != nil {
		return err
	}
	if _, err := s.Exec(ctx, "systemctl", "daemon-reload"); err != nil {
		return err
	}
	_, err := s.Exec(ctx, "systemctl", "enable", "--", unit)
	return err
}

// Package wol builds and sends Wake-on-LAN magic packets and describes the
// local network interfaces a sleeping device can be woken through.
//
// A magic packet is a LAN broadcast: it never crosses a router or a tunnel,
// and a sleeping device is not on Tailscale. So a wake request is always sent
// by a fleet device that is awake on the target's subnet (the relay).
package wol

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"strings"
)

// Port is the conventional Wake-on-LAN UDP port (discard). 7 is also used.
const Port = 9

// ParseMAC accepts a 48-bit MAC address in the usual spellings and returns it
// as lower-case aa:bb:cc:dd:ee:ff.
func ParseMAC(s string) (string, error) {
	hw, err := net.ParseMAC(strings.TrimSpace(s))
	if err != nil || len(hw) != 6 {
		return "", errors.New("a MAC address looks like aa:bb:cc:dd:ee:ff")
	}
	if bytes.Equal(hw, make(net.HardwareAddr, 6)) || hw[0]&1 == 1 {
		return "", errors.New("that is not a device MAC address (zero or multicast)")
	}
	return hw.String(), nil
}

// MagicPacket is 6 bytes of 0xff followed by the MAC 16 times.
func MagicPacket(mac string) ([]byte, error) {
	hw, err := net.ParseMAC(mac)
	if err != nil || len(hw) != 6 {
		return nil, errors.New("invalid MAC address")
	}
	p := bytes.Repeat([]byte{0xff}, 6)
	for range 16 {
		p = append(p, hw...)
	}
	return p, nil
}

// Send broadcasts a magic packet for mac. broadcast is the target subnet's
// broadcast address (e.g. 192.168.1.255); empty means 255.255.255.255. The
// packet is sent three times, as single UDP datagrams are easily lost.
func Send(mac, broadcast string) error {
	pkt, err := MagicPacket(mac)
	if err != nil {
		return err
	}
	if broadcast == "" {
		broadcast = "255.255.255.255"
	}
	ip := net.ParseIP(broadcast).To4()
	if ip == nil {
		return errors.New("the broadcast address must be IPv4")
	}
	conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: ip, Port: Port})
	if err != nil {
		return fmt.Errorf("cannot open a broadcast socket: %w", err)
	}
	defer conn.Close()
	for range 3 {
		if _, err := conn.Write(pkt); err != nil {
			return fmt.Errorf("sending the magic packet failed: %w", err)
		}
	}
	return nil
}

// Iface describes one wakeable LAN interface of this device.
type Iface struct {
	Name      string `json:"name"`
	MAC       string `json:"mac"`
	Subnet    string `json:"subnet"`    // CIDR, e.g. 192.168.1.0/24
	Broadcast string `json:"broadcast"` // e.g. 192.168.1.255
}

// Interfaces lists physical-looking IPv4 LAN interfaces: up, not loopback,
// not point-to-point, with a MAC and a private IPv4 address. Tunnels
// (tailscale0, wg*), bridges' virtual peers and container links are skipped.
func Interfaces() []Iface {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []Iface
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || ifc.Flags&net.FlagPointToPoint != 0 || len(ifc.HardwareAddr) != 6 {
			continue
		}
		if virtualName(ifc.Name) {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil || !n.IP.IsPrivate() {
				continue
			}
			out = append(out, Iface{Name: ifc.Name, MAC: ifc.HardwareAddr.String(), Subnet: (&net.IPNet{IP: n.IP.Mask(n.Mask), Mask: n.Mask}).String(), Broadcast: BroadcastOf(n).String()})
			break
		}
	}
	return out
}

func virtualName(n string) bool {
	for _, p := range []string{"docker", "br-", "veth", "virbr", "vnet", "tailscale", "tun", "tap", "wg", "zt", "lxc", "cni", "flannel", "kube"} {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}

// BroadcastOf returns the directed broadcast address of an IPv4 network.
func BroadcastOf(n *net.IPNet) net.IP {
	ip := n.IP.To4()
	m := n.Mask
	if len(m) == 16 {
		m = m[12:]
	}
	b := make(net.IP, 4)
	for i := range 4 {
		b[i] = ip[i] | ^m[i]
	}
	return b
}

// SameSubnet reports whether ip-in-CIDR a and CIDR b describe the same network.
func SameSubnet(a, b string) bool {
	_, na, err1 := net.ParseCIDR(a)
	_, nb, err2 := net.ParseCIDR(b)
	return err1 == nil && err2 == nil && na.String() == nb.String()
}

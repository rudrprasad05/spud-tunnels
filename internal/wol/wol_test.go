package wol

import (
	"net"
	"testing"
)

func TestParseMAC(t *testing.T) {
	for in, want := range map[string]string{"AA:BB:CC:00:11:22": "aa:bb:cc:00:11:22", "aa-bb-cc-00-11-22": "aa:bb:cc:00:11:22", " aabb.cc00.1122 ": "aa:bb:cc:00:11:22"} {
		if got, err := ParseMAC(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"", "00:00:00:00:00:00", "01:00:5e:00:00:01", "aa:bb:cc", "00:00:00:00:fe:80:00:00:00:00:00:00:02:00:5e:10:00:00:00:01"} {
		if _, err := ParseMAC(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestMagicPacket(t *testing.T) {
	p, err := MagicPacket("aa:bb:cc:00:11:22")
	if err != nil || len(p) != 102 {
		t.Fatal(len(p), err)
	}
	for i := range 6 {
		if p[i] != 0xff {
			t.Fatal("header")
		}
	}
	if p[96] != 0xaa || p[101] != 0x22 {
		t.Fatal("last repetition")
	}
}

func TestBroadcastOf(t *testing.T) {
	_, n, _ := net.ParseCIDR("192.168.1.0/24")
	if got := BroadcastOf(n).String(); got != "192.168.1.255" {
		t.Fatal(got)
	}
	_, n, _ = net.ParseCIDR("10.0.0.0/22")
	if got := BroadcastOf(n).String(); got != "10.0.3.255" {
		t.Fatal(got)
	}
	if !SameSubnet("192.168.1.0/24", "192.168.1.7/24") || SameSubnet("192.168.1.0/24", "192.168.2.0/24") {
		t.Fatal("SameSubnet")
	}
}

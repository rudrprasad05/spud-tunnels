package helper

import (
	"context"
	"errors"
	"testing"
)

func TestWoLStatusParse(t *testing.T) {
	cases := []struct {
		out                string
		supported, enabled bool
	}{
		{"Settings for eno1:\n\tSupported ports: [ TP ]\n\tSupports Wake-on: pumbg\n\tWake-on: d\n\tLink detected: yes\n", true, false},
		{"Settings for eno1:\n\tSupports Wake-on: pumbg\n\tWake-on: g\n", true, true},
		{"Settings for wlp1s0:\n\tLink detected: yes\n", false, false},
		{"Settings for enp3s0:\n\tSupports Wake-on: d\n\tWake-on: d\n", false, false},
	}
	for _, c := range cases {
		s := &Server{Exec: func(context.Context, string, ...string) ([]byte, error) { return []byte(c.out), errors.New("exit 75") }}
		st := s.wolStatus(context.Background(), "ethtool", "x")
		if st.Supported != c.supported || st.Enabled != c.enabled {
			t.Errorf("%q: got supported=%v enabled=%v", c.out, st.Supported, st.Enabled)
		}
	}
}

func TestWoLRefusesBadIface(t *testing.T) {
	s := &Server{}
	for _, p := range []WoLParams{{Iface: "eth0; rm -rf /", Action: "status"}, {Iface: "nosuchif0", Action: "status"}, {Iface: "lo", Action: "explode"}} {
		if _, err := s.wol(context.Background(), p); !errors.Is(err, ErrRefused) {
			t.Errorf("%+v: %v", p, err)
		}
	}
}

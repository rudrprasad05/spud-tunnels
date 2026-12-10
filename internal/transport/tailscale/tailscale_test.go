package tailscale

import (
	"context"
	"errors"
	"testing"

	"github.com/spud/spudshell/internal/transport"
)

const sample = `{"Version":"1.2","BackendState":"Running","TailscaleIPs":["100.64.0.1"],
"Self":{"HostName":"pi-home","DNSName":"pi-home.example.ts.net."},
"Peer":{"a":{"HostName":"nas","DNSName":"nas.example.ts.net.","TailscaleIPs":["100.64.0.2"],"Online":true,"CurAddr":"192.0.2.5:41641"},
"b":{"HostName":"macbook","TailscaleIPs":["100.64.0.3"],"Online":true,"Relay":"syd"},
"c":{"HostName":"old","TailscaleIPs":["100.64.0.4"],"Online":false}}}`

func fake(out string, err error) *Transport {
	t := New()
	t.Run = func(context.Context, string, ...string) ([]byte, error) { return []byte(out), err }
	return t
}

func TestStatusAndPaths(t *testing.T) {
	tr := fake(sample, nil)
	st := tr.Status(context.Background())
	if !st.Running || st.DNSName != "pi-home.example.ts.net" || len(st.Peers) != 3 {
		t.Fatalf("%+v", st)
	}
	cases := map[string]transport.Path{"100.64.0.2:7443": transport.PathDirect, "100.64.0.3:7443": transport.PathRelayed, "100.64.0.4:7443": transport.PathOffline, "10.0.0.9:7443": transport.PathUnknown}
	for addr, want := range cases {
		got := tr.Path(context.Background(), transport.Peer{Endpoints: []transport.Endpoint{{Kind: Kind, Address: addr}}})
		if got != want {
			t.Errorf("%s: got %s want %s", addr, got, want)
		}
	}
}

func TestUnavailableIsReportedNotZero(t *testing.T) {
	tr := fake("", errors.New("exit 1"))
	st := tr.Status(context.Background())
	if st.Available || st.Running || st.Error == "" {
		t.Fatalf("%+v", st)
	}
	if _, err := tr.ListenAddresses(context.Background()); err == nil {
		t.Fatal("must refuse to listen when tailscale is down")
	}
}

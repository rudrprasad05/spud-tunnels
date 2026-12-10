package tlsutil

import (
	"crypto/tls"
	"net"
	"testing"

	"github.com/spud/spudshell/internal/identity"
)

func TestPinnedMutualTLS(t *testing.T) {
	a, _ := identity.New("a")
	b, _ := identity.New("b")
	ca, _ := DeviceCertificate(a)
	cb, _ := DeviceCertificate(b)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", ServerConfig(ca, func() (*tls.Certificate, error) { return nil, nil }))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { c.(*tls.Conn).Handshake(); c.Close() }()
		}
	}()
	dial := func(pin string) error {
		conn, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			return err
		}
		tc := tls.Client(conn, ClientConfig(cb, pin, nil))
		defer tc.Close()
		return tc.Handshake()
	}
	if err := dial(a.PublicKey); err != nil {
		t.Fatalf("correct pin refused: %v", err)
	}
	if err := dial(b.PublicKey); err == nil {
		t.Fatal("wrong pin accepted")
	}
}

func TestSelfSignedReuse(t *testing.T) {
	dir := t.TempDir()
	c1, err := SelfSigned(dir, []string{"127.0.0.1", "localhost"})
	if err != nil {
		t.Fatal(err)
	}
	c2, _ := SelfSigned(dir, nil)
	if string(c1.Certificate[0]) != string(c2.Certificate[0]) {
		t.Fatal("expected reuse")
	}
}

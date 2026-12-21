package tlsutil

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"net"
	"testing"
	"time"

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

func TestClientKeyIDAcceptsOnlyP256(t *testing.T) {
	mk := func(pub, priv any) *x509.Certificate {
		tpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
		der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, pub, priv)
		if err != nil {
			t.Fatal(err)
		}
		c, _ := x509.ParseCertificate(der)
		return c
	}
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if id, ok := ClientKeyID(mk(&k.PublicKey, k)); !ok || len(id) != 43 {
		t.Fatalf("P-256 refused: %q %v", id, ok)
	}
	k384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if _, ok := ClientKeyID(mk(&k384.PublicKey, k384)); ok {
		t.Fatal("P-384 accepted")
	}
}

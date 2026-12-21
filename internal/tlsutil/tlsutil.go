// Package tlsutil builds the TLS pieces: device certificates derived from the
// permanent Ed25519 key (agent-to-agent mTLS, pinned at pairing) and the
// self-signed browser fallback.
package tlsutil

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/spud/spudshell/internal/identity"
)

// PeerSNI selects the device certificate instead of the browser certificate.
const PeerSNI = "peer.spudshell.invalid"

// DeviceCertificate returns a self-signed X.509 certificate for the device
// key. Peers pin the public key, not the certificate, so regenerating it on
// every start is fine.
func DeviceCertificate(d *identity.Device) (tls.Certificate, error) {
	priv, err := d.Private()
	if err != nil {
		return tls.Certificate{}, err
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: d.ID, Organization: []string{"Spudshell device"}},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(10, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		DNSNames:     []string{PeerSNI},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, priv.Public(), priv)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}, nil
}

// PublicKeyOf returns the base64url Ed25519 public key in a certificate.
func PublicKeyOf(c *x509.Certificate) (string, bool) {
	pk, ok := c.PublicKey.(ed25519.PublicKey)
	if !ok {
		return "", false
	}
	return base64.RawURLEncoding.EncodeToString(pk), true
}

// ClientKeyID identifies a phone's client certificate: the base64url SHA-256
// of its SubjectPublicKeyInfo. Phones keep a non-exportable ECDSA P-256 key in
// their hardware keystore, so only that key type is accepted.
func ClientKeyID(c *x509.Certificate) (string, bool) {
	pk, ok := c.PublicKey.(*ecdsa.PublicKey)
	if !ok || pk.Curve != elliptic.P256() {
		return "", false
	}
	sum := sha256.Sum256(c.RawSubjectPublicKeyInfo)
	return base64.RawURLEncoding.EncodeToString(sum[:]), true
}

// ClientConfig dials a peer. When pinned is non-empty the server must present
// that exact device key; when empty (pairing) the presented key is recorded
// through onKey so it can be bound into the pairing proof.
func ClientConfig(self tls.Certificate, pinned string, onKey func(pub string)) *tls.Config {
	return &tls.Config{
		Certificates:       []tls.Certificate{self},
		ServerName:         PeerSNI,
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // verification is the pin below
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 {
				return errors.New("peer presented no certificate")
			}
			c, err := x509.ParseCertificate(raw[0])
			if err != nil {
				return err
			}
			pub, ok := PublicKeyOf(c)
			if !ok {
				return errors.New("peer certificate is not an Ed25519 device certificate")
			}
			if onKey != nil {
				onKey(pub)
			}
			if pinned != "" && pub != pinned {
				return errors.New("peer key does not match the pinned key")
			}
			return nil
		},
	}
}

// ServerConfig serves the browser certificate by default and the device
// certificate to peers (selected by SNI). Client certificates are requested
// but verified by handlers against the pinned peer list.
func ServerConfig(device tls.Certificate, browser func() (*tls.Certificate, error)) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		ClientAuth: tls.RequestClientCert,
		GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
			if h.ServerName == PeerSNI {
				return &device, nil
			}
			return browser()
		},
	}
}

// SelfSigned creates (or reuses, until 30 days before expiry) a self-signed
// browser certificate in dir. It is the fallback when `tailscale cert` is
// unavailable; the UI warns about it.
func SelfSigned(dir string, names []string) (tls.Certificate, error) {
	crtPath, keyPath := filepath.Join(dir, "selfsigned.crt"), filepath.Join(dir, "selfsigned.key")
	if c, err := tls.LoadX509KeyPair(crtPath, keyPath); err == nil {
		if leaf, err := x509.ParseCertificate(c.Certificate[0]); err == nil && time.Until(leaf.NotAfter) > 30*24*time.Hour {
			return c, nil
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "spudshell", Organization: []string{"Spudshell (self-signed)"}},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(1, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, n := range names {
		if ip := net.ParseIP(n); ip != nil {
			tpl.IPAddresses = append(tpl.IPAddresses, ip)
		} else if n != "" {
			tpl.DNSNames = append(tpl.DNSNames, n)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	kb, _ := x509.MarshalECPrivateKey(key)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return tls.Certificate{}, err
	}
	_ = os.WriteFile(crtPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	_ = os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

// CertInfo summarises a certificate for diagnostics (DIAG-001).
type CertInfo struct {
	Source   string `json:"source"` // tailscale | self-signed
	Subject  string `json:"subject"`
	NotAfter string `json:"notAfter"`
	DaysLeft int    `json:"daysLeft"`
	Trusted  bool   `json:"trusted"`
}

func Describe(c tls.Certificate, source string) CertInfo {
	leaf, err := x509.ParseCertificate(c.Certificate[0])
	if err != nil {
		return CertInfo{Source: source}
	}
	return CertInfo{Source: source, Subject: leaf.Subject.CommonName, NotAfter: leaf.NotAfter.UTC().Format(time.RFC3339),
		DaysLeft: int(time.Until(leaf.NotAfter).Hours() / 24), Trusted: source == "tailscale"}
}

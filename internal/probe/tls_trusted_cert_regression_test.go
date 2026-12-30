package probe

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

const trustedCertEnv = "ANUBIS_TEST_TRUSTED_CERT_DIR"

// TestTLSCheckOfTrustedCertificates needs certificates the TLS checker trusts.
// Go reads the system roots once, so the cases run in a child process whose
// SSL_CERT_FILE names a CA made here.
func TestTLSCheckOfTrustedCertificates(t *testing.T) {
	dir := os.Getenv(trustedCertEnv)
	if dir == "" {
		dir = t.TempDir()
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test CA"}, IsCA: true,
			BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
		der, err := x509.CreateCertificate(rand.Reader, ca, ca, key.Public(), key)
		if err != nil {
			t.Fatal(err)
		}
		keyDER, err := x509.MarshalECPrivateKey(key)
		if err != nil {
			t.Fatal(err)
		}
		for name, block := range map[string]*pem.Block{"ca.pem": {Type: "CERTIFICATE", Bytes: der}, "ca.key": {Type: "EC PRIVATE KEY", Bytes: keyDER}} {
			if err := os.WriteFile(filepath.Join(dir, name), pem.EncodeToMemory(block), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestTLSCheckOfTrustedCertificates$", "-test.v")
		cmd.Env = append(os.Environ(), trustedCertEnv+"="+dir, "SSL_CERT_FILE="+filepath.Join(dir, "ca.pem"))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}

	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const day = 24 * time.Hour
	for _, tc := range []struct {
		name  string
		key   crypto.Signer
		valid time.Duration
		cfg   *core.TLSConfig
		want  core.SoulStatus
	}{
		// 2048 is the documented example and can only mean an RSA size.
		{"EC key, RSA minimum", ecKey, 90 * day, &core.TLSConfig{MinKeyBits: 2048}, core.SoulAlive},
		{"EC key, stronger RSA minimum", ecKey, 90 * day, &core.TLSConfig{MinKeyBits: 4096}, core.SoulDegraded},
		{"EC key, EC minimum", ecKey, 90 * day, &core.TLSConfig{MinKeyBits: 384}, core.SoulDegraded},
		{"RSA key, met", rsaKey, 90 * day, &core.TLSConfig{MinKeyBits: 2048}, core.SoulAlive},
		{"RSA key, missed", rsaKey, 90 * day, &core.TLSConfig{MinKeyBits: 3072}, core.SoulDegraded},
		// Without a tls block the documented 30 and 7 days apply.
		{"no block, 90 days", ecKey, 90 * day, nil, core.SoulAlive},
		{"no block, 20 days", ecKey, 20 * day, nil, core.SoulDegraded},
		{"no block, 3 days", ecKey, 3 * day, nil, core.SoulDead},
	} {
		t.Run(tc.name, func(t *testing.T) {
			caPair, err := tls.LoadX509KeyPair(filepath.Join(dir, "ca.pem"), filepath.Join(dir, "ca.key"))
			if err != nil {
				t.Fatal(err)
			}
			leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "leaf"},
				IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(tc.valid)}
			der, err := x509.CreateCertificate(rand.Reader, leaf, caPair.Leaf, tc.key.Public(), caPair.PrivateKey)
			if err != nil {
				t.Fatal(err)
			}
			ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: tc.key}}})
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			go func() {
				for {
					conn, err := ln.Accept()
					if err != nil {
						return
					}
					_ = conn.(*tls.Conn).Handshake()
					_ = conn.Close()
				}
			}()
			soul := &core.Soul{ID: "tls", Name: "tls", Type: core.CheckTLS, Target: ln.Addr().String(), TLS: tc.cfg,
				Timeout: core.Duration{Duration: 3 * time.Second}}
			soul.ApplyDefaults()
			j, err := NewTLSChecker().Judge(context.Background(), soul)
			if err != nil {
				t.Fatal(err)
			}
			wantStatus(t, j, tc.want)
		})
	}
}

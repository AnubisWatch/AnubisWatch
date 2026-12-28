package auth

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log/slog"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

const fakeLDAPCertEnv = "ANUBIS_TEST_LDAP_CERT"

// fakeLDAPS is a directory that speaks just enough LDAP over TLS for a sign-in:
// simple bind and search. The client checks its certificate against the
// system's roots, which are read once per process, so the test runs itself
// again with SSL_CERT_FILE naming the fake's certificate; ok is false in the
// outer process, which has nothing left to do.
func fakeLDAPS(t *testing.T, passwords map[string]string, displayName string) (url string, ok bool) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("SSL_CERT_FILE is read on Linux")
	}
	certFile := os.Getenv(fakeLDAPCertEnv)
	if certFile == "" {
		certFile = filepath.Join(t.TempDir(), "cert.pem")
		writeLoopbackCert(t, certFile)
		// #nosec G204 -- this test binary.
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), fakeLDAPCertEnv+"="+certFile, "SSL_CERT_FILE="+certFile)
		out, err := cmd.CombinedOutput()
		if err != nil || !bytes.Contains(out, []byte("--- PASS: "+t.Name())) {
			t.Errorf("%v\n%s", err, out)
		}
		return "", false
	}
	cert, err := tls.LoadX509KeyPair(certFile, certFile)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveFakeLDAP(conn, passwords, displayName)
		}
	}()
	return "ldaps://" + ln.Addr().String(), true
}

func writeLoopbackCert(t *testing.T, path string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fake directory"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	out := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})...)
	if err := os.WriteFile(path, out, 0o600); err != nil {
		t.Fatal(err)
	}
}

// berElement splits the first BER element off b.
func berElement(b []byte) (tag byte, value, rest []byte) {
	if len(b) < 2 {
		return 0, nil, nil
	}
	n, head := int(b[1]), 2
	if n >= 0x80 {
		count := n & 0x7f
		if len(b) < 2+count {
			return 0, nil, nil
		}
		n = 0
		for _, c := range b[2 : 2+count] {
			n = n<<8 | int(c)
		}
		head += count
	}
	if len(b) < head+n {
		return 0, nil, nil
	}
	return b[0], b[head : head+n], b[head+n:]
}

// ber encodes one element; the fake's answers are all shorter than 64 KiB.
func ber(tag byte, parts ...[]byte) []byte {
	value := bytes.Join(parts, nil)
	return append([]byte{tag, 0x82, byte(len(value) >> 8), byte(len(value))}, value...)
}

// fakeLDAPGroups are the fake directory's groups with their one member. A
// test sets them before its first sign-in.
var fakeLDAPGroups map[string]string

func serveFakeLDAP(conn net.Conn, passwords map[string]string, displayName string) {
	defer conn.Close()
	var buf []byte
	chunk := make([]byte, 4096)
	for {
		tag, msg, rest := berElement(buf)
		if tag == 0 {
			n, err := conn.Read(chunk)
			if err != nil {
				return
			}
			buf = append(buf, chunk[:n]...)
			continue
		}
		_, id, body := berElement(msg)
		op, req, _ := berElement(body)
		buf = rest
		result := func(op, code byte) []byte {
			return ber(0x30, ber(0x02, id), ber(op, ber(0x0a, []byte{code}), ber(0x04), ber(0x04)))
		}
		var answer []byte
		switch op {
		case 0x60: // bind: version, DN, simple password
			_, _, req = berElement(req)
			_, dn, req := berElement(req)
			_, password, _ := berElement(req)
			code := byte(49) // invalidCredentials
			if want, ok := passwords[string(dn)]; ok && want == string(password) {
				code = 0
			}
			answer = result(0x61, code)
		case 0x63: // search
			_, base, filter := berElement(req)
			if member, isGroup := fakeLDAPGroups[string(base)]; isGroup {
				for range 5 { // scope, aliases, size and time limit, types only
					_, _, filter = berElement(filter)
				}
				_, filter, _ = berElement(filter) // or: member=, uniqueMember=
				_, equal, _ := berElement(filter)
				_, _, equal = berElement(equal)
				_, wanted, _ := berElement(equal)
				if strings.EqualFold(member, string(wanted)) {
					answer = ber(0x30, ber(0x02, id), ber(0x64, ber(0x04, base), ber(0x30)))
				}
				answer = append(answer, result(0x65, 0)...)
				break
			}
			if strings.Contains(string(base), "OU=Groups") {
				answer = result(0x65, 32) // noSuchObject
				break
			}
			attr := ber(0x30, ber(0x04, []byte("displayName")), ber(0x31, ber(0x04, []byte(displayName))))
			entry := ber(0x64, ber(0x04, []byte("cn=ana,dc=example,dc=com")), ber(0x30, attr))
			answer = append(ber(0x30, ber(0x02, id), entry), result(0x65, 0)...)
		default:
			return
		}
		if _, err := conn.Write(answer); err != nil {
			return
		}
	}
}

func captureDefaultLog(t *testing.T) func() string {
	t.Helper()
	var mu sync.Mutex
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return buf.Write(p)
	}), nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		return buf.String()
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

var _ io.Writer = writerFunc(nil)

// bind_dn with {{mail}} is documented as the pattern of the users' own DN,
// not a service account. After the user's own bind the server bound once more
// with the pattern itself, placeholder and all, so nobody could sign in.
func TestLDAPUserDNPattern(t *testing.T) {
	url, ok := fakeLDAPS(t, map[string]string{
		"uid=ana@example.com,ou=people,dc=example,dc=com": "Ana-Secret-1",
		"CN=ana,dc=example,dc=com":                        "Ana-Secret-1",
		"cn=reader,dc=example,dc=com":                     "Reader-Secret-1",
	}, "Ana B.")
	if !ok {
		return
	}
	for _, tc := range []struct {
		name string
		cfg  core.LDAPAuth
		want string
	}{
		{"service account (control)", core.LDAPAuth{BindDN: "cn=reader,dc=example,dc=com", BindPassword: "Reader-Secret-1"}, "Ana B."},
		{"no bind_dn (control)", core.LDAPAuth{}, "ana@example.com"},
		{"pattern", core.LDAPAuth{BindDN: "uid={{mail}},ou=people,dc=example,dc=com"}, "ana@example.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.cfg.URL, tc.cfg.BaseDN = url, "dc=example,dc=com"
			a := newTestLDAPAuth(t, tc.cfg, "", "admin@example.com", "TestPass1234!")
			u, _, err := a.Login("ana@example.com", "Ana-Secret-1")
			if err != nil {
				t.Fatalf("sign-in: %v", err)
			}
			if u.Name != tc.want {
				t.Errorf("name %q, want %q", u.Name, tc.want)
			}
			if _, _, err := a.Login("ana@example.com", "wrong"); err == nil {
				t.Error("control: a wrong password signs in")
			}
		})
	}
}

// Every failure is answered "invalid credentials". When the cause was the
// server's configuration, here the service account's password, nothing said
// so anywhere and the operator had no lead.
func TestLDAPConfigurationFailureIsLogged(t *testing.T) {
	url, ok := fakeLDAPS(t, map[string]string{
		"CN=ana,dc=example,dc=com":    "Ana-Secret-1",
		"cn=reader,dc=example,dc=com": "Reader-Secret-1",
	}, "Ana B.")
	if !ok {
		return
	}
	a := newTestLDAPAuth(t, core.LDAPAuth{URL: url, BaseDN: "dc=example,dc=com",
		BindDN: "cn=reader,dc=example,dc=com", BindPassword: "Outdated-Secret-1"}, "", "admin@example.com", "TestPass1234!")
	logged := captureDefaultLog(t)

	// Control: a user's typo is not an operator's problem.
	if _, _, err := a.Login("ana@example.com", "Mistyped-Secret-1"); err == nil {
		t.Fatal("control: a wrong password signs in")
	}
	if out := logged(); out != "" {
		t.Errorf("control: a wrong password is logged: %s", out)
	}
	if _, _, err := a.Login("ana@example.com", "Ana-Secret-1"); err == nil {
		t.Fatal("control: signs in without a working service account")
	}
	out := logged()
	if !strings.Contains(out, "LDAP service bind failed") {
		t.Errorf("the log does not name the cause: %q", out)
	}
	if strings.Contains(out, "Secret-1") {
		t.Errorf("a password is logged: %s", out)
	}
}

func TestLDAPLoginAnswersTheCurrentRole(t *testing.T) {
	url, ok := fakeLDAPS(t, map[string]string{"CN=ana,dc=example,dc=com": "Ana-Secret-1"}, "")
	if !ok {
		return
	}
	a := newTestLDAPAuth(t, core.LDAPAuth{URL: url, BaseDN: "dc=example,dc=com"}, "", "admin@example.com", "TestPass1234!")
	if u, _, err := a.Login("ana@example.com", "Ana-Secret-1"); err != nil || u.Role != string(core.RoleViewer) {
		t.Fatalf("control: first sign-in: %+v, %v", u, err)
	}
	setRole(t, a.local, "ana@example.com", core.RoleAdmin)
	u, token, err := a.Login("ana@example.com", "Ana-Secret-1")
	if err != nil {
		t.Fatal(err)
	}
	if u.Role != string(core.RoleAdmin) {
		t.Errorf("sign-in after the promotion answers role %q", u.Role)
	}
	if u, err := a.Authenticate(token); err != nil || u.Role != string(core.RoleAdmin) {
		t.Errorf("control: the session has %+v, %v", u, err)
	}
}

// Local accounts are the way in while the directory is down. One that accepts
// the connection and then stays silent, or hangs up like a load balancer
// without a backend, is down too: the first kept the sign-in waiting for ever,
// the second refused it.
func TestLDAPDeadDirectoryFallsBackToLocal(t *testing.T) {
	prev := ldapTimeout
	ldapTimeout = 200 * time.Millisecond
	defer func() { ldapTimeout = prev }()
	for _, tc := range []struct {
		name   string
		answer func(net.Conn)
	}{
		{"silent", func(c net.Conn) { _, _ = io.Copy(io.Discard, c) }},
		{"hangs up", func(c net.Conn) { _, _ = c.Read(make([]byte, 4096)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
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
					go func() { defer c.Close(); tc.answer(c) }()
				}
			}()
			a := newTestLDAPAuth(t, core.LDAPAuth{URL: "ldap://" + ln.Addr().String(), BaseDN: "dc=example,dc=com"},
				"", "admin@example.com", "TestPass1234!")
			done := make(chan error, 1)
			go func() {
				_, _, err := a.Login("admin@example.com", "TestPass1234!")
				done <- err
			}()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("the local administrator cannot sign in: %v", err)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("the sign-in still waits after 20s")
			}
			if _, _, err := a.Login("admin@example.com", "Wrong-Passw0rd!"); err == nil {
				t.Error("control: a wrong password signs in")
			}
		})
	}
}

// The configured administrator is a local account, so its directory sign-in is
// refused ("signs in with another method"), and the local password was refused
// while the directory was up. Everybody else starts as a viewer: nobody could
// manage the server.
func TestLDAPConfiguredAdminSignsInWithTheLocalPassword(t *testing.T) {
	url, ok := fakeLDAPS(t, map[string]string{
		"CN=admin,dc=example,dc=com": "Directory-Secret-1",
		"CN=ana,dc=example,dc=com":   "Ana-Secret-1",
	}, "")
	if !ok {
		return
	}
	a := newTestLDAPAuth(t, core.LDAPAuth{URL: url, BaseDN: "dc=example,dc=com"}, "", "admin@example.com", "TestPass1234!")
	admin, token, err := a.LoginFrom("Admin@example.com", "TestPass1234!", "203.0.113.5")
	if err != nil {
		t.Fatalf("the administrator cannot sign in: %v", err)
	}
	if u, err := a.Authenticate(token); err != nil || u.Role != "owner" || admin.Role != "owner" {
		t.Errorf("session = %+v, %v; signed in as %q, want owner", u, err, admin.Role)
	}
	if u, _, err := a.LoginFrom("ana@example.com", "Ana-Secret-1", "203.0.113.5"); err != nil || u.Role != "viewer" {
		t.Errorf("control: a directory user = %+v, %v", u, err)
	}
	if _, _, err := a.LoginFrom("ana@example.com", "TestPass1234!", "203.0.113.5"); err == nil {
		t.Error("control: a directory user signs in with the local password")
	}
	if _, _, err := a.LoginFrom("admin@example.com", "Directory-Secret-1", "203.0.113.5"); err == nil {
		t.Error("the directory takes over the administrator's account")
	}
	for range 5 {
		_, _, _ = a.LoginFrom("admin@example.com", "Wrong-Passw0rd!", "203.0.113.66")
	}
	if _, _, err := a.LoginFrom("admin@example.com", "TestPass1234!", "203.0.113.66"); err == nil {
		t.Error("control: guessing the local password is not limited")
	}
}

package probe

import (
	"context"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// serve runs handler on one accepted connection of a loopback listener and
// returns its address.
func serve(t *testing.T, handler func(net.Conn)) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		handler(c)
	}()
	return l.Addr().String()
}

func protocolSoul(addr, protocol string) *core.Soul {
	return &core.Soul{
		ID: "s", Name: "db", Type: core.CheckTCP, Target: addr,
		Timeout: core.Duration{Duration: 2 * time.Second},
		TCP:     &core.TCPConfig{Protocol: protocol},
	}
}

func mysqlPacket(seq byte, payload []byte) []byte {
	n := len(payload)
	return append([]byte{byte(n), byte(n >> 8), byte(n >> 16), seq}, payload...)
}

func mysqlGreeting() []byte {
	return mysqlPacket(0, append([]byte{10}, []byte("8.4.0-test\x00padding-that-is-ignored")...))
}

func mysqlERR(code uint16, msg string) []byte {
	return append([]byte{0xff, byte(code), byte(code >> 8), '#', 'H', 'Y', '0', '0', '0'}, msg...)
}

func TestTCPProtocolPostgres(t *testing.T) {
	cases := []struct {
		name   string
		answer []byte
		alive  bool
		want   string
	}{
		{"tls offered", []byte("S"), true, "TLS offered"},
		{"tls not offered", []byte("N"), true, "TLS not offered"},
		{"error response", []byte("E"), false, "error response"},
		{"not postgres", []byte("H"), false, "not a PostgreSQL server"},
		{"closes silently", nil, false, "did not answer"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			received := make(chan [8]byte, 1)
			addr := serve(t, func(c net.Conn) {
				var got [8]byte
				_, _ = c.Read(got[:])
				received <- got
				if tc.answer != nil {
					_, _ = c.Write(tc.answer)
				}
			})
			j, err := NewTCPChecker().Judge(context.Background(), protocolSoul(addr, "postgres"))
			if err != nil {
				t.Fatal(err)
			}
			if (j.Status == core.SoulAlive) != tc.alive || !strings.Contains(j.Message, tc.want) {
				t.Fatalf("status=%s message=%q, want alive=%v containing %q", j.Status, j.Message, tc.alive, tc.want)
			}
			if got := <-received; got != [8]byte{0, 0, 0, 8, 4, 210, 22, 47} {
				t.Fatalf("server received %v, want an SSLRequest", got)
			}
		})
	}
}

func TestTCPProtocolMySQL(t *testing.T) {
	cases := []struct {
		name  string
		serve func(net.Conn)
		alive bool
		want  string
	}{
		{"access denied is alive", func(c net.Conn) {
			_, _ = c.Write(mysqlGreeting())
			_, _, _ = readMySQLPacket(c)
			_, _ = c.Write(mysqlPacket(2, mysqlERR(1045, "Access denied")))
		}, true, "MySQL 8.4.0-test"},
		{"auth switch is alive", func(c net.Conn) {
			_, _ = c.Write(mysqlGreeting())
			_, _, _ = readMySQLPacket(c)
			_, _ = c.Write(mysqlPacket(2, []byte{0xfe, 'x', 0}))
		}, true, "MySQL 8.4.0-test"},
		{"host blocked at greeting is dead", func(c net.Conn) {
			_, _ = c.Write(mysqlPacket(0, mysqlERR(1129, "Host is blocked")))
		}, false, "error 1129"},
		{"too many connections after login is dead", func(c net.Conn) {
			_, _ = c.Write(mysqlGreeting())
			_, _, _ = readMySQLPacket(c)
			_, _ = c.Write(mysqlPacket(2, mysqlERR(1040, "Too many connections")))
		}, false, "error 1040"},
		{"not mysql", func(c net.Conn) {
			_, _ = c.Write(mysqlPacket(0, []byte("SSH-2.0-OpenSSH")))
		}, false, "not a MySQL server"},
		{"silent", func(net.Conn) {}, false, "did not greet"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			addr := serve(t, tc.serve)
			j, err := NewTCPChecker().Judge(context.Background(), protocolSoul(addr, "mysql"))
			if err != nil {
				t.Fatal(err)
			}
			if (j.Status == core.SoulAlive) != tc.alive || !strings.Contains(j.Message, tc.want) {
				t.Fatalf("status=%s message=%q, want alive=%v containing %q", j.Status, j.Message, tc.alive, tc.want)
			}
		})
	}
}

func TestTCPProtocolValidate(t *testing.T) {
	c := NewTCPChecker()
	ok := protocolSoul("127.0.0.1:5432", "postgres")
	if err := c.Validate(ok); err != nil {
		t.Fatalf("valid protocol rejected: %v", err)
	}
	bad := protocolSoul("127.0.0.1:5432", "oracle")
	if err := c.Validate(bad); err == nil {
		t.Fatal("unknown protocol accepted")
	}
	mixed := protocolSoul("127.0.0.1:5432", "mysql")
	mixed.TCP.Send = "x"
	if err := c.Validate(mixed); err == nil {
		t.Fatal("protocol combined with send accepted")
	}
}

// TestTCPProtocolRealServers runs the handshakes against real servers when
// ANUBIS_TEST_POSTGRES / ANUBIS_TEST_MYSQL name one (host:port).
func TestTCPProtocolRealServers(t *testing.T) {
	for _, tc := range []struct{ env, protocol, want string }{
		{"ANUBIS_TEST_POSTGRES", "postgres", "PostgreSQL answered"},
		{"ANUBIS_TEST_MYSQL", "mysql", "MySQL "},
	} {
		addr := os.Getenv(tc.env)
		if addr == "" {
			continue
		}
		t.Run(tc.protocol, func(t *testing.T) {
			j, err := NewTCPChecker().Judge(context.Background(), protocolSoul(addr, tc.protocol))
			if err != nil {
				t.Fatal(err)
			}
			if j.Status != core.SoulAlive || !strings.Contains(j.Message, tc.want) {
				t.Fatalf("status=%s message=%q", j.Status, j.Message)
			}
			t.Log(j.Message)
		})
	}
}

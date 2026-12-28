package probe

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func serveTCP(t *testing.T, handle func(net.Conn)) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				handle(conn)
			}()
		}
	}()
	return ln.Addr().String()
}

func judgeTCP(t *testing.T, addr string, timeout time.Duration, cfg core.TCPConfig) *core.Judgment {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	j, err := NewTCPChecker().Judge(ctx, &core.Soul{ID: "tcp", Type: core.CheckTCP, Target: addr,
		Timeout: core.Duration{Duration: timeout}, TCP: &cfg})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

// Mail servers delay their banner on purpose (postscreen waits 6s). The check
// gave up after a fixed 5s whatever the monitor's timeout was.
func TestTCPBannerWaitsForTheConfiguredTimeout(t *testing.T) {
	t.Parallel()
	addr := serveTCP(t, func(c net.Conn) {
		time.Sleep(5500 * time.Millisecond)
		_, _ = io.WriteString(c, "220 mail ready\r\n")
	})
	wantStatus(t, judgeTCP(t, addr, 10*time.Second, core.TCPConfig{BannerMatch: "220 mail"}), core.SoulAlive)
	wantStatus(t, judgeTCP(t, addr, time.Second, core.TCPConfig{BannerMatch: "220 mail"}), core.SoulDead)
}

func TestTCPExpectMatchesBeyondTheFirstLine(t *testing.T) {
	addr := serveTCP(t, func(c net.Conn) {
		_, _ = c.Read(make([]byte, 64))
		_, _ = io.WriteString(c, "HTTP/1.0 200 OK\r\nServer: probe\r\n")
		time.Sleep(20 * time.Millisecond)
		_, _ = io.WriteString(c, "\r\nready")
		_, _ = c.Read(make([]byte, 64)) // keep the connection open
	})
	for _, tc := range []struct {
		name string
		cfg  core.TCPConfig
		want core.SoulStatus
	}{
		{"control: first line", core.TCPConfig{ExpectRegex: "200 OK"}, core.SoulAlive},
		{"later line", core.TCPConfig{ExpectRegex: "Server: probe"}, core.SoulAlive},
		{"unterminated last line", core.TCPConfig{ExpectRegex: "ready"}, core.SoulAlive},
		{"banner_match on a later line", core.TCPConfig{BannerMatch: "server: probe"}, core.SoulAlive},
		{"both, on different lines", core.TCPConfig{BannerMatch: "http/1.0", ExpectRegex: "ready"}, core.SoulAlive},
		{"anchored to the first line", core.TCPConfig{ExpectRegex: `^HTTP/1\.0 200 OK\r\n$`}, core.SoulAlive},
		{"absent", core.TCPConfig{ExpectRegex: "absent"}, core.SoulDead},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.cfg.Send = "GET / HTTP/1.0\r\n\r\n"
			start := time.Now()
			wantStatus(t, judgeTCP(t, addr, time.Second, tc.cfg), tc.want)
			if d := time.Since(start); tc.want == core.SoulAlive && d > 500*time.Millisecond {
				t.Errorf("matched only after %s", d)
			}
		})
	}
}

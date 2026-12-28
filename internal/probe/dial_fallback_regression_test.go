package probe

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// testNameserver is where the process resolver sends its questions while a test
// uses useTestResolver. The resolver itself is set once, before any test runs:
// lookups of earlier tests may still be reading it in the background.
var testNameserver atomic.Pointer[string]

func init() {
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
		if addr := testNameserver.Load(); addr != nil {
			network, address = "udp4", *addr
		}
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}}
}

// useTestResolver points the process resolver at a local nameserver.
func useTestResolver(t *testing.T, zone dnsZone) {
	t.Helper()
	srv := startDNSTestServer(t, zone)
	testNameserver.Store(&srv.addr)
	t.Cleanup(func() { testNameserver.Store(nil) })
}

// Every client tries a name's next address when the first does not answer, for
// example an IPv6 address on a host without IPv6. The probe tried only one.
func TestDialTriesEveryResolvedAddress(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	a := func(name string, last byte) dnsmessage.Resource {
		return dnsRR(name, &dnsmessage.AResource{A: [4]byte{127, 0, 0, last}})
	}
	useTestResolver(t, func(q dnsmessage.Question, _ bool) (dnsmessage.Header, []dnsmessage.Resource) {
		name := q.Name.String()
		switch {
		case q.Type != dnsmessage.TypeA:
			return dnsmessage.Header{}, nil
		case name == "second.test.":
			return dnsmessage.Header{}, []dnsmessage.Resource{a(name, 9), a(name, 1)}
		case name == "first.test.":
			return dnsmessage.Header{}, []dnsmessage.Resource{a(name, 1), a(name, 9)}
		case name == "none.test.":
			return dnsmessage.Header{}, []dnsmessage.Resource{a(name, 8), a(name, 9)}
		case name == "mixed.test.":
			return dnsmessage.Header{}, []dnsmessage.Resource{a(name, 1), dnsRR(name, &dnsmessage.AResource{A: [4]byte{169, 254, 169, 254}})}
		}
		return dnsmessage.Header{RCode: dnsmessage.RCodeNameError}, nil
	})
	validator := &SSRFValidator{AllowPrivate: true}
	var hang bool
	dial := validator.WrapDialerContext(func(ctx context.Context, network, addr string) (net.Conn, error) {
		if host, _, _ := net.SplitHostPort(addr); hang && host == "127.0.0.9" {
			<-ctx.Done() // a host that drops packets
			return nil, ctx.Err()
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	})
	for _, tc := range []struct {
		name string
		hang bool
		ok   bool
	}{
		{"first.test", false, true}, {"second.test", false, true}, {"second.test", true, true},
		{"none.test", false, false}, {"mixed.test", false, false},
	} {
		hang = tc.hang
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		conn, err := dial(ctx, "tcp", net.JoinHostPort(tc.name, port))
		cancel()
		if (err == nil) != tc.ok {
			t.Errorf("%s (hang %v): err = %v, want success %v", tc.name, tc.hang, err, tc.ok)
		}
		if err == nil {
			conn.Close()
		}
	}
}

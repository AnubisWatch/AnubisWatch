package probe

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"golang.org/x/net/dns/dnsmessage"
)

// dnsZone answers one question on the test nameserver.
type dnsZone func(q dnsmessage.Question, do bool) (dnsmessage.Header, []dnsmessage.Resource)

type dnsTestServer struct {
	addr    string
	queries atomic.Int64
}

func startDNSTestServer(t *testing.T, zone dnsZone) *dnsTestServer {
	t.Helper()
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	srv := &dnsTestServer{addr: pc.LocalAddr().String()}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			srv.queries.Add(1)
			var query dnsmessage.Message
			if query.Unpack(buf[:n]) != nil || len(query.Questions) != 1 {
				continue
			}
			do := false
			for _, extra := range query.Additionals {
				if extra.Header.Type == dnsmessage.TypeOPT {
					do = extra.Header.DNSSECAllowed()
				}
			}
			header, answers := zone(query.Questions[0], do)
			header.ID, header.Response, header.RecursionAvailable = query.ID, true, true
			reply := dnsmessage.Message{Header: header, Questions: query.Questions, Answers: answers}
			out, err := reply.Pack()
			if err != nil {
				t.Errorf("pack reply: %v", err)
				return
			}
			_, _ = pc.WriteTo(out, from)
		}
	}()
	return srv
}

func dnsRR(name string, body dnsmessage.ResourceBody) dnsmessage.Resource {
	return dnsmessage.Resource{
		Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName(name), Class: dnsmessage.ClassINET, TTL: 60},
		Body:   body,
	}
}

func judgeDNS(t *testing.T, target, nameserver string, cfg core.DNSConfig) *core.Judgment {
	t.Helper()
	if cfg.Nameservers == nil {
		cfg.Nameservers = []string{nameserver}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	j, err := NewDNSChecker().Judge(ctx, &core.Soul{ID: "dns", Name: "dns", Type: core.CheckDNS, Target: target, DNS: &cfg})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func wantStatus(t *testing.T, j *core.Judgment, want core.SoulStatus) {
	t.Helper()
	if j.Status != want {
		t.Errorf("status = %s (%s), want %s", j.Status, j.Message, want)
	}
}

// A validating resolver sets AD only when the query asks for DNSSEC (RFC 6840
// section 5.7), so dnssec_validate reported every signed domain as unsigned.
func TestDNSSECQueryAsksForDNSSEC(t *testing.T) {
	zone := func(signed bool) dnsZone {
		return func(_ dnsmessage.Question, do bool) (dnsmessage.Header, []dnsmessage.Resource) {
			return dnsmessage.Header{AuthenticData: do && signed}, []dnsmessage.Resource{
				dnsRR("signed.test.", &dnsmessage.AResource{A: [4]byte{192, 0, 2, 1}}),
			}
		}
	}
	cfg := core.DNSConfig{RecordType: "A", DNSSECValidate: true}
	wantStatus(t, judgeDNS(t, "signed.test", startDNSTestServer(t, zone(true)).addr, cfg), core.SoulAlive)
	wantStatus(t, judgeDNS(t, "signed.test", startDNSTestServer(t, zone(false)).addr, cfg), core.SoulDead)
}

func TestDNSSOARecordCanBeChecked(t *testing.T) {
	srv := startDNSTestServer(t, func(q dnsmessage.Question, _ bool) (dnsmessage.Header, []dnsmessage.Resource) {
		if q.Type != dnsmessage.TypeSOA {
			return dnsmessage.Header{}, nil
		}
		return dnsmessage.Header{}, []dnsmessage.Resource{dnsRR("zone.test.", &dnsmessage.SOAResource{
			NS: dnsmessage.MustNewName("ns1.zone.test."), MBox: dnsmessage.MustNewName("admin.zone.test."),
			Serial: 2026122801, Refresh: 7200, Retry: 3600, Expire: 1209600, MinTTL: 300,
		})}
	})
	soa := "ns1.zone.test. admin.zone.test. 2026122801 7200 3600 1209600 300"
	wantStatus(t, judgeDNS(t, "zone.test", srv.addr, core.DNSConfig{RecordType: "SOA"}), core.SoulAlive)
	wantStatus(t, judgeDNS(t, "zone.test", srv.addr, core.DNSConfig{RecordType: "SOA", Expected: []string{soa}}), core.SoulAlive)
	wantStatus(t, judgeDNS(t, "zone.test", srv.addr, core.DNSConfig{RecordType: "SOA", Expected: []string{"other"}}), core.SoulDead)
}

func TestDNSCNAMEReportsTheRecordItself(t *testing.T) {
	cname := func(from, to string) dnsmessage.Resource {
		return dnsRR(from, &dnsmessage.CNAMEResource{CNAME: dnsmessage.MustNewName(to)})
	}
	a := func(name string) dnsmessage.Resource {
		return dnsRR(name, &dnsmessage.AResource{A: [4]byte{192, 0, 2, 1}})
	}
	srv := startDNSTestServer(t, func(q dnsmessage.Question, _ bool) (dnsmessage.Header, []dnsmessage.Resource) {
		address := q.Type == dnsmessage.TypeA
		switch q.Name.String() {
		case "direct.test.":
			if address {
				return dnsmessage.Header{}, []dnsmessage.Resource{cname("direct.test.", "edge.test."), a("edge.test.")}
			}
			return dnsmessage.Header{}, []dnsmessage.Resource{cname("direct.test.", "edge.test.")}
		case "chain.test.":
			if address {
				return dnsmessage.Header{}, []dnsmessage.Resource{cname("chain.test.", "cdn.test."), cname("cdn.test.", "edge.test."), a("edge.test.")}
			}
			return dnsmessage.Header{}, []dnsmessage.Resource{cname("chain.test.", "cdn.test.")}
		case "txtonly.test.": // a DKIM or ACME delegation: the target has no address
			return dnsmessage.Header{}, []dnsmessage.Resource{cname("txtonly.test.", "keys.test.")}
		case "removed.test.": // the CNAME is gone, an A record took its place
			if address {
				return dnsmessage.Header{}, []dnsmessage.Resource{a("removed.test.")}
			}
		}
		return dnsmessage.Header{}, nil
	})
	for _, tc := range []struct {
		name, target string
		expected     []string
		want         core.SoulStatus
	}{
		{"control: one hop", "direct.test", []string{"edge.test"}, core.SoulAlive},
		{"control: wrong target", "direct.test", []string{"other.test"}, core.SoulDead},
		{"chain names its first hop", "chain.test", []string{"cdn.test"}, core.SoulAlive},
		{"chain names its end", "chain.test", []string{"edge.test"}, core.SoulAlive},
		{"target without an address", "txtonly.test", []string{"keys.test"}, core.SoulAlive},
		{"no CNAME record", "removed.test", nil, core.SoulDead},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantStatus(t, judgeDNS(t, tc.target, srv.addr, core.DNSConfig{RecordType: "CNAME", Expected: tc.expected}), tc.want)
		})
	}
}

// A check of a name listed in /etc/hosts must still ask the nameserver.
func TestDNSCheckAsksTheNameserver(t *testing.T) {
	if addrs, err := net.LookupHost("localhost"); err != nil || len(addrs) == 0 {
		t.Skip("localhost is not in the hosts file")
	}
	refused := startDNSTestServer(t, func(dnsmessage.Question, bool) (dnsmessage.Header, []dnsmessage.Resource) {
		return dnsmessage.Header{RCode: dnsmessage.RCodeNameError}, nil
	})
	control := judgeDNS(t, "gone.test", refused.addr, core.DNSConfig{RecordType: "A"})
	wantStatus(t, control, core.SoulDead)
	before := refused.queries.Load()
	j := judgeDNS(t, "localhost", refused.addr, core.DNSConfig{RecordType: "A"})
	wantStatus(t, j, core.SoulDead)
	if refused.queries.Load() == before {
		t.Error("the nameserver was never asked")
	}
}

func TestDNSExpectedIPv6Spelling(t *testing.T) {
	srv := startDNSTestServer(t, func(q dnsmessage.Question, _ bool) (dnsmessage.Header, []dnsmessage.Resource) {
		if q.Type != dnsmessage.TypeAAAA {
			return dnsmessage.Header{}, nil
		}
		return dnsmessage.Header{}, []dnsmessage.Resource{dnsRR("six.test.", &dnsmessage.AAAAResource{
			AAAA: [16]byte(net.ParseIP("2001:db8::1")),
		})}
	})
	for expected, want := range map[string]core.SoulStatus{
		"2001:db8::1": core.SoulAlive, "2001:DB8:0:0:0:0:0:1": core.SoulAlive, "2001:db8::2": core.SoulDead,
	} {
		j := judgeDNS(t, "six.test", srv.addr, core.DNSConfig{RecordType: "AAAA", Expected: []string{expected}})
		if j.Status != want {
			t.Errorf("expected %s: status = %s (%s), want %s", expected, j.Status, j.Message, want)
		}
	}
}

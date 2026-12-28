package probe

import (
	"net"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"golang.org/x/net/dns/dnsmessage"
)

func addressZone(answers bool) dnsZone {
	return func(q dnsmessage.Question, _ bool) (dnsmessage.Header, []dnsmessage.Resource) {
		if !answers {
			return dnsmessage.Header{RCode: dnsmessage.RCodeNameError}, nil
		}
		if q.Type != dnsmessage.TypeA {
			return dnsmessage.Header{}, nil
		}
		return dnsmessage.Header{}, []dnsmessage.Resource{dnsRR(q.Name.String(), &dnsmessage.AResource{A: [4]byte{192, 0, 2, 7}})}
	}
}

// silentNameserver takes queries and never answers.
func silentNameserver(t *testing.T) string {
	t.Helper()
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	return pc.LocalAddr().String()
}

// One nameserver that is down says nothing about the domain, as long as another
// one of the list answers. A clear "no such name" does.
func TestDNSAsksTheNextNameserverWhenOneIsDown(t *testing.T) {
	good := startDNSTestServer(t, addressZone(true)).addr
	missing := startDNSTestServer(t, addressZone(false)).addr
	for _, tc := range []struct {
		name        string
		nameservers []string
		want        core.SoulStatus
	}{
		{"first answers (control)", []string{good, silentNameserver(t)}, core.SoulAlive},
		{"first is silent", []string{silentNameserver(t), good}, core.SoulAlive},
		{"first says there is no such name", []string{missing, good}, core.SoulDead},
		{"none answers", []string{silentNameserver(t), silentNameserver(t)}, core.SoulDead},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantStatus(t, judgeDNS(t, "app.test", "", core.DNSConfig{RecordType: "A", Nameservers: tc.nameservers}), tc.want)
		})
	}
}

func TestDNSPropagationStatus(t *testing.T) {
	good := startDNSTestServer(t, addressZone(true)).addr
	missing := startDNSTestServer(t, addressZone(false)).addr
	missing2 := startDNSTestServer(t, addressZone(false)).addr
	for _, tc := range []struct {
		name        string
		nameservers []string
		dnssec      bool
		want        core.SoulStatus
	}{
		{"everywhere (control)", []string{good}, false, core.SoulAlive},
		{"on one of two (control)", []string{good, missing}, false, core.SoulDegraded},
		{"one is silent and must not use up the time", []string{silentNameserver(t), good}, false, core.SoulDegraded},
		{"nowhere", []string{missing, missing2}, false, core.SoulDead},
		{"unsigned although dnssec_validate is on", []string{good}, true, core.SoulDead},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantStatus(t, judgeDNS(t, "app.test", "", core.DNSConfig{RecordType: "A", Nameservers: tc.nameservers,
				PropagationCheck: true, DNSSECValidate: tc.dnssec}), tc.want)
		})
	}
}

// These can only ever be down. Say what is wrong with the setting instead of
// blaming the service.
func TestSettingsThatCannotPassAreConfigErrors(t *testing.T) {
	for _, tc := range []struct {
		name    string
		checker Checker
		soul    core.Soul
		field   string
	}{
		{"udp with a payload (control)", NewUDPChecker(), core.Soul{Target: "127.0.0.1:53", UDP: &core.UDPConfig{SendHex: "00"}}, ""},
		{"udp without one", NewUDPChecker(), core.Soul{Target: "127.0.0.1:53", UDP: &core.UDPConfig{}}, "udp.send_hex"},
		{"head (control)", NewHTTPChecker(), core.Soul{Target: "http://127.0.0.1/", HTTP: &core.HTTPConfig{Method: "HEAD"}}, ""},
		{"get with a body check (control)", NewHTTPChecker(), core.Soul{Target: "http://127.0.0.1/", HTTP: &core.HTTPConfig{Method: "GET", BodyContains: "ok"}}, ""},
		{"head with a body check", NewHTTPChecker(), core.Soul{Target: "http://127.0.0.1/", HTTP: &core.HTTPConfig{Method: "HEAD", BodyContains: "ok"}}, "http.method"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.checker.Validate(&tc.soul)
			if tc.field == "" && err != nil || tc.field != "" && (err == nil || !strings.Contains(err.Error(), tc.field)) {
				t.Errorf("Validate = %v, want an error about %q", err, tc.field)
			}
		})
	}
}

package probe

import (
	"context"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

type icmpPacket struct {
	data []byte
	from net.Addr
}

// fakeICMPNet answers each echo request with what respond returns.
type fakeICMPNet struct {
	respond  func(n int, echo *icmp.Echo, dst net.Addr) []icmpPacket
	inbox    chan icmpPacket
	deadline time.Time
	sent     int
	dst      net.Addr
}

func (f *fakeICMPNet) WriteTo(b []byte, dst net.Addr) (int, error) {
	proto := 1
	if b[0] == 128 {
		proto = 58
	}
	msg, err := icmp.ParseMessage(proto, b)
	if err != nil {
		return 0, err
	}
	f.dst = dst
	for _, p := range f.respond(f.sent, msg.Body.(*icmp.Echo), dst) {
		f.inbox <- p
	}
	f.sent++
	return len(b), nil
}

func (f *fakeICMPNet) ReadFrom(b []byte) (int, net.Addr, error) {
	timer := time.NewTimer(time.Until(f.deadline))
	defer timer.Stop()
	select {
	case p := <-f.inbox:
		return copy(b, p.data), p.from, nil
	case <-timer.C:
		return 0, nil, os.ErrDeadlineExceeded
	}
}
func (f *fakeICMPNet) SetReadDeadline(t time.Time) error { f.deadline = t; return nil }
func (f *fakeICMPNet) Close() error                      { return nil }

func icmpReply(id, seq int, from net.Addr) icmpPacket {
	msg := icmp.Message{Type: ipv4.ICMPTypeEchoReply, Body: &icmp.Echo{ID: id, Seq: seq, Data: []byte("AnubisWatch")}}
	if ip, ok := from.(*net.IPAddr); ok && ip.IP.To4() == nil {
		msg.Type = ipv6.ICMPTypeEchoReply
	}
	data, _ := msg.Marshal(nil)
	return icmpPacket{data, from}
}

func judgeICMP(t *testing.T, target string, cfg core.ICMPConfig, respond func(int, *icmp.Echo, net.Addr) []icmpPacket) (*core.Judgment, *fakeICMPNet) {
	t.Helper()
	fake := &fakeICMPNet{respond: respond, inbox: make(chan icmpPacket, 64)}
	previous := listenICMP
	listenICMP = func(string) (icmpConn, error) { return fake, nil }
	defer func() { listenICMP = previous }()
	cfg.Privileged = true
	cfg.Interval = core.Duration{Duration: 10 * time.Millisecond}
	soul := &core.Soul{ID: "icmp", Type: core.CheckICMP, Target: target, Timeout: core.Duration{Duration: 400 * time.Millisecond}, ICMP: &cfg}
	ctx, cancel := context.WithTimeout(context.Background(), soul.Timeout.Duration)
	defer cancel()
	j, err := NewICMPChecker().Judge(ctx, soul)
	if err != nil {
		t.Fatal(err)
	}
	return j, fake
}

func echoBack(_ int, echo *icmp.Echo, dst net.Addr) []icmpPacket {
	return []icmpPacket{icmpReply(echo.ID, echo.Seq, dst)}
}

// Waiting the whole timeout for one packet left no time for the others, so a
// single loss was reported as an outage whatever max_loss_percent said.
func TestICMPOneLostPacketIsNotAnOutage(t *testing.T) {
	loseFirst := func(n int, echo *icmp.Echo, dst net.Addr) []icmpPacket {
		if n == 0 {
			return nil
		}
		return echoBack(n, echo, dst)
	}
	j, _ := judgeICMP(t, "127.0.0.1", core.ICMPConfig{Count: 5, MaxLossPercent: 20}, echoBack)
	wantStatus(t, j, core.SoulAlive)
	j, _ = judgeICMP(t, "127.0.0.1", core.ICMPConfig{Count: 5, MaxLossPercent: 20}, loseFirst)
	wantStatus(t, j, core.SoulAlive)
	if j.Details.PacketsSent != 5 || j.Details.PacketsReceived != 4 {
		t.Errorf("sent %d, received %d, want 5 and 4", j.Details.PacketsSent, j.Details.PacketsReceived)
	}
	j, _ = judgeICMP(t, "127.0.0.1", core.ICMPConfig{Count: 5, MaxLossPercent: 10}, loseFirst)
	wantStatus(t, j, core.SoulDegraded)
	j, _ = judgeICMP(t, "127.0.0.1", core.ICMPConfig{Count: 5}, func(int, *icmp.Echo, net.Addr) []icmpPacket { return nil })
	wantStatus(t, j, core.SoulDead)
}

// A raw socket receives every reply that reaches this machine, including the
// answers to other monitors' pings.
func TestICMPForeignRepliesDoNotCount(t *testing.T) {
	other := &net.IPAddr{IP: net.IPv4(127, 0, 0, 9)}
	for name, respond := range map[string]func(int, *icmp.Echo, net.Addr) []icmpPacket{
		"another host": func(_ int, echo *icmp.Echo, _ net.Addr) []icmpPacket {
			return []icmpPacket{icmpReply(echo.ID, echo.Seq, other)}
		},
		"another pinger": func(_ int, echo *icmp.Echo, dst net.Addr) []icmpPacket {
			return []icmpPacket{icmpReply(echo.ID^0x55, echo.Seq, dst)}
		},
	} {
		j, _ := judgeICMP(t, "127.0.0.1", core.ICMPConfig{Count: 2}, respond)
		if j.Status != core.SoulDead {
			t.Errorf("%s: status = %s (%s), want dead", name, j.Status, j.Message)
		}
	}
	// Noise in front of the real answer must not cost it either.
	j, _ := judgeICMP(t, "127.0.0.1", core.ICMPConfig{Count: 2}, func(n int, echo *icmp.Echo, dst net.Addr) []icmpPacket {
		return append([]icmpPacket{icmpReply(echo.ID, echo.Seq, other)}, echoBack(n, echo, dst)...)
	})
	wantStatus(t, j, core.SoulAlive)
	if j.Details.PacketsReceived != 2 {
		t.Errorf("received %d, want 2", j.Details.PacketsReceived)
	}
}

func TestICMPIPv6OptionPicksTheIPv6Address(t *testing.T) {
	useTestResolver(t, func(q dnsmessage.Question, _ bool) (dnsmessage.Header, []dnsmessage.Resource) {
		if q.Type == dnsmessage.TypeAAAA {
			return dnsmessage.Header{}, []dnsmessage.Resource{dnsRR("dual.test.", &dnsmessage.AAAAResource{AAAA: [16]byte(net.IPv6loopback)})}
		}
		return dnsmessage.Header{}, []dnsmessage.Resource{dnsRR("dual.test.", &dnsmessage.AResource{A: [4]byte{127, 0, 0, 1}})}
	})
	for _, v6 := range []bool{false, true} {
		j, fake := judgeICMP(t, "dual.test", core.ICMPConfig{Count: 1, IPv6: v6}, echoBack)
		wantStatus(t, j, core.SoulAlive)
		if fake.dst == nil || strings.Contains(fake.dst.String(), ":") != v6 {
			t.Errorf("ipv6 %v pinged %v", v6, fake.dst)
		}
	}
}

func TestICMPAndDNSAcceptFullIPv6Literals(t *testing.T) {
	for _, target := range []string{"::1", "0:0:0:0:0:0:0:1"} {
		if err := NewICMPChecker().Validate(&core.Soul{Type: core.CheckICMP, Target: target}); err != nil {
			t.Errorf("icmp %s: %v", target, err)
		}
		if err := NewDNSChecker().Validate(&core.Soul{Type: core.CheckDNS, Target: target}); err != nil {
			t.Errorf("dns %s: %v", target, err)
		}
	}
	strict := &SSRFValidator{}
	previous := DefaultValidator.Swap(strict)
	defer DefaultValidator.Store(previous)
	if err := NewICMPChecker().Validate(&core.Soul{Type: core.CheckICMP, Target: "::1"}); err == nil {
		t.Error("loopback was not blocked")
	}
}

// The real unprivileged socket, where this machine allows one.
func TestICMPLoopbackPing(t *testing.T) {
	conn, err := icmp.ListenPacket("udp4", "")
	if err != nil {
		t.Skip("unprivileged ping is not allowed here")
	}
	conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	j, err := NewICMPChecker().Judge(ctx, &core.Soul{ID: "lo", Type: core.CheckICMP, Target: "127.0.0.1",
		Timeout: core.Duration{Duration: 2 * time.Second},
		ICMP:    &core.ICMPConfig{Count: 3, Interval: core.Duration{Duration: 10 * time.Millisecond}}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, j, core.SoulAlive)
	if j.Details.PacketsReceived != 3 {
		t.Errorf("received %d, want 3", j.Details.PacketsReceived)
	}
}

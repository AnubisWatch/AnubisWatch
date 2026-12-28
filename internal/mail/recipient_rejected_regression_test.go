package mail

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

// relay refuses the recipients in refused, and hangs up on QUIT without an
// answer when rude. It reports each message it accepted.
func relay(t *testing.T, refused string, rude bool) (int, <-chan []string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	accepted := make(chan []string, 4)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		r := bufio.NewReader(conn)
		say := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
		say("220 relay")
		var to []string
		for data := false; ; {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimSpace(line)
			switch {
			case data && line == ".":
				data = false
				accepted <- to
				say("250 queued")
			case data:
			case strings.HasPrefix(line, "RCPT") && refused != "" && strings.Contains(line, refused):
				say("550 no such user")
			case strings.HasPrefix(line, "RCPT"):
				to = append(to, line)
				say("250 ok")
			case line == "DATA":
				data = true
				say("354 go")
			case line == "QUIT":
				if !rude {
					say("221 bye")
				}
				return
			default:
				say("250 ok")
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, accepted
}

func sendTo(t *testing.T, port int, to ...string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return SendRaw(ctx, Server{Host: "127.0.0.1", Port: port}, "a@example.com", to, []byte("Subject: x\r\n\r\nx"))
}

// One address that no longer exists kept the alert from everybody else.
func TestOneRefusedRecipientDoesNotStopTheOthers(t *testing.T) {
	port, accepted := relay(t, "gone@", false)
	err := sendTo(t, port, "gone@example.com", "ops@example.com")
	select {
	case to := <-accepted:
		if len(to) != 1 {
			t.Errorf("recipients = %v", to)
		}
	default:
		t.Errorf("ops@example.com got nothing: %v", err)
	}
	port, _ = relay(t, "gone@", false)
	if err := sendTo(t, port, "gone@example.com"); err == nil {
		t.Error("control: nobody was reached, but no error")
	}
}

// The message is accepted once DATA is answered. Reporting a failed QUIT made
// the sender deliver the same mail again and again.
func TestHangupAfterAcceptedMessageIsNotAFailure(t *testing.T) {
	for _, rude := range []bool{false, true} {
		port, accepted := relay(t, "", rude)
		err := sendTo(t, port, "ops@example.com")
		if len(accepted) != 1 || err != nil {
			t.Errorf("hang up=%v: accepted=%d, err=%v; want 1 and no error", rude, len(accepted), err)
		}
	}
}

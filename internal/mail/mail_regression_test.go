package mail

import (
	"context"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/mail/mailtest"
)

func TestSendRawRejectsUnknownTLSMode(t *testing.T) {
	srv := mailtest.NewServer(t)
	msg := []byte("From: a@example.com\r\nTo: b@example.com\r\nSubject: test\r\n\r\nhi\r\n")

	for _, bad := range []string{"tls", "ssl", "required"} {
		err := SendRaw(context.Background(), Server{
			Host: srv.Host(), Port: srv.Port(), TLS: bad,
		}, "a@example.com", []string{"b@example.com"}, msg)
		if err == nil || !strings.Contains(err.Error(), "unknown SMTP TLS mode") {
			t.Fatalf("TLS=%q: err=%v, want unknown SMTP TLS mode error", bad, err)
		}
	}
	if got := len(srv.Messages()); got != 0 {
		t.Fatalf("unknown TLS modes delivered %d messages", got)
	}

	// Whitespace-padded valid mode must still be enforced, not downgraded.
	err := SendRaw(context.Background(), Server{
		Host: srv.Host(), Port: srv.Port(), TLS: " STARTTLS ",
	}, "a@example.com", []string{"b@example.com"}, msg)
	if err == nil || !strings.Contains(err.Error(), "does not offer STARTTLS") {
		t.Fatalf("TLS=%q: err=%v, want STARTTLS error", " STARTTLS ", err)
	}
}

package mail

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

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

type gatedCloseSender struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
	err     error
}

func (g *gatedCloseSender) Send(ctx context.Context, msg Message) error {
	g.once.Do(func() { close(g.started) })
	<-ctx.Done()
	if g.release != nil {
		<-g.release
		return g.err
	}
	return ctx.Err()
}

func TestQueueCloseStopsTimersAndSkipsShutdownRetry(t *testing.T) {
	t.Run("in-flight send canceled by Close schedules no retry", func(t *testing.T) {
		var logs bytes.Buffer
		gs := &gatedCloseSender{started: make(chan struct{})}
		q := NewQueue(gs, slog.New(slog.NewTextHandler(&logs, nil)), QueueOptions{
			Workers:     1,
			RetryDelays: []time.Duration{time.Hour},
		})
		if !q.Enqueue(Message{To: "a@example.com", Kind: "reset"}) {
			t.Fatal("Enqueue refused")
		}
		<-gs.started
		q.Close()

		q.mu.Lock()
		remainingTimers := len(q.timers)
		q.mu.Unlock()
		if remainingTimers != 0 {
			t.Fatalf("Close left %d pending retry timers", remainingTimers)
		}
		if strings.Contains(logs.String(), "will retry") {
			t.Fatalf("Close scheduled retry: %s", logs.String())
		}
	})

	t.Run("stale transient error returning during Close schedules no retry", func(t *testing.T) {
		var logs bytes.Buffer
		gs := &gatedCloseSender{
			started: make(chan struct{}),
			release: make(chan struct{}),
			err:     errors.New("transient"),
		}
		q := NewQueue(gs, slog.New(slog.NewTextHandler(&logs, nil)), QueueOptions{
			Workers:     1,
			RetryDelays: []time.Duration{time.Hour},
		})
		q.Enqueue(Message{To: "a@example.com", Kind: "reset"})
		<-gs.started
		done := make(chan struct{})
		go func() {
			q.Close()
			close(done)
		}()
		close(gs.release)
		<-done

		q.mu.Lock()
		remainingTimers := len(q.timers)
		q.mu.Unlock()
		if remainingTimers != 0 {
			t.Fatalf("Close left %d pending retry timers", remainingTimers)
		}
		if strings.Contains(logs.String(), "will retry") {
			t.Fatalf("stale send scheduled retry during Close: %s", logs.String())
		}
	})

	t.Run("pending retry timer is stopped and cleared on Close", func(t *testing.T) {
		failed := make(chan struct{})
		var once sync.Once
		sender := senderFunc(func(ctx context.Context, msg Message) error {
			once.Do(func() { close(failed) })
			return errors.New("transient")
		})
		q := NewQueue(sender, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), QueueOptions{
			Workers:     1,
			RetryDelays: []time.Duration{time.Hour},
		})
		q.Enqueue(Message{To: "a@example.com", Kind: "pending"})
		<-failed
		// Wait deterministically until worker has registered the timer.
		deadline := time.Now().Add(2 * time.Second)
		for {
			q.mu.Lock()
			n := len(q.timers)
			q.mu.Unlock()
			if n == 1 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("retry timer was never registered")
			}
			time.Sleep(time.Millisecond)
		}
		q.Close()
		q.mu.Lock()
		remainingTimers := len(q.timers)
		q.mu.Unlock()
		if remainingTimers != 0 {
			t.Fatalf("Close left %d pending timers", remainingTimers)
		}
	})
}

type senderFunc func(ctx context.Context, msg Message) error

func (f senderFunc) Send(ctx context.Context, msg Message) error { return f(ctx, msg) }

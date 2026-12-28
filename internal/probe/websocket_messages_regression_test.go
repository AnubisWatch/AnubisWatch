package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/coder/websocket"
)

func judgeWS(t *testing.T, cfg core.WebSocketConfig, handle func(context.Context, *websocket.Conn)) *core.Judgment {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		handle(r.Context(), c)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	j, err := NewWebSocketChecker().Judge(ctx, &core.Soul{ID: "ws", Type: core.CheckWebSocket,
		Target: "ws" + strings.TrimPrefix(srv.URL, "http"), Timeout: core.Duration{Duration: 2 * time.Second}, WebSocket: &cfg})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

// expect_contains was ignored unless send was set as well.
func TestWebSocketExpectWithoutSend(t *testing.T) {
	greet := func(text string) func(context.Context, *websocket.Conn) {
		return func(ctx context.Context, c *websocket.Conn) {
			_ = c.Write(ctx, websocket.MessageText, []byte(text))
			_, _, _ = c.Read(ctx)
		}
	}
	cfg := core.WebSocketConfig{ExpectContains: "ready"}
	wantStatus(t, judgeWS(t, cfg, greet("service ready")), core.SoulAlive)
	wantStatus(t, judgeWS(t, cfg, greet("database down")), core.SoulDead)
}

// A feed that pushes data keeps doing so between our ping and its pong.
func TestWebSocketPingOnABusyFeed(t *testing.T) {
	j := judgeWS(t, core.WebSocketConfig{PingCheck: true}, func(ctx context.Context, c *websocket.Conn) {
		for range 3 {
			_ = c.Write(ctx, websocket.MessageText, []byte("tick"))
		}
		_, _, _ = c.Read(ctx) // answers pings
	})
	wantStatus(t, j, core.SoulAlive)
	quiet := judgeWS(t, core.WebSocketConfig{PingCheck: true}, func(ctx context.Context, c *websocket.Conn) { _, _, _ = c.Read(ctx) })
	wantStatus(t, quiet, core.SoulAlive)
}

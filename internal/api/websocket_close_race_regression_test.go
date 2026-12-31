package api

import (
	"context"
	"sync"
	"testing"
)

// The server closed a client's queue while a reply was being put into it.
func TestReplyDuringClose(t *testing.T) {
	for range 200 {
		s := NewWebSocketServer(newTestLogger(), &mockAuthenticator{}, nil)
		s.Start()
		c := &WSClient{ID: "c", server: s, send: make(chan []byte, 8), Rooms: map[string]bool{}, ctx: context.Background()}
		s.mu.Lock()
		s.clients[c.ID] = c
		s.mu.Unlock()
		var wg sync.WaitGroup
		wg.Go(func() {
			for range 4 {
				c.reply([]byte("x"))
			}
		})
		s.Stop()
		wg.Wait()
	}
}

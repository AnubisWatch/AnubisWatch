package api

import (
	"errors"
	"fmt"
	"testing"

	"github.com/coder/websocket"
)

// Regression: every closed dashboard tab was logged as an error, which hid
// the real ones.
func TestClosedTabIsNotAnError(t *testing.T) {
	for status, want := range map[websocket.StatusCode]bool{
		websocket.StatusNormalClosure: true,
		websocket.StatusGoingAway:     true,
		websocket.StatusNoStatusRcvd:  true,
		websocket.StatusProtocolError: false,
		websocket.StatusMessageTooBig: false,
		websocket.StatusInternalError: false,
	} {
		err := fmt.Errorf("failed to get reader: %w", websocket.CloseError{Code: status})
		if got := ordinaryClose(err); got != want {
			t.Errorf("ordinaryClose(%v) = %v, want %v", status, got, want)
		}
	}
	if !ordinaryClose(errors.New("connection reset")) {
		t.Error("a lost connection counts as an error")
	}
}

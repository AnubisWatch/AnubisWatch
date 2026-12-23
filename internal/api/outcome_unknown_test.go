package api

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// A write whose leader changed in flight may have been saved. Answering "retry
// shortly" made clients create the same rule twice.
func TestLeaderUnavailableSaysWhenTheOutcomeIsUnknown(t *testing.T) {
	s := &RESTServer{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for _, tc := range []struct{ raftCode, code, retryAfter string }{
		{core.ErrNoLeader, "", "2"},
		{core.ErrNotLeader, "", "2"},
		{core.ErrLeadershipLost, "outcome_unknown", ""},
	} {
		rec := httptest.NewRecorder()
		ctx := &Context{Request: httptest.NewRequest(http.MethodPost, "/api/v1/rules", nil), Response: rec}
		handled, err := s.leaderUnavailable(ctx, fmt.Errorf("save rule: %w", &core.RaftError{Code: tc.raftCode, Message: "x"}))
		if !handled || err != nil {
			t.Fatalf("%s: handled=%v err=%v", tc.raftCode, handled, err)
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if rec.Code != http.StatusServiceUnavailable || body["code"] != tc.code || rec.Header().Get("Retry-After") != tc.retryAfter {
			t.Errorf("%s: %d %v Retry-After=%q", tc.raftCode, rec.Code, body, rec.Header().Get("Retry-After"))
		}
	}
}

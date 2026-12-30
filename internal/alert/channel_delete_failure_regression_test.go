package alert

import (
	"errors"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type testChannelDeleteFixture struct {
	*mockAlertStorage
	err error
}

func (s *testChannelDeleteFixture) DeleteChannel(id, ws string) error {
	if s.err != nil {
		return s.err
	}
	return s.mockAlertStorage.DeleteChannel(id, ws)
}

func TestChannelDeleteFailure(t *testing.T) {
	run := func(fail, retry bool) bool {
		store := &testChannelDeleteFixture{mockAlertStorage: &mockAlertStorage{channels: map[string]*core.AlertChannel{}}}
		m := NewManager(store, newTestLogger())
		r := &core.AlertChannel{ID: "r", WorkspaceID: "tenant", Enabled: true}
		m.channels[r.ID] = r
		store.channels[r.ID] = r
		if fail {
			store.err = errors.New("write failed")
		}
		err := m.DeleteChannelWithWorkspace("r", "tenant")
		active, _ := m.GetChannel("r")
		if !fail {
			return err == nil && active == nil && store.channels["r"] == nil
		}
		if !errors.Is(err, store.err) || active != r || store.channels["r"] != r {
			return false
		}
		if retry {
			store.err = nil
			return m.DeleteChannel("r") == nil && len(m.ListChannels()) == 0
		}
		return true
	}
	for _, tc := range []struct {
		fail, retry bool
		want        bool
	}{
		{false, false, true},
		{true, false, true},
		{true, true, true},
		{false, true, true},
	} {
		if got := run(tc.fail, tc.retry); got != tc.want {
			t.Errorf("DeleteChannel case %+v returned %v", tc, got)
		}
	}
}

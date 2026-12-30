package alert

import (
	"errors"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type testRuleDeleteFixture struct {
	*mockAlertStorage
	err error
}

func (s *testRuleDeleteFixture) DeleteRule(id, ws string) error {
	if s.err != nil {
		return s.err
	}
	return s.mockAlertStorage.DeleteRule(id, ws)
}

func TestRuleDeleteFailure(t *testing.T) {
	run := func(fail, retry bool) bool {
		store := &testRuleDeleteFixture{mockAlertStorage: &mockAlertStorage{rules: map[string]*core.AlertRule{}}}
		m := NewManager(store, newTestLogger())
		r := &core.AlertRule{ID: "r", WorkspaceID: "tenant", Enabled: true}
		if err := m.RegisterRule(r); err != nil {
			t.Fatal(err)
		}
		if fail {
			store.err = errors.New("write failed")
		}
		err := m.DeleteRuleWithWorkspace("r", "tenant")
		active, _ := m.GetRule("r")
		if !fail {
			return err == nil && active == nil && store.rules["r"] == nil
		}
		if !errors.Is(err, store.err) || active != r || store.rules["r"] != r {
			return false
		}
		if retry {
			store.err = nil
			return m.DeleteRule("r") == nil && len(m.ListRules()) == 0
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
			t.Errorf("DeleteRule case %+v returned %v", tc, got)
		}
	}
}

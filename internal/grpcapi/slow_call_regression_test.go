package grpcapi

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	v1 "github.com/AnubisWatch/anubiswatch/internal/grpcapi/v1"
)

type gatedProbe struct {
	mockGRPCProbe
	started, release chan struct{}
}

func (p *gatedProbe) ForceCheck(id string) (*core.Judgment, error) {
	close(p.started)
	<-p.release
	return p.mockGRPCProbe.ForceCheck(id)
}

type gatedRegistrar struct {
	failingRegistrar
	started, release chan struct{}
}

func (r *gatedRegistrar) RegisterChannel(*core.AlertChannel) error {
	close(r.started)
	<-r.release
	return nil
}

func finishes(t *testing.T, what string, call func() error) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- call() }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("%s: %v", what, err)
		}
	case <-time.After(3 * time.Second):
		t.Errorf("%s waited for an unrelated slow call", what)
	}
}

// One forced check of a slow target held up every write, and through the
// waiting write every read.
func TestForcedCheckDoesNotHoldUpOtherCalls(t *testing.T) {
	store := newMockGRPCStore()
	store.souls["s1"] = &core.Soul{ID: "s1", Name: "slow", WorkspaceID: "default"}
	p := &gatedProbe{started: make(chan struct{}), release: make(chan struct{})}
	srv := NewServer(":0", store, p, &mockAuthenticator{}, nil, nil, false)
	checked := make(chan error, 1)
	go func() {
		_, err := srv.JudgeSoul(testUserContext(), &v1.JudgeSoulRequest{SoulId: "s1"})
		checked <- err
	}()
	<-p.started
	finishes(t, "DeleteRule", func() error {
		store.rules["r1"] = &core.AlertRule{ID: "r1", WorkspaceID: "default"}
		_, err := srv.DeleteRule(testUserContext(), &v1.DeleteRuleRequest{Id: "r1"})
		return err
	})
	close(p.release)
	if err := <-checked; err != nil {
		t.Fatal(err)
	}
}

// A write waiting for the cluster (up to 30 s without a leader) held up reads,
// which need no leader.
func TestWaitingWriteDoesNotHoldUpReads(t *testing.T) {
	store := newMockGRPCStore()
	reg := &gatedRegistrar{started: make(chan struct{}), release: make(chan struct{})}
	srv := NewServer(":0", store, &mockGRPCProbe{}, &mockAuthenticator{}, nil, nil, false).SetAlertRegistrar(reg)
	written := make(chan error, 1)
	go func() {
		_, err := srv.CreateChannel(testUserContext(), &v1.CreateChannelRequest{
			Name: "hook", Type: "webhook", Enabled: true, Config: map[string]string{"url": "https://hooks.example.com/x"},
		})
		written <- err
	}()
	<-reg.started
	finishes(t, "ListSouls", func() error {
		_, err := srv.ListSouls(testUserContext(), &v1.ListSoulsRequest{})
		return err
	})
	close(reg.release)
	if err := <-written; err != nil {
		t.Fatal(err)
	}
}

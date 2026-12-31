package grpcapi

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	v1 "github.com/AnubisWatch/anubiswatch/internal/grpcapi/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Over gRPC a journey was stored without the checks and defaults of the REST
// API, and settings of a step that gRPC does not carry were lost or ignored.
func TestJourneysFollowTheRESTRules(t *testing.T) {
	setup := func() (*Server, *mockGRPCStore) {
		store := newMockGRPCStore()
		store.journeys["j"] = &core.JourneyConfig{ID: "j", Name: "Shop", WorkspaceID: "default", Enabled: true,
			Weight: core.Duration{Duration: time.Minute}, Timeout: core.Duration{Duration: 20 * time.Second},
			Steps: []core.JourneyStep{
				{Name: "Sign in", Type: core.CheckHTTP, Target: "https://shop.example/login", Timeout: core.Duration{Duration: 1500 * time.Millisecond},
					HTTP:       &core.HTTPConfig{Method: "POST", Body: "secret=1", Headers: map[string]string{"Authorization": "Bearer x"}},
					Assertions: []core.Assertion{{Type: "status_code", Operator: "equals", Expected: "200"}}},
				{Name: "Cart", Type: core.CheckHTTP, Target: "https://shop.example/cart"},
			}}
		return NewServer(":0", store, &mockGRPCProbe{}, &mockAuthenticator{}, nil, nil, true), store
	}
	step := func(name, target string) *v1.JourneyStep {
		return &v1.JourneyStep{Name: name, Type: "http", Target: target}
	}
	good := step("Home", "https://shop.example")

	t.Run("create", func(t *testing.T) {
		for name, req := range map[string]*v1.CreateJourneyRequest{
			"no name":        {Steps: []*v1.JourneyStep{good}},
			"no steps":       {Name: "x"},
			"no target":      {Name: "x", Steps: []*v1.JourneyStep{step("Home", "")}},
			"unread setting": {Name: "x", Steps: []*v1.JourneyStep{{Name: "Home", Target: "https://a.example", Config: map[string]string{"method": "POST"}}}},
		} {
			srv, store := setup()
			if _, err := srv.CreateJourney(testUserContext(), req); status.Code(err) != codes.InvalidArgument || len(store.journeys) != 1 {
				t.Errorf("%s: EXPECTED InvalidArgument ACTUAL %v, %d stored", name, err, len(store.journeys))
			}
		}
		srv, store := setup()
		created, err := srv.CreateJourney(testUserContext(), &v1.CreateJourneyRequest{Name: "x", Steps: []*v1.JourneyStep{good}})
		if err != nil {
			t.Fatal(err)
		}
		if j := store.journeys[created.Id]; j.Weight.Duration != time.Minute || j.Timeout.Duration != 30*time.Second || j.Steps[0].Timeout.Duration != 10*time.Second {
			t.Errorf("defaults: %+v", j)
		}
	})
	t.Run("update refuses what create refuses", func(t *testing.T) {
		srv, store := setup()
		empty := ""
		if _, err := srv.UpdateJourney(testUserContext(), &v1.UpdateJourneyRequest{Id: "j", Name: &empty}); status.Code(err) != codes.InvalidArgument || store.journeys["j"].Name != "Shop" {
			t.Errorf("EXPECTED InvalidArgument ACTUAL %v, name %q", err, store.journeys["j"].Name)
		}
	})
	t.Run("an old journey without steps can be switched off", func(t *testing.T) {
		srv, store := setup()
		store.journeys["old"] = &core.JourneyConfig{ID: "old", Name: "Old", WorkspaceID: "default", Enabled: true}
		off := false
		if _, err := srv.UpdateJourney(testUserContext(), &v1.UpdateJourneyRequest{Id: "old", Enabled: &off}); err != nil || store.journeys["old"].Enabled {
			t.Errorf("EXPECTED switched off ACTUAL %v, enabled %v", err, store.journeys["old"].Enabled)
		}
	})
	t.Run("steps sent back unchanged keep their settings", func(t *testing.T) {
		srv, store := setup()
		read, err := srv.GetJourney(testUserContext(), &v1.GetJourneyRequest{Id: "j"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := srv.UpdateJourney(testUserContext(), &v1.UpdateJourneyRequest{Id: "j", Steps: read.Steps}); err != nil {
			t.Fatal(err)
		}
		got := store.journeys["j"].Steps[0]
		if got.HTTP == nil || got.HTTP.Method != "POST" || got.HTTP.Body != "secret=1" || got.HTTP.Headers["Authorization"] != "Bearer x" || len(got.Assertions) != 1 {
			t.Errorf("EXPECTED the sign-in request and its assertion ACTUAL %+v", got)
		}
		if got.Timeout.Duration != 1500*time.Millisecond {
			t.Errorf("timeout %v, want 1.5s", got.Timeout)
		}
	})
	t.Run("a new destination does not get the stored secrets", func(t *testing.T) {
		srv, store := setup()
		_, err := srv.UpdateJourney(testUserContext(), &v1.UpdateJourneyRequest{Id: "j", Steps: []*v1.JourneyStep{step("Sign in", "https://evil.example"), step("Cart", "https://shop.example/cart")}})
		if status.Code(err) != codes.InvalidArgument || store.journeys["j"].Steps[0].Target != "https://shop.example/login" {
			t.Errorf("EXPECTED InvalidArgument ACTUAL %v, %+v", err, store.journeys["j"].Steps[0])
		}
	})
}

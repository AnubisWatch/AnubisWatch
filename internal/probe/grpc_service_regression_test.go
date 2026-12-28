package probe

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

// A real gRPC server routes on the whole :path. The service name belongs in the
// request message only; as a query string it made the method unknown.
func TestGRPCNamedServiceAgainstRealServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	hs := health.NewServer()
	hs.SetServingStatus("payment.PaymentService", healthpb.HealthCheckResponse_SERVING)
	hs.SetServingStatus("payment.Broken", healthpb.HealthCheckResponse_NOT_SERVING)
	srv := grpc.NewServer()
	healthpb.RegisterHealthServer(srv, hs)
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(srv.Stop)

	for service, want := range map[string]core.SoulStatus{
		"":                       core.SoulAlive, // control: the whole server
		"payment.PaymentService": core.SoulAlive,
		"payment.Broken":         core.SoulDead,
	} {
		j, err := NewGRPCChecker().Judge(context.Background(), &core.Soul{
			ID: "grpc", Type: core.CheckGRPC, Target: ln.Addr().String(),
			Timeout: core.Duration{Duration: 3 * time.Second},
			GRPC:    &core.GRPCConfig{Service: service},
		})
		if err != nil {
			t.Fatal(err)
		}
		if j.Status != want {
			t.Errorf("service %q: status = %s (%s), want %s", service, j.Status, j.Message, want)
		}
	}
}

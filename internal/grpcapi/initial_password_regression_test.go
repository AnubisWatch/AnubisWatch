package grpcapi

import (
	"context"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/api"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type initialPasswordAuth struct{ sessionAuthStub }

func (initialPasswordAuth) Authenticate(token string) (*api.User, error) {
	return &api.User{ID: "u", Role: "admin", Workspace: "default", MustChangePassword: token == "initial"}, nil
}

type initialPasswordStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s initialPasswordStream) Context() context.Context { return s.ctx }

// An account must replace its initial password before it may do anything else.
// REST enforces that; over gRPC the account already had its full role.
func TestGRPCWaitsForTheInitialPasswordChange(t *testing.T) {
	srv := NewServer(":0", newMockGRPCStore(), &mockGRPCProbe{}, initialPasswordAuth{}, nil, nil, false)
	for token, want := range map[string]codes.Code{"changed" /* control */ : codes.OK, "initial": codes.PermissionDenied} {
		ctx := metadata.NewIncomingContext(t.Context(), metadata.Pairs("authorization", "Bearer "+token))
		_, err := srv.authInterceptor(ctx, nil, &grpc.UnaryServerInfo{}, func(context.Context, any) (any, error) { return nil, nil })
		if got := status.Code(err); got != want {
			t.Errorf("unary, %s password: %v, want %v", token, got, want)
		}
		err = srv.authStreamInterceptor(nil, initialPasswordStream{ctx: ctx}, &grpc.StreamServerInfo{}, func(any, grpc.ServerStream) error { return nil })
		if got := status.Code(err); got != want {
			t.Errorf("stream, %s password: %v, want %v", token, got, want)
		}
	}
}

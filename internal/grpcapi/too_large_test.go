package grpcapi

import (
	"fmt"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestTooLargeWriteIsTheCallersMistake(t *testing.T) {
	for _, err := range []error{&core.RecordTooLargeError{Limit: 1}, &core.RaftError{Code: core.ErrRecordTooLarge}} {
		if got := status.Code(writeError(fmt.Errorf("save: %w", err), "save soul")); got != codes.InvalidArgument {
			t.Errorf("%T: %s", err, got)
		}
	}
}

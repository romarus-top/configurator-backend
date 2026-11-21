package fakengp_test

import (
	"testing"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestFakeStreamRejectsRequestOver4MiB(t *testing.T) {
	e := newEnv(t)
	accessPoints := make([]string, 300000)
	for i := range accessPoints {
		accessPoints[i] = "same-access-point"
	}
	stream, err := e.cfg.ListUnitsByAccessPointsStream(withToken(e.login(t).GetTokenValue()),
		&configpb.ListUnitsByAccessPointsStreamRequest{AccessPoints: accessPoints})
	if err == nil {
		_, err = stream.Recv()
	}
	if status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("ошибка = %v, ожидали RESOURCE_EXHAUSTED для запроса больше 4 МиБ", err)
	}
}

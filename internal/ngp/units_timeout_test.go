package ngp

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
)

type delayedUnitResponse struct {
	delay time.Duration
	resp  *configpb.ListUnitsResponse
}

type delayedUnitStream struct {
	responses []delayedUnitResponse
}

func (s *delayedUnitStream) Recv() (*configpb.ListUnitsResponse, error) {
	if len(s.responses) == 0 {
		return nil, io.EOF
	}
	next := s.responses[0]
	s.responses = s.responses[1:]
	time.Sleep(next.delay)
	return next.resp, nil
}

func TestCollectListUnitsTimesOutSilentStream(t *testing.T) {
	stream := &delayedUnitStream{responses: []delayedUnitResponse{{
		delay: 100 * time.Millisecond,
		resp:  &configpb.ListUnitsResponse{},
	}}}
	_, _, _, err := collectListUnits(stream, 10*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, ожидали DeadlineExceeded", err)
	}
}

func TestCollectListUnitsKeepAliveResetsMessageTimeout(t *testing.T) {
	stream := &delayedUnitStream{responses: []delayedUnitResponse{
		{delay: 60 * time.Millisecond, resp: &configpb.ListUnitsResponse{MoreData: true}},
		{delay: 60 * time.Millisecond, resp: &configpb.ListUnitsResponse{
			Units: []*configpb.UnitDescriptor{{Uid: "u1", Type: "Node"}},
		}},
	}}
	units, _, _, err := collectListUnits(stream, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 1 || units[0].UID != "u1" {
		t.Fatalf("units = %v, ожидали u1 после keep-alive", units)
	}
}

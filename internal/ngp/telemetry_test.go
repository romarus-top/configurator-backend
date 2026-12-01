package ngp_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc"

	ptz "configurator-backend/gen/ngp/axxonsoft/bl/ptz"
	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"
)

const telemetryAPForAdapter = "hosts/Node1/DeviceIpint.6/TelemetryControl.0"

func TestTelemetryAcquireKeepAliveRelease(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	session, err := conn.TelemetryAcquire(ctx, telemetryAPForAdapter, "Node1")
	if err != nil || session.ID == 0 || session.ErrorCode != "NotError" || time.Until(session.ExpiresAt) > 10*time.Second {
		t.Fatalf("TelemetryAcquire = %+v, %v", session, err)
	}
	alive, expires, err := conn.TelemetryKeepAlive(ctx, telemetryAPForAdapter, session.ID)
	if err != nil || !alive || expires.Before(session.ExpiresAt) {
		t.Fatalf("TelemetryKeepAlive = %v, %v, %v", alive, expires, err)
	}
	if err := conn.TelemetryRelease(ctx, telemetryAPForAdapter, session.ID); err != nil {
		t.Fatal(err)
	}
}

func TestTelemetryMoveZoomIris(t *testing.T) {
	var move *ptz.MoveRequest
	var zoom, iris *ptz.CommonRequest
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{}, grpc.WithChainUnaryInterceptor(
		func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
			switch request := req.(type) {
			case *ptz.MoveRequest:
				move = request
			case *ptz.CommonRequest:
				if method == ptz.TelemetryService_Zoom_FullMethodName {
					zoom = request
				} else if method == ptz.TelemetryService_Iris_FullMethodName {
					iris = request
				}
			}
			return invoker(ctx, method, req, reply, cc, opts...)
		}))
	if err := conn.TelemetryMove(ctx, telemetryAPForAdapter, 0, 0.2, -0.3, true); err != nil {
		t.Fatal(err)
	}
	if err := conn.TelemetryZoom(ctx, telemetryAPForAdapter, 0, 0.4, true); err != nil {
		t.Fatal(err)
	}
	if err := conn.TelemetryIris(ctx, telemetryAPForAdapter, 0, -0.5, true); err != nil {
		t.Fatal(err)
	}
	if move.GetValPan() != 0.2 || move.GetValTilt() != -0.3 || !move.GetMode().GetIsContinuous() || zoom.GetValue() != 0.4 || iris.GetValue() != -0.5 {
		t.Fatalf("команды: move=%v zoom=%v iris=%v", move, zoom, iris)
	}
}

func TestTelemetryPresetWrappers(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	code, err := conn.TelemetrySetPreset(ctx, telemetryAPForAdapter, 0, 90, "Исходный")
	if err != nil || code != "NotError" {
		t.Fatalf("TelemetrySetPreset = %q, %v", code, err)
	}
	preset := ngp.TelemetryPreset{Label: "Новый", SavedOnDevice: true, AbsolutePan: 1, AbsoluteTilt: 2, AbsoluteZoom: 3}
	if err := conn.TelemetryConfigurePreset(ctx, telemetryAPForAdapter, 90, preset); err != nil {
		t.Fatal(err)
	}
	if err := conn.TelemetryRemovePreset(ctx, telemetryAPForAdapter, 0, 90); err != nil {
		t.Fatal(err)
	}
}

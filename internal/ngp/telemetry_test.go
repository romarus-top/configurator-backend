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

func TestListCamerasTelemetryAccessPoint(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	cameras, err := conn.ListCameras(ctx, 1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, camera := range cameras {
		if camera.Telemetry {
			if camera.TelemetryAccessPoint == "" || !camera.TelemetryEnabled || camera.PresetMax < 1 {
				t.Fatalf("PTZ камеры: access_point=%q enabled=%v presetMax=%d", camera.TelemetryAccessPoint, camera.TelemetryEnabled, camera.PresetMax)
			}
			return
		}
	}
	t.Fatal("в наборе нет PTZ камеры")
}

func TestTelemetryFocusWrapper(t *testing.T) {
	var focus *ptz.CommonRequest
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{}, grpc.WithChainUnaryInterceptor(
		func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
			if request, ok := req.(*ptz.CommonRequest); ok && method == ptz.TelemetryService_Focus_FullMethodName {
				focus = request
			}
			return invoker(ctx, method, req, reply, cc, opts...)
		}))
	session, err := conn.TelemetryAcquire(ctx, telemetryAPForAdapter, "Node1")
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.TelemetryFocus(ctx, telemetryAPForAdapter, session.ID, -0.25, true); err != nil {
		t.Fatal(err)
	}
	if focus.GetSessionId() != session.ID || focus.GetValue() != -0.25 || !focus.GetMode().GetIsContinuous() {
		t.Fatalf("Focus = %v", focus)
	}
}

func TestTelemetryPresetWrappers(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	code, err := conn.TelemetrySetPreset(ctx, telemetryAPForAdapter, 0, 90, "Исходный")
	if err != nil || code != "NotError" {
		t.Fatalf("TelemetrySetPreset = %q, %v", code, err)
	}
	infos, err := conn.TelemetryPresets(ctx, telemetryAPForAdapter)
	if err != nil || len(infos) != 1 || infos[0].Position != 90 || infos[0].Preset.Label != "Исходный" || !infos[0].Preset.SavedOnDevice {
		t.Fatalf("TelemetryPresets = %+v, %v", infos, err)
	}
	preset := ngp.TelemetryPreset{Label: "Новый", SavedOnDevice: true, AbsolutePan: 1, AbsoluteTilt: 2, AbsoluteZoom: 3}
	if err := conn.TelemetryConfigurePreset(ctx, telemetryAPForAdapter, 90, preset); err != nil {
		t.Fatal(err)
	}
	if err := conn.TelemetryRemovePreset(ctx, telemetryAPForAdapter, 0, 90); err != nil {
		t.Fatal(err)
	}
}

func TestTelemetryPresetsBusyIsError(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{}, grpc.WithChainUnaryInterceptor(
		func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
			err := invoker(ctx, method, req, reply, cc, opts...)
			if presets, ok := reply.(*ptz.PresetCollectionResponse); ok {
				presets.ErrorCode = ptz.PresetCollectionResponse_XDeviceBusyError
			}
			return err
		}))
	if presets, err := conn.TelemetryPresets(ctx, telemetryAPForAdapter); err == nil {
		t.Fatalf("занятое устройство — пустой список: %+v", presets)
	}
}

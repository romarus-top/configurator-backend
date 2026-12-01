package ngp_test

import (
	"context"
	"errors"
	"testing"
	"time"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	mmexport "configurator-backend/gen/ngp/axxonsoft/bl/mmexport"
	ptz "configurator-backend/gen/ngp/axxonsoft/bl/ptz"
	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"
)

func TestP21ExpiredContextNoSend(t *testing.T) {
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{})
	server.ResetCalls()
	expired, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer cancel()
	from := time.Now().Add(-time.Minute)
	to := time.Now()
	tests := []struct {
		name    string
		call    func() error
		notSent bool
	}{
		{name: "ExportStart", notSent: true, call: func() error { _, err := conn.ExportStart(expired, adapterExportOptions()); return err }},
		{name: "ExportState", call: func() error { _, err := conn.ExportState(expired, "hosts/Node1/id"); return err }},
		{name: "ExportStop", notSent: true, call: func() error { _, err := conn.ExportStop(expired, "hosts/Node1/id"); return err }},
		{name: "ExportDestroy", notSent: true, call: func() error { return conn.ExportDestroy(expired, "hosts/Node1/id") }},
		{name: "ExportList", call: func() error { _, err := conn.ExportList(expired); return err }},
		{name: "ExportDownload", call: func() error {
			reader, err := conn.ExportDownload(expired, "hosts/Node1/id", "file.mp4")
			if reader != nil {
				reader.Close()
			}
			return err
		}},
		{name: "TelemetryAcquire", call: func() error { _, err := conn.TelemetryAcquire(expired, telemetryAPForAdapter, "Node1"); return err }},
		{name: "TelemetryKeepAlive", call: func() error { _, _, err := conn.TelemetryKeepAlive(expired, telemetryAPForAdapter, 1); return err }},
		{name: "TelemetryRelease", call: func() error { return conn.TelemetryRelease(expired, telemetryAPForAdapter, 1) }},
		{name: "TelemetryMove", call: func() error { return conn.TelemetryMove(expired, telemetryAPForAdapter, 1, 0.1, 0.2, true) }},
		{name: "TelemetryZoom", call: func() error { return conn.TelemetryZoom(expired, telemetryAPForAdapter, 1, 0.1, true) }},
		{name: "TelemetryIris", call: func() error { return conn.TelemetryIris(expired, telemetryAPForAdapter, 1, 0.1, true) }},
		{name: "TelemetrySetPreset", notSent: true, call: func() error {
			_, err := conn.TelemetrySetPreset(expired, telemetryAPForAdapter, 1, 90, "x")
			return err
		}},
		{name: "TelemetryConfigurePreset", notSent: true, call: func() error {
			return conn.TelemetryConfigurePreset(expired, telemetryAPForAdapter, 90, ngp.TelemetryPreset{Label: "x"})
		}},
		{name: "TelemetryRemovePreset", notSent: true, call: func() error { return conn.TelemetryRemovePreset(expired, telemetryAPForAdapter, 1, 90) }},
		{name: "ReadTextEvents", call: func() error { _, err := conn.ReadTextEvents(expired, "source", from, to, 10); return err }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call()
			if err == nil {
				t.Fatal("истёкший контекст не вернул ошибку")
			}
			if tc.notSent && !errors.Is(err, ngp.ErrNotSent) {
				t.Fatalf("ошибка не содержит ErrNotSent: %v", err)
			}
		})
	}
	calls := server.Calls()
	for method, count := range calls {
		switch method {
		case mmexport.ExportService_StartSession_FullMethodName,
			mmexport.ExportService_GetSessionState_FullMethodName,
			mmexport.ExportService_StopSession_FullMethodName,
			mmexport.ExportService_DestroySession_FullMethodName,
			mmexport.ExportService_ListSessions_FullMethodName,
			mmexport.ExportService_DownloadFile_FullMethodName,
			ptz.TelemetryService_AcquireSessionId_FullMethodName,
			ptz.TelemetryService_KeepAlive_FullMethodName,
			ptz.TelemetryService_ReleaseSessionId_FullMethodName,
			ptz.TelemetryService_Move_FullMethodName,
			ptz.TelemetryService_Zoom_FullMethodName,
			ptz.TelemetryService_Iris_FullMethodName,
			ptz.TelemetryService_SetPreset2_FullMethodName,
			ptz.TelemetryService_ConfigurePreset_FullMethodName,
			ptz.TelemetryService_RemovePreset_FullMethodName,
			eventspb.EventHistoryService_ReadTextEvents_FullMethodName:
			if count != 0 {
				t.Errorf("%s с истёкшим контекстом вызван %d раз", method, count)
			}
		}
	}
}

func TestExportStartRPCErrorIsUnknownOutcome(t *testing.T) {
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{})
	postAdapterControl(t, server, "/control/fail-next", `{"method":"StartSession","n":1}`)
	_, err := conn.ExportStart(ctx, adapterExportOptions())
	if err == nil || errors.Is(err, ngp.ErrNotSent) {
		t.Fatalf("отказ после отправки помечен как неотправленный: %v", err)
	}
}

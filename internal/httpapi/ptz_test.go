package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/ptz"
)

type httpPTZClock struct{ now time.Time }

func (c httpPTZClock) Now() time.Time { return c.now }
func (c httpPTZClock) NewTimer(d time.Duration) ptz.Timer {
	return httpPTZTimer{timer: time.NewTimer(d)}
}

type httpPTZTimer struct{ timer *time.Timer }

func (t httpPTZTimer) C() <-chan time.Time { return t.timer.C }
func (t httpPTZTimer) Stop() bool          { return t.timer.Stop() }

type httpTelemetry struct {
	mu        sync.Mutex
	speeds    ptz.Speeds
	acquires  int
	releases  int
	keepAlive int
	presets   map[int32]ngp.TelemetryPreset
}

func (f *httpTelemetry) TelemetryAcquire(context.Context, string, string) (ngp.TelemetrySession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.acquires++
	return ngp.TelemetrySession{ID: 7, ErrorCode: "NotError", ExpiresAt: time.Now().Add(10 * time.Second)}, nil
}
func (f *httpTelemetry) TelemetryKeepAlive(context.Context, string, int32) (bool, time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keepAlive++
	return true, time.Now().Add(10 * time.Second), nil
}
func (f *httpTelemetry) TelemetryRelease(context.Context, string, int32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.releases++
	return nil
}
func (f *httpTelemetry) TelemetryMove(_ context.Context, _ string, _ int32, pan, tilt float64, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.speeds.Pan, f.speeds.Tilt = pan, tilt
	return nil
}
func (f *httpTelemetry) TelemetryZoom(_ context.Context, _ string, _ int32, value float64, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.speeds.Zoom = value
	return nil
}
func (f *httpTelemetry) TelemetryFocus(_ context.Context, _ string, _ int32, value float64, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.speeds.Focus = value
	return nil
}
func (f *httpTelemetry) TelemetryIris(_ context.Context, _ string, _ int32, value float64, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.speeds.Iris = value
	return nil
}

func (f *httpTelemetry) TelemetryPresets(_ context.Context, _ string) ([]ngp.TelemetryPresetInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]ngp.TelemetryPresetInfo, 0, len(f.presets))
	for position, preset := range f.presets {
		out = append(out, ngp.TelemetryPresetInfo{Position: position, Preset: preset})
	}
	return out, nil
}

func (f *httpTelemetry) TelemetrySetPreset(_ context.Context, _ string, _, position int32, label string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.presets == nil {
		f.presets = map[int32]ngp.TelemetryPreset{}
	}
	f.presets[position] = ngp.TelemetryPreset{Label: label, SavedOnDevice: true, AbsolutePan: 10, AbsoluteTilt: 20, AbsoluteZoom: 30}
	return "NotError", nil
}

func (f *httpTelemetry) TelemetryConfigurePreset(_ context.Context, _ string, position int32, preset ngp.TelemetryPreset) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.presets == nil {
		f.presets = map[int32]ngp.TelemetryPreset{}
	}
	f.presets[position] = preset
	return nil
}

func (f *httpTelemetry) TelemetryRemovePreset(_ context.Context, _ string, _, position int32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.presets, position)
	return nil
}

type httpLeaseKV struct {
	mu      sync.Mutex
	records map[string]ngp.KVRecord
	seq     int
}

func newHTTPLeaseKV() *httpLeaseKV { return &httpLeaseKV{records: map[string]ngp.KVRecord{}} }

func (kv *httpLeaseKV) KVGet(_ context.Context, items []ngp.KVRecord, _ bool) ([]ngp.KVRecord, error) {
	kv.mu.Lock()
	defer kv.mu.Unlock()
	out := make([]ngp.KVRecord, 0, len(items))
	for _, item := range items {
		if record, ok := kv.records[item.Key]; ok {
			record.Value = append([]byte(nil), record.Value...)
			out = append(out, record)
		} else {
			out = append(out, ngp.KVRecord{Key: item.Key})
		}
	}
	return out, nil
}

func (kv *httpLeaseKV) KVCommit(_ context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error) {
	kv.mu.Lock()
	defer kv.mu.Unlock()
	for _, record := range set {
		current, ok := kv.records[record.Key]
		if ok && current.Revision != record.Revision || !ok && record.Revision != "" {
			return ngp.KVCommitResult{Conflict: true}, nil
		}
	}
	result := ngp.KVCommitResult{}
	for _, record := range set {
		kv.seq++
		record.Revision = "rev"
		record.Value = append([]byte(nil), record.Value...)
		kv.records[record.Key] = record
		result.Updated = append(result.Updated, ngp.KVRecord{Key: record.Key, Revision: record.Revision})
	}
	return result, nil
}

func ptzHTTPIndex(t *testing.T, enabled bool) *index.Index {
	t.Helper()
	idx, err := index.Build(index.Snapshot{
		Domain: index.Domain{UID: "domain", Name: "Домен"},
		Cameras: []index.Camera{{
			AccessPoint: "camera-ap", Name: "PTZ", Activated: true, Telemetry: true,
			TelemetryAccessPoint: "telemetry-ap", TelemetryEnabled: enabled, PresetMax: 10,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func newPTZHTTP(t *testing.T, enabled bool) (http.Handler, *httpTelemetry, *httpLeaseKV) {
	t.Helper()
	telemetry := &httpTelemetry{}
	kv := newHTTPLeaseKV()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	service := ptz.New(telemetry, kv, httpPTZClock{now: now})
	t.Cleanup(service.Close)
	h, _ := newTestServerWith(t, Deps{
		Sessions: stubSessions{}, IndexSource: staticIndexSource{idx: ptzHTTPIndex(t, enabled)},
		PTZ: service,
	})
	return h, telemetry, kv
}

func TestPutDeletePtzHTTP(t *testing.T) {
	h, telemetry, _ := newPTZHTTP(t, true)
	uid := extid.FromNGP("camera-ap")
	rec := doReq(h, http.MethodPut, "/units/"+uid+"/ptz", `{"pan":0.5,"tilt":-0.5,"ttlSec":3}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT ptz: %d %s", rec.Code, rec.Body)
	}
	var lease ptz.Lease
	if err := json.Unmarshal(rec.Body.Bytes(), &lease); err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 12, 1, 12, 0, 3, 0, time.UTC); !lease.ExpiresAt.Equal(want) {
		t.Fatalf("expiresAt = %s, want %s", lease.ExpiresAt, want)
	}
	telemetry.mu.Lock()
	if telemetry.speeds.Pan != 0.5 || telemetry.speeds.Tilt != -0.5 {
		t.Errorf("скорости = %+v", telemetry.speeds)
	}
	telemetry.mu.Unlock()

	wantProblem(t, doReq(h, http.MethodPut, "/units/"+uid+"/ptz", `{"pan":2,"ttlSec":3}`), 422, "VALIDATION_FAILED")
	wantProblem(t, doReq(h, http.MethodPut, "/units/"+uid+"/ptz", `{"zoom":1}`), 422, "VALIDATION_FAILED")
	if rec := doReq(h, http.MethodDelete, "/units/"+uid+"/ptz", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE ptz: %d %s", rec.Code, rec.Body)
	}
	if rec := doReq(h, http.MethodDelete, "/units/"+uid+"/ptz", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("повторный DELETE ptz: %d %s", rec.Code, rec.Body)
	}
	telemetry.mu.Lock()
	defer telemetry.mu.Unlock()
	if telemetry.releases != 1 {
		t.Fatalf("ReleaseSessionId = %d, want 1", telemetry.releases)
	}
}

func TestPtzDisabled422(t *testing.T) {
	h, telemetry, _ := newPTZHTTP(t, false)
	rec := doReq(h, http.MethodPut, "/units/"+extid.FromNGP("camera-ap")+"/ptz", `{"pan":0.5,"ttlSec":3}`)
	wantProblem(t, rec, 422, "NOT_SUPPORTED")
	assertField(t, rec, "/properties/ptzEnabled")
	if telemetry.acquires != 0 {
		t.Fatal("AcquireSessionId вызван при выключенном PTZ")
	}
}

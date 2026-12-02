package fakengp_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	ptz "configurator-backend/gen/ngp/axxonsoft/bl/ptz"
)

func getControlJSON(t *testing.T, h http.Handler, path string, out any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
		t.Fatal(err)
	}
}

func TestControlArchiveContexts(t *testing.T) {
	_, server := newChangeEnvWithServer(t)
	var contexts []struct {
		Storage string `json:"storage"`
		Default bool   `json:"default"`
	}
	getControlJSON(t, server.ControlHandler(), "/control/archive-contexts?camera=30000041-0000-4000-8000-000000000000", &contexts)
	defaults := 0
	for _, item := range contexts {
		if item.Default {
			defaults++
		}
	}
	if len(contexts) == 0 || defaults != 1 {
		t.Fatalf("привязки: %+v", contexts)
	}
}

func TestControlTelemetryShowsMoveAndSession(t *testing.T) {
	e, server := newChangeEnvWithServer(t)
	token := e.login(t).GetTokenValue()
	client := ptz.NewTelemetryServiceClient(e.conn)
	session := acquireTelemetry(t, e, token)
	if err := moveTelemetry(e, token, session.GetSessionId()); err != nil {
		t.Fatal(err)
	}
	var state struct {
		Sessions map[string]int32 `json:"sessions"`
		Moves    map[string]struct {
			Pan float64 `json:"pan"`
		} `json:"moves"`
	}
	getControlJSON(t, server.ControlHandler(), "/control/telemetry", &state)
	if state.Sessions[telemetryAP] != session.GetSessionId() || state.Moves[telemetryAP].Pan == 0 {
		t.Fatalf("состояние PTZ: %+v", state)
	}
	if _, err := client.ReleaseSessionId(withToken(token), &ptz.SessionRequest{AccessPoint: telemetryAP, SessionId: session.GetSessionId()}); err != nil {
		t.Fatal(err)
	}
	state.Sessions = nil
	getControlJSON(t, server.ControlHandler(), "/control/telemetry", &state)
	if len(state.Sessions) != 0 {
		t.Fatalf("сессия не снята: %+v", state)
	}
}

func TestFixtureChannels(t *testing.T) {
	st := loadOneDomain(t, []byte(`{"stand":{"channels":4}}`))
	for i, camera := range st.Cameras[:4] {
		if camera.DeviceUID != st.Cameras[0].DeviceUID || camera.ChannelNumber != i {
			t.Fatalf("камера %d: устройство %s, канал %d", i, camera.DeviceUID, camera.ChannelNumber)
		}
	}
	if st.Cameras[4].DeviceUID == st.Cameras[0].DeviceUID {
		t.Fatal("пятая камера попала на устройство из четырёх каналов")
	}
}

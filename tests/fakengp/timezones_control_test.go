package fakengp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
	"configurator-backend/tests/fakengp"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func controlJSON(t *testing.T, h http.Handler, method, path, body string, want int) []byte {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, bytes.NewBufferString(body)))
	if rec.Code != want {
		t.Fatalf("%s %s: %d %s, want %d", method, path, rec.Code, rec.Body, want)
	}
	return rec.Body.Bytes()
}

func controlZoneIDs(t *testing.T, h http.Handler) []string {
	t.Helper()
	var out struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(controlJSON(t, h, http.MethodGet, "/control/timezones", "", http.StatusOK), &out); err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, zone := range out.Items {
		ids = append(ids, zone.ID)
	}
	return ids
}

// T-13 (план 3.4): ручка держит ChangeTimeZones до снятия, а клиентская отмена запись не отменяет —
// поздняя запись старого ведущего (К-50). Ответ GET называет адрес вызывающего: сценарий по нему
// находит процесс ведущего.
func TestControlHoldChangeTimeZones(t *testing.T) {
	e, server, _, admin := securityEnv(t, fakengp.Options{})
	h := server.ControlHandler()
	controlJSON(t, h, http.MethodPost, "/control/hold-change", `{"on":true,"method":"ChangeTimeZones"}`, http.StatusNoContent)
	t.Cleanup(func() {
		controlJSON(t, h, http.MethodPost, "/control/hold-change", `{"on":false}`, http.StatusNoContent)
	})

	client := tzpb.NewTimeZoneManagerClient(e.conn)
	ctx, cancel := context.WithTimeout(withToken(admin), 200*time.Millisecond)
	defer cancel()
	_, err := client.ChangeTimeZones(ctx, &tzpb.ChangeTimeZonesRequest{AddedZones: []*tzpb.TimeZone{{Id: "late", Name: "поздняя"}}})
	if status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("ChangeTimeZones под удержанием: %v, want DeadlineExceeded", err)
	}
	var state struct {
		Waiting bool   `json:"waiting"`
		Peer    string `json:"peer"`
	}
	if err := json.Unmarshal(controlJSON(t, h, http.MethodGet, "/control/hold-change", "", http.StatusOK), &state); err != nil {
		t.Fatal(err)
	}
	if !state.Waiting || state.Peer == "" {
		t.Fatalf("состояние удержания: %+v", state)
	}
	if ids := controlZoneIDs(t, h); len(ids) != 0 {
		t.Fatalf("зоны до снятия удержания: %v", ids)
	}
	controlJSON(t, h, http.MethodPost, "/control/hold-change", `{"on":false}`, http.StatusNoContent)
	deadline := time.Now().Add(time.Second)
	for !slices.Contains(controlZoneIDs(t, h), "late") {
		if time.Now().After(deadline) {
			t.Fatal("поздняя запись не применилась после снятия удержания")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// T-14 (план 3.4): событие охраны камеры с ручки запускает макрос с условием охраны, если затвор открыт.
func TestControlCameraArmEvent(t *testing.T) {
	_, server, _, _ := securityEnv(t, fakengp.Options{})
	h := server.ControlHandler()
	guid := "10000000-0000-4000-8000-0000000000e4"
	controlJSON(t, h, http.MethodPost, "/control/macros", `{"foreign":{"guid":"`+guid+`","name":"T-14","mode":{"enabled":true,"common":{}},
		"conditions":{"1":{"arm":{"zone":"cam-ap","state":"CS_Arm"}}}}}`, http.StatusNoContent)
	controlJSON(t, h, http.MethodPost, "/control/events", `{"type":"camera.arm","accessPoint":"cam-ap","armed":false}`, http.StatusOK)
	controlJSON(t, h, http.MethodPost, "/control/events", `{"type":"camera.arm","accessPoint":"cam-ap","armed":true}`, http.StatusOK)
	controlJSON(t, h, http.MethodPost, "/control/events", `{"type":"camera.arm"}`, http.StatusUnprocessableEntity)
	var out struct {
		Launches []struct {
			GUID string `json:"guid"`
		} `json:"launches"`
	}
	if err := json.Unmarshal(controlJSON(t, h, http.MethodGet, "/control/macros", "", http.StatusOK), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Launches) != 1 || out.Launches[0].GUID != guid {
		t.Fatalf("запуски после снятия и постановки охраны: %+v, want один запуск %s", out.Launches, guid)
	}
}

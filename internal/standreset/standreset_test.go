package standreset

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestResetSendsFixtureAndPatch(t *testing.T) {
	var got map[string]json.RawMessage
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.Method + " " + r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()
	err := HTTP{URL: srv.URL}.Reset(context.Background(), "one-domain", json.RawMessage(`{"timezone":"UTC"}`), "")
	if err != nil {
		t.Fatal(err)
	}
	if path != "POST /control/reset" || string(got["fixture"]) != `"one-domain"` || string(got["fixturePatch"]) != `{"timezone":"UTC"}` {
		t.Fatalf("%s %v", path, got)
	}
}

func TestResetPassesActAs(t *testing.T) {
	var got struct {
		ActAs string `json:"actAs"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()
	if err := (HTTP{URL: srv.URL}).Reset(context.Background(), "one-domain", nil, "admin"); err != nil {
		t.Fatal(err)
	}
	if got.ActAs != "admin" {
		t.Fatalf("actAs = %q, ожидали admin", got.ActAs)
	}
}

func TestStateReadsStandFlags(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
		want State
	}{
		{
			name: "с флагами",
			body: `{"generation":7,"actor":"admin","stand":{"unread":3,"summaryOff":true}}`,
			want: State{Generation: 7, Actor: "admin", Unread: 3, SummaryOff: true},
		},
		{
			name: "старый ответ без stand",
			body: `{"generation":7,"actor":"admin"}`,
			want: State{Generation: 7, Actor: "admin"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/control/state" {
					t.Errorf("запрос = %s %s", r.Method, r.URL.Path)
				}
				_, _ = w.Write([]byte(test.body))
			}))
			defer srv.Close()
			got, err := (HTTP{URL: srv.URL}).State(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("State() = %+v, ожидали %+v", got, test.want)
			}
		})
	}
}

func TestResetMapsStatuses(t *testing.T) {
	for status, want := range map[int]error{404: ErrUnknownFixture, 400: ErrBadPatch} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		err := HTTP{URL: srv.URL}.Reset(context.Background(), "x", nil, "")
		srv.Close()
		if !errors.Is(err, want) {
			t.Errorf("%d: %v", status, err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }))
	defer srv.Close()
	err := HTTP{URL: srv.URL}.Reset(context.Background(), "x", nil, "")
	if err == nil || errors.Is(err, ErrUnknownFixture) || errors.Is(err, ErrBadPatch) {
		t.Fatalf("500: %v", err)
	}
}

func TestResetTimesOutOnHungServer(t *testing.T) {
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-done }))
	defer srv.Close()
	defer close(done)
	start := time.Now()
	err := HTTP{URL: srv.URL, Client: &http.Client{Timeout: 100 * time.Millisecond}}.Reset(context.Background(), "one-domain", nil, "")
	if err == nil {
		t.Fatal("ожидали ошибку таймаута")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("ждали %v", d)
	}
}

func TestDefaultClientTimeoutIs3s(t *testing.T) {
	if defaultClient.Timeout != 3*time.Second {
		t.Fatalf("таймаут %v", defaultClient.Timeout)
	}
}

func TestSignalPostsDeviceSignal(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/control/events" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()
	if err := (HTTP{URL: srv.URL}).Signal(context.Background(), "cam-1", false); err != nil {
		t.Fatal(err)
	}
	if got["type"] != "device.signal" || got["deviceId"] != "cam-1" || got["online"] != false {
		t.Errorf("тело %v", got)
	}
}

func TestLostPostsDeviceLost(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/control/events" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()
	if err := (HTTP{URL: srv.URL}).Lost(context.Background(), "det-1"); err != nil {
		t.Fatal(err)
	}
	if got["type"] != "device.lost" || got["deviceId"] != "det-1" || len(got) != 2 {
		t.Errorf("тело %v", got)
	}
}

func TestSignalMapsStatuses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(404) }))
	err := HTTP{URL: srv.URL}.Signal(context.Background(), "x", true)
	srv.Close()
	if !errors.Is(err, ErrUnknownDevice) {
		t.Errorf("404: %v", err)
	}
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }))
	defer srv.Close()
	if err := (HTTP{URL: srv.URL}).Signal(context.Background(), "x", true); err == nil || errors.Is(err, ErrUnknownDevice) {
		t.Errorf("500: %v", err)
	}
}

// Т10: прогрев и частичный ответ — флаги стенда в управлении поддельного NGP, общие для экземпляров.
func TestHTTPWarmupAndPartial(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(body))
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	h := HTTP{URL: srv.URL}
	until := time.Date(2026, 12, 9, 12, 0, 3, 500, time.UTC)
	if err := h.Warmup(context.Background(), until); err != nil {
		t.Fatal(err)
	}
	if err := h.Partial(context.Background(), json.RawMessage(`[{"what":"server","id":"s"}]`)); err != nil {
		t.Fatal(err)
	}
	if err := h.Partial(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`POST /control/warmup {"until":"2026-12-09T12:00:03.0000005Z"}`,
		`POST /control/partial {"unavailable":[{"what":"server","id":"s"}]}`,
		`POST /control/partial {"unavailable":[]}`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("запросы:\n%q\nожидали\n%q", got, want)
	}
}

func TestStateReadsWarmupAndPartial(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"generation":2,"warmUntil":"2026-12-09T12:00:03Z","unavailable":[{"what":"server","id":"s"}]}`))
	}))
	defer srv.Close()
	got, err := (HTTP{URL: srv.URL}).State(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !got.WarmUntil.Equal(time.Date(2026, 12, 9, 12, 0, 3, 0, time.UTC)) || string(got.Unavailable) != `[{"what":"server","id":"s"}]` {
		t.Fatalf("State() = %+v", got)
	}
}

// Т13: testActAs на подделке — POST /control/act-as {login}; 404 — ErrUnknownLogin.
func TestHTTPActAs(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(body))
		if strings.Contains(string(body), "nobody") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	h := HTTP{URL: srv.URL}
	if err := h.ActAs(context.Background(), "admin"); err != nil {
		t.Fatal(err)
	}
	if err := h.ActAs(context.Background(), "nobody"); !errors.Is(err, ErrUnknownLogin) {
		t.Fatalf("неизвестный логин: %v", err)
	}
	want := []string{`POST /control/act-as {"login":"admin"}`, `POST /control/act-as {"login":"nobody"}`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("запросы: %q", got)
	}
}

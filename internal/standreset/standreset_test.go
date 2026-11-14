package standreset

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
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

func TestStateReadsGenerationAndActor(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/control/state" {
			t.Errorf("запрос = %s %s", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"generation":7,"actor":"admin"}`))
	}))
	defer srv.Close()
	generation, actor, err := (HTTP{URL: srv.URL}).State(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if generation != 7 || actor != "admin" {
		t.Fatalf("generation = %d, actor = %q", generation, actor)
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

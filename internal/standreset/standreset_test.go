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
	err := HTTP{URL: srv.URL}.Reset(context.Background(), "one-domain", json.RawMessage(`{"timezone":"UTC"}`))
	if err != nil {
		t.Fatal(err)
	}
	if path != "POST /control/reset" || string(got["fixture"]) != `"one-domain"` || string(got["fixturePatch"]) != `{"timezone":"UTC"}` {
		t.Fatalf("%s %v", path, got)
	}
}

func TestResetMapsStatuses(t *testing.T) {
	for status, want := range map[int]error{404: ErrUnknownFixture, 400: ErrBadPatch} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		err := HTTP{URL: srv.URL}.Reset(context.Background(), "x", nil)
		srv.Close()
		if !errors.Is(err, want) {
			t.Errorf("%d: %v", status, err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }))
	defer srv.Close()
	err := HTTP{URL: srv.URL}.Reset(context.Background(), "x", nil)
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
	err := HTTP{URL: srv.URL, Client: &http.Client{Timeout: 100 * time.Millisecond}}.Reset(context.Background(), "one-domain", nil)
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

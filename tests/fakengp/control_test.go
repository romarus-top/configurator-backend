package fakengp_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
)

func postControl(t *testing.T, h http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/reset", bytes.NewBufferString(body)))
	return rec
}

func TestControlResetKeepsTokens(t *testing.T) {
	e, s := newEnvServer(t)
	if err := s.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	tok := e.login(t).GetTokenValue()
	rec := postControl(t, s.ControlHandler(), `{"fixture":"one-domain"}`)
	if rec.Code != 200 || rec.Body.String() != "{}" {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	if _, err := e.cfg.ListUnits(withToken(tok), &configpb.ListUnitsRequest{}); err != nil {
		t.Fatalf("токен после сброса не прошёл: %v", err)
	}
}

func TestControlResetAppliesPatch(t *testing.T) {
	_, s := newEnvServer(t)
	rec := postControl(t, s.ControlHandler(), `{"fixture":"one-domain","fixturePatch":{"timezone":"UTC"}}`)
	if rec.Code != 200 || s.Timezone() != "UTC" {
		t.Fatalf("reset: %d %s tz=%q", rec.Code, rec.Body, s.Timezone())
	}
}

func TestControlResetUnknownFixtureIs404(t *testing.T) {
	_, s := newEnvServer(t)
	if rec := postControl(t, s.ControlHandler(), `{"fixture":"demo"}`); rec.Code != 404 {
		t.Fatalf("статус %d", rec.Code)
	}
}

func TestControlResetBadPatchIs400(t *testing.T) {
	_, s := newEnvServer(t)
	for _, body := range []string{
		`{"fixture":"one-domain","fixturePatch":{"units":5}}`,
		`{"fixture":"one-domain","fixturePatch":[1]`,
		`not json`,
	} {
		if rec := postControl(t, s.ControlHandler(), body); rec.Code != 400 {
			t.Errorf("%s: статус %d", body, rec.Code)
		}
	}
}

func TestLoadNilReturnsError(t *testing.T) {
	_, s := newEnvServer(t)
	if err := s.Load(nil); err == nil {
		t.Fatal("ожидали ошибку")
	}
}

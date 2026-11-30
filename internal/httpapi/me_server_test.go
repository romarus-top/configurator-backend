package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

func TestMeServerIDFromIssuer(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := ngp.TokenIssuer(session.Token)
	if err != nil {
		t.Fatal(err)
	}
	rec := doReq(e.h, http.MethodGet, "/me", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("/me: %d %s", rec.Code, rec.Body)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["serverId"] != issuer {
		t.Fatalf("serverId=%v issuer=%q: %s", body["serverId"], issuer, rec.Body)
	}
}

type modifiedIssuerSessions struct {
	Sessions
	token string
}

func (s modifiedIssuerSessions) Do(ctx context.Context, fn func(context.Context, ngp.Session) error) error {
	return s.Sessions.Do(ctx, func(ctx context.Context, session ngp.Session) error {
		session.Token = s.token
		return fn(ctx, session)
	})
}

func TestMeServerIDUnknownNodeOmitted(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	token := modifiedIssuerSessions{Sessions: e.sessions, token: "x." + base64.RawURLEncoding.EncodeToString([]byte(`{"iss":"NoSuchNode"}`)) + ".x"}
	h := getMeWithIndex(e.conn, token, &timezoneCache{now: time.Now}, e.source)
	rec := doReq(h, http.MethodGet, "/me", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("/me: %d %s", rec.Code, rec.Body)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["serverId"]; ok {
		t.Fatalf("serverId неизвестного узла: %s", rec.Body)
	}
}

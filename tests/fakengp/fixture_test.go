package fakengp_test

import (
	"context"
	"testing"

	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"
	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

const (
	meUID     = "90000001-0000-4000-8000-000000000000"
	cameraUID = "30000013-0000-4000-8000-000000000000"
)

func loadOneDomain(t *testing.T, patch []byte) *fakengp.Store {
	t.Helper()
	st, err := fakengp.LoadFixture(data.OneDomain, patch)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestFixtureLoadsOneDomainCounts(t *testing.T) {
	st := loadOneDomain(t, nil)
	c := st.CountByKind()
	if c["server"] != 24 || c["camera"] != 78 || c["folder"] != 31 {
		t.Fatalf("counts: %v", c)
	}
	if len(st.Users) != 387 {
		t.Fatalf("users = %d", len(st.Users))
	}
	if st.Timezone != "Europe/Moscow" {
		t.Fatalf("timezone = %q", st.Timezone)
	}
	if st.MeUserID != meUID {
		t.Fatalf("me = %q", st.MeUserID)
	}
}

func TestFixturePatchAppliesMergePatch(t *testing.T) {
	if tz := loadOneDomain(t, []byte(`{"timezone":"UTC"}`)).Timezone; tz != "UTC" {
		t.Fatalf("timezone = %q", tz)
	}
	if tz := loadOneDomain(t, nil).Timezone; tz != "Europe/Moscow" {
		t.Fatalf("timezone = %q", tz)
	}
}

func TestFixturePatchRemovesFieldWithNull(t *testing.T) {
	st := loadOneDomain(t, []byte(`{"timezone":null}`))
	if st.Timezone != "" {
		t.Fatalf("timezone = %q", st.Timezone)
	}
}

func TestFixtureRejectsBadJSON(t *testing.T) {
	if _, err := fakengp.LoadFixture([]byte(`{`), nil); err == nil {
		t.Fatal("ожидалась ошибка")
	}
	if _, err := fakengp.LoadFixture(data.OneDomain, []byte(`[`)); err == nil {
		t.Fatal("ожидалась ошибка патча")
	}
}

// loadedEnv — окружение с загруженным набором.
func loadedEnv(t *testing.T) (*env, *fakengp.Server) {
	t.Helper()
	e, s := newEnvServer(t)
	s.Load(loadOneDomain(t, nil))
	return e, s
}

func TestListUnitsReturnsFixtureUIDAsIs(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	resp, err := e.cfg.ListUnits(withToken(tok), &configpb.ListUnitsRequest{UnitUids: []string{cameraUID}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetUnits()) != 1 || resp.GetUnits()[0].GetUid() != cameraUID {
		t.Fatalf("units = %v, not_found = %v", resp.GetUnits(), resp.GetNotFoundObjects())
	}
	if got := resp.GetUnits()[0].GetType(); got != "DeviceIpint" {
		t.Fatalf("type = %q", got)
	}
}

func TestListUnitsRootListsFixtureServersAsNodes(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	resp, err := e.cfg.ListUnits(withToken(tok), &configpb.ListUnitsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	dom := resp.GetUnits()[0].GetUnits()[0]
	if len(dom.GetUnits()) != 24 {
		t.Fatalf("узлов = %d", len(dom.GetUnits()))
	}
	n := dom.GetUnits()[0]
	if n.GetType() != "Node" || n.GetUid() != "20000001-0000-4000-8000-000000000000" || !n.GetStripped() {
		t.Fatalf("узел: %v", n)
	}
}

// П0-13, Н-1: запрос узла отдаёт его со статусом ACTIVE и детьми.
func TestListUnitsNodeReturnsActiveWithChildren(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	const serverUID = "20000001-0000-4000-8000-000000000000"
	resp, err := e.cfg.ListUnits(withToken(tok), &configpb.ListUnitsRequest{UnitUids: []string{serverUID}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetUnits()) != 1 {
		t.Fatalf("units = %v, not_found = %v", resp.GetUnits(), resp.GetNotFoundObjects())
	}
	n := resp.GetUnits()[0]
	if n.GetStatus() != configpb.EUnitStatus_UNIT_STATUS_ACTIVE || len(n.GetUnits()) == 0 {
		t.Fatalf("узел: status=%v детей=%d", n.GetStatus(), len(n.GetUnits()))
	}
	for _, c := range n.GetUnits() {
		if c.GetType() != "DeviceIpint" || !c.GetStripped() {
			t.Fatalf("ребёнок: %v", c)
		}
	}
}

func TestListUnitsHostsNameReturnsActiveNode(t *testing.T) {
	e := newEnv(t) // набор не загружен: узел по умолчанию NODE1
	tok := e.login(t).GetTokenValue()
	resp, err := e.cfg.ListUnits(withToken(tok), &configpb.ListUnitsRequest{UnitUids: []string{"hosts/NODE1"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetUnits()) != 1 || resp.GetUnits()[0].GetStatus() != configpb.EUnitStatus_UNIT_STATUS_ACTIVE ||
		resp.GetUnits()[0].GetUid() != "hosts/NODE1" || len(resp.GetNotFoundObjects()) != 0 {
		t.Fatalf("units = %v, not_found = %v", resp.GetUnits(), resp.GetNotFoundObjects())
	}
}

func TestAuthenticateFixtureUser(t *testing.T) {
	_, s := loadedEnv(t)
	r, err := s.AuthenticateEx2(context.Background(), &authpb.AuthenticateRequest{UserName: "root", Password: testPassword})
	if err != nil {
		t.Fatal(err)
	}
	if r.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK || r.GetUserId() != meUID {
		t.Fatalf("ответ: %v", r)
	}
}

func TestLoadKeepsIssuedTokens(t *testing.T) {
	e, s := newEnvServer(t)
	tok := e.login(t).GetTokenValue()
	s.Load(loadOneDomain(t, nil))
	if _, err := e.cfg.ListUnits(withToken(tok), &configpb.ListUnitsRequest{}); err != nil {
		t.Fatalf("токен сброшен загрузкой: %v", err)
	}
}

// Выключенная учётка отвечает кодом USER_LOCKED (UNVERIFIED П0-11).
func TestAuthenticateDisabledUserIsLocked(t *testing.T) {
	s := fakengp.New(fakengp.Options{
		Users:    []fakengp.User{{ID: "u1", Login: "off", Name: "Off", Enabled: false}},
		Password: testPassword,
	})
	r, err := s.AuthenticateEx2(context.Background(), &authpb.AuthenticateRequest{UserName: "off", Password: testPassword})
	if err != nil {
		t.Fatal(err)
	}
	if r.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_USER_LOCKED || r.GetTokenValue() != "" {
		t.Fatalf("ответ: %v", r)
	}
}

func TestNewPanicsOnEmptyPassword(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("ожидалась паника")
		}
	}()
	fakengp.New(fakengp.Options{Users: []fakengp.User{testUser}})
}

package fakengp_test

import (
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"
	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

func TestFakeRenewIssuesNewToken(t *testing.T) {
	e := newEnv(t)
	old := e.login(t)
	*e.now = e.now.Add(time.Minute)

	r, err := e.auth.RenewSession2(withToken(old.GetTokenValue()), &authpb.RenewSessionRequest{})
	if err != nil {
		t.Fatalf("статус gRPC должен быть OK: %v", err)
	}
	if r.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK {
		t.Fatalf("error_code = %v", r.GetErrorCode())
	}
	if r.GetTokenName() != "auth_token" || r.GetTokenValue() == "" {
		t.Fatalf("token: %q %q", r.GetTokenName(), r.GetTokenValue())
	}
	if r.GetTokenValue() == old.GetTokenValue() {
		t.Fatal("продление вернуло старый токен")
	}
	if r.GetUserId() != testUser.ID {
		t.Fatalf("user_id = %q, хочу %q", r.GetUserId(), testUser.ID)
	}
	if r.GetExpiresAt() != "20261113T150600" || r.GetExpiresIn() != 300 {
		t.Fatalf("expires_at = %q, expires_in = %d", r.GetExpiresAt(), r.GetExpiresIn())
	}
}

func TestFakeRenewKeepsOldToken(t *testing.T) {
	e := newEnv(t)
	old := e.login(t)
	r, err := e.auth.RenewSession2(withToken(old.GetTokenValue()), &authpb.RenewSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if r.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK {
		t.Fatalf("error_code = %v", r.GetErrorCode())
	}

	// UNVERIFIED: П1-9 — старый токен действует до собственного срока.
	if _, err := e.cfg.ListUnits(withToken(old.GetTokenValue()), &configpb.ListUnitsRequest{}); err != nil {
		t.Fatalf("старый токен отозван при продлении: %v", err)
	}
}

func TestFakeRenewExpiredIsUnauthenticated(t *testing.T) {
	e := newEnv(t)
	old := e.login(t)
	*e.now = e.now.Add(301 * time.Second)

	_, err := e.auth.RenewSession2(withToken(old.GetTokenValue()), &authpb.RenewSessionRequest{})
	st := status.Convert(err)
	if st.Code() != codes.Unauthenticated || st.Message() != "expired auth token" {
		t.Fatalf("got %v %q", st.Code(), st.Message())
	}
}

func TestFakeRenewDisabledUserCode4(t *testing.T) {
	e, s := newEnvServer(t)
	old := e.login(t)
	disabled := testUser
	disabled.Enabled = false
	if err := s.Load(&fakengp.Store{Users: []fakengp.User{disabled}}); err != nil {
		t.Fatal(err)
	}

	r, err := e.auth.RenewSession2(withToken(old.GetTokenValue()), &authpb.RenewSessionRequest{})
	if err != nil {
		t.Fatalf("статус gRPC должен быть OK: %v", err)
	}
	if r.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_USER_LOCKED || r.GetTokenValue() != "" {
		t.Fatalf("error_code = %v, token = %q", r.GetErrorCode(), r.GetTokenValue())
	}
}

func TestFakeRenewDeletedUserCode1(t *testing.T) {
	e, s := newEnvServer(t)
	old := e.login(t)
	if err := s.Load(&fakengp.Store{}); err != nil {
		t.Fatal(err)
	}

	r, err := e.auth.RenewSession2(withToken(old.GetTokenValue()), &authpb.RenewSessionRequest{})
	if err != nil {
		t.Fatalf("статус gRPC должен быть OK: %v", err)
	}
	if r.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_GENERAL_ERROR || r.GetTokenValue() != "" {
		t.Fatalf("error_code = %v, token = %q", r.GetErrorCode(), r.GetTokenValue())
	}
}

func TestFakeRenewedTokenPassesAuth(t *testing.T) {
	e := newEnv(t)
	old := e.login(t)
	r, err := e.auth.RenewSession2(withToken(old.GetTokenValue()), &authpb.RenewSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if r.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK {
		t.Fatalf("error_code = %v", r.GetErrorCode())
	}

	units, err := e.cfg.ListUnits(withToken(r.GetTokenValue()), &configpb.ListUnitsRequest{})
	if err != nil {
		t.Fatalf("новый токен не прошёл перехватчик: %v", err)
	}
	if len(units.GetUnits()) != 1 || units.GetUnits()[0].GetUid() != "root" {
		t.Fatalf("units = %v", units.GetUnits())
	}
}

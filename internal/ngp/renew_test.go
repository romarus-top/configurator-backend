package ngp_test

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/problem"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

func startRenewFake(t *testing.T, now *time.Time, ttl time.Duration, opts ...grpc.DialOption) (*ngp.Conn, *fakengp.Server, func()) {
	t.Helper()
	st, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := fakengp.New(fakengp.Options{
		Password: testPassword,
		TokenTTL: ttl,
		Now:      func() time.Time { return *now },
	})
	if err := s.Load(st); err != nil {
		t.Fatal(err)
	}
	dialBuf, stop := fakengp.ServeBufconn(s)
	opts = append([]grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) {
			return dialBuf(ctx, addr)
		}),
	}, opts...)
	c, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"}, opts...)
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c.Close()
		stop()
	})
	return c, s, stop
}

func TestAdapterRenewsSession(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	ttl := 5 * time.Minute
	c, s, _ := startRenewFake(t, &now, ttl)
	old, err := c.Authenticate(t.Context(), "root", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)

	got, err := c.Renew(t.Context(), old, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Token == "" || got.Token == old.Token {
		t.Error("продление не выдало новый токен")
	}
	if got.UserID != old.UserID || got.Login != old.Login {
		t.Errorf("сеанс = %+v, ожидали того же пользователя и логин %q", got, old.Login)
	}
	if want := now.Add(ttl); !got.ExpiresAt.Equal(want) {
		t.Errorf("ExpiresAt = %v, ожидали %v", got.ExpiresAt, want)
	}
	if n := s.Calls()[authpb.AuthenticationService_RenewSession2_FullMethodName]; n != 1 {
		t.Errorf("RenewSession2 вызван %d раз, ожидали 1", n)
	}
}

func TestAdapterRenewUsesCallerClockForExpiresIn(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	c, _, _ := startRenewFake(t, &now, 5*time.Minute, grpc.WithChainUnaryInterceptor(
		func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
			err := invoker(ctx, method, req, reply, cc, opts...)
			if method == authpb.AuthenticationService_RenewSession2_FullMethodName {
				resp := reply.(*authpb.AuthenticateResponseEx)
				resp.ExpiresAt = ""
				resp.ExpiresIn = 90
			}
			return err
		}))
	old, err := c.Authenticate(t.Context(), "root", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	callerNow := now.Add(time.Hour)

	got, err := c.Renew(t.Context(), old, callerNow)
	if err != nil {
		t.Fatal(err)
	}
	if want := callerNow.Add(90 * time.Second); !got.ExpiresAt.Equal(want) {
		t.Errorf("ExpiresAt = %v, ожидали %v по часам вызывающего", got.ExpiresAt, want)
	}
}

func TestAdapterRenewExpiredNeedsLogin(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	ttl := time.Minute
	c, _, _ := startRenewFake(t, &now, ttl)
	old, err := c.Authenticate(t.Context(), "root", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(ttl + time.Second)

	_, err = c.Renew(t.Context(), old, now)
	if !errors.Is(err, ngp.ErrLoginRequired) {
		t.Fatalf("err = %v, ожидали признак необходимости входа", err)
	}
	if ngp.IsUnauthenticated(err) {
		t.Errorf("IsUnauthenticated не должен распознавать ErrLoginRequired по обёртке: %v", err)
	}
	if p := ngp.ToProblem(err); p.Status != 401 || p.Code != problem.CodeUnauthorized {
		t.Errorf("Problem = %v, ожидали 401 UNAUTHORIZED", p)
	}
	if strings.Contains(err.Error(), old.Token) {
		t.Error("токен попал в текст ошибки")
	}
}

func TestAdapterRenewErrorCodeUsesLoginMapping(t *testing.T) {
	tests := []struct {
		name       string
		code       authpb.AuthenticateResponseEx_EAuthenticateCode
		wantStatus int
		wantCode   string
	}{
		{name: "user locked", code: authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_USER_LOCKED, wantStatus: 403, wantCode: problem.CodePermissionDenied},
		{name: "IP blocked", code: authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_IP_BLOCKED, wantStatus: 403, wantCode: problem.CodePermissionDenied},
		{name: "deleted user", code: authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_GENERAL_ERROR, wantStatus: 502, wantCode: problem.CodeUpstreamUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
			c, _, _ := startRenewFake(t, &now, 5*time.Minute, grpc.WithChainUnaryInterceptor(
				func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
					err := invoker(ctx, method, req, reply, cc, opts...)
					if method == authpb.AuthenticationService_RenewSession2_FullMethodName {
						reply.(*authpb.AuthenticateResponseEx).ErrorCode = tt.code
					}
					return err
				}))
			old, err := c.Authenticate(t.Context(), "root", testPassword)
			if err != nil {
				t.Fatal(err)
			}

			_, err = c.Renew(t.Context(), old, now)
			p := ngp.ToProblem(err)
			if p == nil || p.Status != tt.wantStatus || p.Code != tt.wantCode {
				t.Fatalf("err = %v, ожидали %d %s", err, tt.wantStatus, tt.wantCode)
			}
			if errors.Is(err, ngp.ErrLoginRequired) {
				t.Fatalf("err = %v, error_code при статусе OK не должен требовать вход", err)
			}
			if strings.Contains(err.Error(), old.Token) {
				t.Error("токен попал в текст ошибки")
			}
		})
	}
}

func TestAdapterRenewRejectsAnotherUser(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	c, _, _ := startRenewFake(t, &now, 5*time.Minute)
	old, err := c.Authenticate(t.Context(), "root", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	old.UserID = "другой-пользователь"

	_, err = c.Renew(t.Context(), old, now)
	p := ngp.ToProblem(err)
	if p == nil || p.Status != 502 || p.Code != problem.CodeUpstreamUnavailable {
		t.Fatalf("err = %v, ожидали 502 UPSTREAM_UNAVAILABLE", err)
	}
	if p.Message != "NGP продлил сеанс другого пользователя" {
		t.Errorf("message = %q", p.Message)
	}
	if strings.Contains(err.Error(), old.Token) {
		t.Error("токен попал в текст ошибки")
	}
}

func TestAdapterRenewUnavailableMapsTo503(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	c, _, stop := startRenewFake(t, &now, 5*time.Minute)
	old, err := c.Authenticate(t.Context(), "root", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	stop()

	_, err = c.Renew(t.Context(), old, now)
	p := ngp.ToProblem(err)
	if p == nil || p.Status != 503 || p.Code != problem.CodeUpstreamUnavailable {
		t.Fatalf("err = %v, ожидали 503 UPSTREAM_UNAVAILABLE", err)
	}
}

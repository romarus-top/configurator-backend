package ngp_test

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/problem"
)

func TestAdapterMapsLoginErrorCode(t *testing.T) {
	c := dial(t, startFake(t))
	for _, tc := range []struct{ login, pass string }{
		{"root", "wrong-pass"},
		{"nobody", testPassword},
	} {
		_, err := c.Authenticate(t.Context(), tc.login, tc.pass)
		var p *problem.Problem
		if !errors.As(err, &p) {
			t.Fatalf("%s: ошибка %v не *problem.Problem", tc.login, err)
		}
		if p.Status != 401 || p.Code != problem.CodeUnauthorized {
			t.Errorf("%s: %d %s, ожидали 401 UNAUTHORIZED", tc.login, p.Status, p.Code)
		}
		if strings.Contains(err.Error(), tc.pass) {
			t.Errorf("пароль попал в текст ошибки: %v", err)
		}
	}
}

func TestAdapterMapsUnavailableToUpstream(t *testing.T) {
	cfg := startFake(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Addr = l.Addr().String()
	l.Close() // порт закрыт
	c := dial(t, cfg)

	start := time.Now()
	_, err = c.Authenticate(t.Context(), "root", testPassword)
	if d := time.Since(start); d > 3500*time.Millisecond {
		t.Errorf("ответ за %v, ожидали не больше 3,5 с", d)
	}
	var p *problem.Problem
	if !errors.As(err, &p) {
		t.Fatalf("ошибка %v не *problem.Problem", err)
	}
	if p.Status != 503 || p.Code != problem.CodeUpstreamUnavailable {
		t.Errorf("%d %s, ожидали 503 UPSTREAM_UNAVAILABLE", p.Status, p.Code)
	}
}

func TestToProblemTable(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
		code   string
		msg    string // подстрока message; пусто — не проверять
	}{
		{"Unavailable", status.Error(codes.Unavailable, "x"), 503, problem.CodeUpstreamUnavailable, ""},
		{"DeadlineExceeded", status.Error(codes.DeadlineExceeded, "x"), 503, problem.CodeUpstreamUnavailable, ""},
		{"context deadline", context.DeadlineExceeded, 503, problem.CodeUpstreamUnavailable, ""},
		{"Unauthenticated", status.Error(codes.Unauthenticated, "x"), 401, problem.CodeUnauthorized, ""},
		{"PermissionDenied", status.Error(codes.PermissionDenied, "x"), 403, problem.CodePermissionDenied, ""},
		{"NotFound", status.Error(codes.NotFound, "x"), 404, problem.CodeNotFound, ""},
		{"Internal", status.Error(codes.Internal, "x"), 502, problem.CodeUpstreamUnavailable, "Internal"},
		{"InvalidArgument", status.Error(codes.InvalidArgument, "x"), 502, problem.CodeUpstreamUnavailable, "InvalidArgument"},
		{"net error", &net.OpError{Op: "dial", Err: errors.New("refused")}, 503, problem.CodeUpstreamUnavailable, ""},
		{"Problem как есть", problem.New(403, problem.CodePermissionDenied, "нет"), 403, problem.CodePermissionDenied, "нет"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := ngp.ToProblem(tc.err)
			if p.Status != tc.status || p.Code != tc.code {
				t.Errorf("%d %s, ожидали %d %s", p.Status, p.Code, tc.status, tc.code)
			}
			if tc.msg != "" && !strings.Contains(p.Message, tc.msg) {
				t.Errorf("message %q не содержит %q", p.Message, tc.msg)
			}
			if p.Message == "" {
				t.Error("пустой message")
			}
		})
	}
	if ngp.ToProblem(nil) != nil {
		t.Error("ToProblem(nil) должен вернуть nil")
	}
}

func TestIsUnauthenticated(t *testing.T) {
	if !ngp.IsUnauthenticated(status.Error(codes.Unauthenticated, "x")) {
		t.Error("Unauthenticated не распознан")
	}
	if ngp.IsUnauthenticated(status.Error(codes.Unavailable, "x")) || ngp.IsUnauthenticated(nil) {
		t.Error("ложное срабатывание")
	}
}

// silentServer принимает соединения и ничего не отвечает (TLS не завершается).
func silentServer(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { <-done; c.Close() }()
		}
	}()
	t.Cleanup(func() { close(done); l.Close() })
	return l.Addr().String()
}

func TestSilentNGPReturns503InTime(t *testing.T) {
	cfg := startFake(t)
	cfg.Addr = silentServer(t)
	cfg.CallTimeout = 500 * time.Millisecond
	c := dial(t, cfg)

	check := func(name string, call func(ctx context.Context) error) {
		// Сторож отменяет вызов, чтобы красный тест не висел; дедлайна у контекста нет.
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		defer time.AfterFunc(6*time.Second, cancel).Stop()
		start := time.Now()
		err := call(ctx)
		if d := time.Since(start); d > 3500*time.Millisecond {
			t.Errorf("%s: ответ за %v, ожидали не больше 3,5 с", name, d)
		}
		p := ngp.ToProblem(err)
		if p == nil || p.Status != 503 || p.Code != problem.CodeUpstreamUnavailable {
			t.Errorf("%s: %v, ожидали 503 UPSTREAM_UNAVAILABLE", name, err)
		}
	}
	check("ListUnits", func(ctx context.Context) error {
		_, err := c.Config().ListUnits(ctx, &configpb.ListUnitsRequest{})
		return err
	})
	check("Authenticate", func(ctx context.Context) error {
		_, err := c.Authenticate(ctx, "root", testPassword)
		return err
	})
}

func TestToProblemCanceledHasOwnMessage(t *testing.T) {
	p := ngp.ToProblem(context.Canceled)
	if p.Status != 503 || p.Code != problem.CodeUpstreamUnavailable {
		t.Errorf("%d %s", p.Status, p.Code)
	}
	if strings.Contains(p.Message, "вовремя") || !strings.Contains(p.Message, "отменён") {
		t.Errorf("message = %q", p.Message)
	}
}

// Статус gRPC Canceled (отмена запроса, пришедшая статусом) — как context.Canceled.
func TestToProblemGRPCCanceledLikeContextCanceled(t *testing.T) {
	p := ngp.ToProblem(status.Error(codes.Canceled, "context canceled"))
	if p.Status != 503 || p.Code != problem.CodeUpstreamUnavailable || p.Message != "запрос к NGP отменён" {
		t.Errorf("%d %s %q", p.Status, p.Code, p.Message)
	}
}

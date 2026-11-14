package fakengp_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"maps"
	"net"
	"regexp"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"
	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	groupspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/groups"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

const testPassword = "test-pass-not-a-secret"

var testUser = fakengp.User{ID: "11111111-2222-3333-4444-555555555555", Login: "root", Name: "Root", Enabled: true}

type env struct {
	conn *grpc.ClientConn
	auth authpb.AuthenticationServiceClient
	cfg  configpb.ConfigurationServiceClient
	now  *time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e, _ := newEnvServer(t)
	return e
}

func newEnvServer(t *testing.T) (*env, *fakengp.Server) {
	t.Helper()
	return newEnvWithOptions(t, fakengp.Options{
		Users:    []fakengp.User{testUser},
		Password: testPassword,
		TokenTTL: 300 * time.Second,
	})
}

func newEnvWithOptions(t *testing.T, opts fakengp.Options) (*env, *fakengp.Server) {
	t.Helper()
	now := time.Date(2026, 11, 13, 15, 0, 0, 0, time.UTC)
	e := &env{now: &now}
	if opts.Now == nil {
		opts.Now = func() time.Time { return *e.now }
	}
	s := fakengp.New(opts)
	dial, stop := fakengp.ServeBufconn(s)
	t.Cleanup(stop)
	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(dial), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	e.conn = conn
	e.auth = authpb.NewAuthenticationServiceClient(conn)
	e.cfg = configpb.NewConfigurationServiceClient(conn)
	return e, s
}

func (e *env) login(t *testing.T) *authpb.AuthenticateResponseEx {
	t.Helper()
	r, err := e.auth.AuthenticateEx2(context.Background(),
		&authpb.AuthenticateRequest{UserName: testUser.Login, Password: testPassword})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func withToken(token string) context.Context {
	return metadata.AppendToOutgoingContext(context.Background(), "auth_token", token)
}

func TestFakeAuthenticateEx2ReturnsAuthToken(t *testing.T) {
	e := newEnv(t)
	r := e.login(t)
	if r.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK {
		t.Fatalf("error_code = %v", r.GetErrorCode())
	}
	if r.GetTokenName() != "auth_token" || r.GetTokenValue() == "" {
		t.Fatalf("token: %q %q", r.GetTokenName(), r.GetTokenValue())
	}
	if r.GetUserId() != testUser.ID {
		t.Fatalf("user_id = %q", r.GetUserId())
	}
	if !regexp.MustCompile(`^\d{8}T\d{6}$`).MatchString(r.GetExpiresAt()) {
		t.Fatalf("expires_at = %q", r.GetExpiresAt())
	}
	if r.GetExpiresAt() != "20261113T150500" || r.GetExpiresIn() != 300 {
		t.Fatalf("expires_at = %q, expires_in = %d", r.GetExpiresAt(), r.GetExpiresIn())
	}
}

func TestFakeAuthenticateEx2WrongPassword(t *testing.T) {
	e := newEnv(t)
	for _, req := range []*authpb.AuthenticateRequest{
		{UserName: testUser.Login, Password: "wrong"},
		{UserName: "nobody", Password: testPassword},
	} {
		r, err := e.auth.AuthenticateEx2(context.Background(), req)
		if err != nil {
			t.Fatalf("статус gRPC должен быть OK: %v", err)
		}
		if r.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_WRONG_CREDENTIALS || r.GetTokenValue() != "" {
			t.Fatalf("code = %v, token = %q", r.GetErrorCode(), r.GetTokenValue())
		}
	}
}

func TestFakeRejectsCallWithoutAuthToken(t *testing.T) {
	e := newEnv(t)
	_, err := e.cfg.ListUnits(context.Background(), &configpb.ListUnitsRequest{})
	st := status.Convert(err)
	if st.Code() != codes.Unauthenticated || st.Message() != "missing auth token" {
		t.Fatalf("got %v %q", st.Code(), st.Message())
	}
}

func TestFakeRejectsUnknownToken(t *testing.T) {
	e := newEnv(t)
	_, err := e.cfg.ListUnits(withToken("bogus"), &configpb.ListUnitsRequest{})
	st := status.Convert(err)
	if st.Code() != codes.Unauthenticated || st.Message() != "invalid auth token" {
		t.Fatalf("got %v %q", st.Code(), st.Message())
	}
}

func TestFakeRejectsExpiredToken(t *testing.T) {
	e := newEnv(t)
	tok := e.login(t).GetTokenValue()
	*e.now = e.now.Add(301 * time.Second)
	_, err := e.cfg.ListUnits(withToken(tok), &configpb.ListUnitsRequest{})
	st := status.Convert(err)
	if st.Code() != codes.Unauthenticated || st.Message() != "expired auth token" {
		t.Fatalf("got %v %q", st.Code(), st.Message())
	}
}

func TestFakeRejectsTwoTokenValues(t *testing.T) {
	e := newEnv(t)
	tok := e.login(t).GetTokenValue()
	ctx := metadata.AppendToOutgoingContext(context.Background(), "auth_token", tok, "auth_token", tok)
	_, err := e.cfg.ListUnits(ctx, &configpb.ListUnitsRequest{})
	if status.Convert(err).Message() != "missing auth token" {
		t.Fatalf("got %v", err)
	}
}

func TestFakeListUnitsEmptyListReturnsRoot(t *testing.T) {
	e := newEnv(t)
	tok := e.login(t).GetTokenValue()
	// маска display_mode на корень не действует (Н-1)
	r, err := e.cfg.ListUnits(withToken(tok), &configpb.ListUnitsRequest{DisplayMode: int32(configpb.EUnitDisplayMode_VM_WITH_PROPERTIES)})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.GetUnits()) != 1 {
		t.Fatalf("units = %d", len(r.GetUnits()))
	}
	root := r.GetUnits()[0]
	if root.GetUid() != "root" || root.GetDisplayId() != "root" || root.GetType() != "root" {
		t.Fatalf("root = %v", root)
	}
	if len(root.GetUnits()) != 1 {
		t.Fatalf("root.units = %d", len(root.GetUnits()))
	}
	dom := root.GetUnits()[0]
	if dom.GetType() != "Domain" || dom.GetUid() != "domains/"+dom.GetDisplayId() ||
		dom.GetStatus() != configpb.EUnitStatus_UNIT_STATUS_ACTIVE {
		t.Fatalf("domain = %v", dom)
	}
	if len(dom.GetUnits()) == 0 {
		t.Fatal("в домене нет узлов")
	}
	n := dom.GetUnits()[0]
	if n.GetType() != "Node" || n.GetUid() != "hosts/"+n.GetDisplayId() || !n.GetStripped() ||
		n.GetStatus() != configpb.EUnitStatus_UNIT_STATUS_ACTIVE || len(n.GetUnits()) != 0 {
		t.Fatalf("node = %v", n)
	}
}

func TestFakeListUnitsUnknownUID(t *testing.T) {
	e := newEnv(t)
	tok := e.login(t).GetTokenValue()
	r, err := e.cfg.ListUnits(withToken(tok), &configpb.ListUnitsRequest{UnitUids: []string{"hosts/NODE1/DeviceIpint.99", "nonsense"}})
	if err != nil {
		t.Fatalf("статус gRPC должен быть OK: %v", err)
	}
	if len(r.GetUnits()) != 0 || len(r.GetNotFoundObjects()) != 2 || len(r.GetUnreachableObjects()) != 0 {
		t.Fatalf("resp = %v", r)
	}
}

func TestFakeServesTLS(t *testing.T) {
	ca, err := fakengp.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := ca.ServerTLSConfig("localhost", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	s := fakengp.New(fakengp.Options{Users: []fakengp.User{testUser}, Password: testPassword})
	gs := s.GRPCServer(grpc.Creds(credentials.NewTLS(cfg)))
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go gs.Serve(lis)
	t.Cleanup(gs.Stop)

	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca.CertPEM()) {
		t.Fatal("PEM центра не разобран")
	}
	call := func(roots *x509.CertPool) error {
		conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(
			credentials.NewTLS(&tls.Config{RootCAs: roots, ServerName: "localhost"})))
		if err != nil {
			return err
		}
		defer conn.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		r, err := authpb.NewAuthenticationServiceClient(conn).AuthenticateEx2(ctx,
			&authpb.AuthenticateRequest{UserName: testUser.Login, Password: testPassword})
		if err != nil {
			return err
		}
		if r.GetTokenValue() == "" {
			t.Error("пустой токен")
		}
		return nil
	}
	if err := call(pool); err != nil {
		t.Fatalf("с корнем: %v", err)
	}
	if err := call(x509.NewCertPool()); err == nil {
		t.Fatal("без корня ожидалась ошибка TLS")
	}
}

func TestFakeCountsCallsPerMethod(t *testing.T) {
	e, s := newEnvServer(t)
	tok := e.login(t).GetTokenValue()
	for range 2 {
		if _, err := e.cfg.ListUnits(withToken(tok), &configpb.ListUnitsRequest{}); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]int{
		authpb.AuthenticationService_AuthenticateEx2_FullMethodName: 1,
		configpb.ConfigurationService_ListUnits_FullMethodName:      2,
	}
	if got := s.Calls(); !maps.Equal(got, want) {
		t.Fatalf("calls = %v, want %v", got, want)
	}
}

func TestFakeCountsConcurrentCalls(t *testing.T) {
	e, s := newEnvServer(t)
	tok := e.login(t).GetTokenValue()
	const callCount = 64
	start := make(chan struct{})
	errs := make(chan error, callCount)
	var wg sync.WaitGroup
	for range callCount {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := e.cfg.ListUnits(withToken(tok), &configpb.ListUnitsRequest{})
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := s.Calls()[configpb.ConfigurationService_ListUnits_FullMethodName]; got != callCount {
		t.Fatalf("ListUnits calls = %d, want %d", got, callCount)
	}
}

func TestFakeCallsReturnsCopy(t *testing.T) {
	e, s := newEnvServer(t)
	e.login(t)
	calls := s.Calls()
	calls[authpb.AuthenticationService_AuthenticateEx2_FullMethodName] = 99
	calls["/test.Service/Extra"] = 1
	got := s.Calls()
	if got[authpb.AuthenticationService_AuthenticateEx2_FullMethodName] != 1 || len(got) != 1 {
		t.Fatalf("изменение копии затронуло сервер: %v", got)
	}
}

func TestFakeDoesNotCountUnauthenticatedCall(t *testing.T) {
	e, s := newEnvServer(t)
	_, err := e.cfg.ListUnits(context.Background(), &configpb.ListUnitsRequest{})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("code = %v, want %v", status.Code(err), codes.Unauthenticated)
	}
	if got := s.Calls(); len(got) != 0 {
		t.Fatalf("неаутентифицированный вызов посчитан: %v", got)
	}
}

func TestFakeCountsStreamingCalls(t *testing.T) {
	e, s := newEnvServer(t)
	tok := e.login(t).GetTokenValue()
	stream, err := domainpb.NewDomainServiceClient(e.conn).ListCameras(withToken(tok), &domainpb.ListCamerasRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stream.Recv(); err != io.EOF {
		t.Fatalf("ошибка = %v, want io.EOF", err)
	}
	if got := s.Calls()[domainpb.DomainService_ListCameras_FullMethodName]; got != 1 {
		t.Fatalf("ListCameras calls = %d, want 1", got)
	}
}

func TestFakeRegistersGroupManager(t *testing.T) {
	e := newEnv(t)
	tok := e.login(t).GetTokenValue()
	_, err := groupspb.NewGroupManagerClient(e.conn).ListGroups(withToken(tok), &groupspb.ListGroupsRequest{})
	st := status.Convert(err)
	if st.Code() != codes.OK {
		t.Fatalf("code = %v, message = %q; want %v", st.Code(), st.Message(), codes.OK)
	}
}

func TestFakeRegistersDomainService(t *testing.T) {
	e := newEnv(t)
	tok := e.login(t).GetTokenValue()
	_, err := domainpb.NewDomainServiceClient(e.conn).GetVersion(withToken(tok), &domainpb.GetVersionRequest{})
	st := status.Convert(err)
	if st.Code() != codes.Unimplemented {
		t.Fatalf("code = %v, message = %q; want %v", st.Code(), st.Message(), codes.Unimplemented)
	}
}

func TestFakeDelay(t *testing.T) {
	const delay = 60 * time.Millisecond
	e, _ := newEnvWithOptions(t, fakengp.Options{
		Users:    []fakengp.User{testUser},
		Password: testPassword,
		Delay:    delay,
	})
	start := time.Now()
	e.login(t)
	if elapsed := time.Since(start); elapsed < delay {
		t.Fatalf("RPC завершился за %v, задержка %v", elapsed, delay)
	}
}

func TestFakeDelayHonorsContextCancel(t *testing.T) {
	e, _ := newEnvWithOptions(t, fakengp.Options{
		Users:    []fakengp.User{testUser},
		Password: testPassword,
		Delay:    500 * time.Millisecond,
	})
	tok := e.login(t).GetTokenValue()
	ctx, cancel := context.WithTimeout(withToken(tok), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := e.cfg.ListUnits(ctx, &configpb.ListUnitsRequest{})
	if status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("code = %v, want %v (err = %v)", status.Code(err), codes.DeadlineExceeded, err)
	}
	if elapsed := time.Since(start); elapsed >= 400*time.Millisecond {
		t.Fatalf("отмена ждала %v вместо выхода по контексту", elapsed)
	}
}

package main

// Волна Ч1 плана docs/plans/С-проверки-на-стенде.md: вход, срок токена, RenewSession2,
// открытый PullEvents за сроком токена (строки С-3, С-4, П12-5, П0-2, П0-7, П1-8, П1-9).
// Только чтение: вход, продление, GetRestrictedConfig, подписка на пульс. Токены не печатаются.

import (
	"context"
	"fmt"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	securitypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/security"
)

type authProbe struct {
	start time.Time
	auth  authpb.AuthenticationServiceClient
	sec   securitypb.SecurityServiceClient
	ev    eventspb.DomainNotifierClient
}

func (p *authProbe) at() string { return fmt.Sprintf("t=%5.1fs", time.Since(p.start).Seconds()) }

func withTok(ctx context.Context, tok string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, "auth_token", tok)
}

// tokenInfo печатает срок токена: expires_at, expires_in, claims iat/exp/sid, и сверяет expires_at с exp.
func (p *authProbe) tokenInfo(name string, r *authpb.AuthenticateResponseEx, sent time.Time) {
	c := jwtClaims(r.GetTokenValue())
	fmt.Printf("%s %s: error_code=%v expires_at=%q expires_in=%d user_id=%s roles_ids=%v\n",
		p.at(), name, r.GetErrorCode(), r.GetExpiresAt(), r.GetExpiresIn(), r.GetUserId(), r.GetRolesIds())
	exp, perr := time.Parse("20060102T150405", r.GetExpiresAt())
	if perr != nil {
		fmt.Printf("  expires_at не в формате YYYYMMDDTHHMMSS: %v\n", perr)
	} else {
		fmt.Printf("  expires_at как UTC = %s; минус время запроса (UTC) = %.0f с\n",
			exp.Format(time.RFC3339), exp.Sub(sent.UTC()).Seconds())
	}
	if c != nil {
		iat, _ := c["iat"].(float64)
		jexp, _ := c["exp"].(float64)
		fmt.Printf("  JWT: iat=%s exp=%s exp-iat=%.0f с sid=%v iss=%v aud=%v\n",
			time.Unix(int64(iat), 0).UTC().Format(time.RFC3339), time.Unix(int64(jexp), 0).UTC().Format(time.RFC3339),
			jexp-iat, c["sid"], c["iss"], c["aud"])
		if perr == nil {
			fmt.Printf("  expires_at == JWT exp: %v\n", exp.Unix() == int64(jexp))
		}
	}
}

func (p *authProbe) login(ctx context.Context, who, user, pw string) *authpb.AuthenticateResponseEx {
	sent := time.Now()
	r, err := p.auth.AuthenticateEx2(ctx, &authpb.AuthenticateRequest{UserName: user, Password: pw})
	if err != nil {
		fmt.Printf("%s вход %s: ошибка gRPC %v\n", p.at(), who, err)
		return nil
	}
	p.tokenInfo("вход "+who, r, sent)
	return r
}

func (p *authProbe) renew(ctx context.Context, name, tok string) *authpb.AuthenticateResponseEx {
	sent := time.Now()
	r, err := p.auth.RenewSession2(withTok(ctx, tok), &authpb.RenewSessionRequest{})
	if err != nil {
		st := status.Convert(err)
		fmt.Printf("%s %s: gRPC %v %q\n", p.at(), name, st.Code(), st.Message())
		return nil
	}
	p.tokenInfo(name, r, sent)
	return r
}

// call — обычный унарный RPC (GetRestrictedConfig) с токеном: жив ли токен.
func (p *authProbe) call(ctx context.Context, name, tok string) {
	_, err := p.sec.GetRestrictedConfig(withTok(ctx, tok), &securitypb.GetRestrictedConfigRequest{})
	st := status.Convert(err)
	fmt.Printf("%s GetRestrictedConfig %s: %v %q\n", p.at(), name, st.Code(), st.Message())
}

// userIndex сверяет user_id входа с current_user.index GetRestrictedConfig побуквенно (П0-7).
func (p *authProbe) userIndex(ctx context.Context, who string, r *authpb.AuthenticateResponseEx) {
	if r == nil || r.GetTokenValue() == "" {
		return
	}
	cfg, err := p.sec.GetRestrictedConfig(withTok(ctx, r.GetTokenValue()), &securitypb.GetRestrictedConfigRequest{})
	if err != nil {
		fmt.Printf("%s П0-7 %s: GetRestrictedConfig %v\n", p.at(), who, err)
		return
	}
	idx := cfg.GetCurrentUser().GetIndex()
	fmt.Printf("%s П0-7 %s: user_id=%q current_user.index=%q побуквенно равны=%v login=%q\n",
		p.at(), who, r.GetUserId(), idx, r.GetUserId() == idx, cfg.GetCurrentUser().GetLogin())
}

// stream держит PullEvents с одним токеном без продления и переподключения и печатает,
// когда пришёл последний пакет и чем поток кончился.
type stream struct {
	name    string
	mu      sync.Mutex
	packets int
	events  int
	last    time.Time
	ended   string
	endedAt time.Time
}

func (p *authProbe) open(ctx context.Context, name, tok string) *stream {
	s := &stream{name: name}
	id := fmt.Sprintf("cfg-probe-auth-%s-%d", name, time.Now().UnixNano())
	cs, err := p.ev.PullEvents(withTok(ctx, tok), &eventspb.PullEventsRequest{SubscriptionId: id})
	if err != nil {
		fmt.Printf("%s поток %s: открыть не удалось: %v\n", p.at(), name, err)
		s.ended, s.endedAt = err.Error(), time.Now()
		return s
	}
	fmt.Printf("%s поток %s открыт (%s)\n", p.at(), name, id)
	go p.read(s, cs)
	return s
}

func (p *authProbe) read(s *stream, cs grpc.ServerStreamingClient[eventspb.Events]) {
	for {
		pk, err := cs.Recv()
		s.mu.Lock()
		if err != nil {
			st := status.Convert(err)
			s.ended, s.endedAt = fmt.Sprintf("%v %q", st.Code(), st.Message()), time.Now()
			s.mu.Unlock()
			fmt.Printf("%s поток %s закрыт: %s\n", p.at(), s.name, s.ended)
			return
		}
		if s.packets == 0 {
			fmt.Printf("%s поток %s: первый пакет, событий %d\n", p.at(), s.name, len(pk.GetItems()))
		}
		s.packets++
		s.events += len(pk.GetItems())
		s.last = time.Now()
		s.mu.Unlock()
	}
}

func (p *authProbe) report(s *stream) {
	s.mu.Lock()
	defer s.mu.Unlock()
	last := "нет"
	if !s.last.IsZero() {
		last = fmt.Sprintf("t=%.1fs", s.last.Sub(p.start).Seconds())
	}
	state := "открыт"
	if s.ended != "" {
		state = fmt.Sprintf("закрыт t=%.1fs: %s", s.endedAt.Sub(p.start).Seconds(), s.ended)
	}
	fmt.Printf("%s поток %s: пакетов %d (событий %d), последний пакет %s; %s\n", p.at(), s.name, s.packets, s.events, last, state)
}

func (p *authProbe) sleepUntil(sec float64) {
	if d := time.Until(p.start.Add(time.Duration(sec * float64(time.Second)))); d > 0 {
		time.Sleep(d)
	}
}

// probeAuth — сценарий Ч1. hold — сколько держать потоки после срока исходного токена.
func probeAuth(cc *grpc.ClientConn, creds map[string]string, hold time.Duration) {
	p := &authProbe{start: time.Now(), auth: authpb.NewAuthenticationServiceClient(cc),
		sec: securitypb.NewSecurityServiceClient(cc), ev: eventspb.NewDomainNotifierClient(cc)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	uctx := func() (context.Context, context.CancelFunc) { return context.WithTimeout(ctx, 30*time.Second) }

	c, cc1 := uctx()
	fmt.Printf("== Ч1: старт %s (UTC %s)\n", p.start.Format(time.RFC3339), p.start.UTC().Format(time.RFC3339))
	t0 := p.login(c, "root", creds["CONFIGURATOR_DEV_NGP_USER"], creds["CONFIGURATOR_DEV_NGP_PASSWORD"])
	if t0 == nil || t0.GetTokenValue() == "" {
		fail("вход root не удался")
	}
	p.userIndex(c, "root", t0)
	if u := creds["CONFIGURATOR_TEST_ACTAS_USER"]; u != "" {
		p.userIndex(c, "root2", p.login(c, "root2", u, creds["CONFIGURATOR_TEST_ACTAS_PASSWORD"]))
	}
	if u := creds["CONFIGURATOR_STAND_NARROW_NGP_USER"]; u != "" {
		p.userIndex(c, "u1", p.login(c, "u1", u, creds["CONFIGURATOR_STAND_NARROW_NGP_PASSWORD"]))
	}
	cc1()
	ttl := float64(t0.GetExpiresIn())
	if ttl <= 0 {
		ttl = 300
	}

	// S0 — поток с исходным токеном, его никто не продлевает (С-4, П12-5).
	s0 := p.open(ctx, "S0-T0", t0.GetTokenValue())

	p.sleepUntil(30)
	c, cc1 = uctx()
	t1 := p.renew(c, "RenewSession2(T0) -> T1", t0.GetTokenValue())
	if t1 != nil {
		p.call(c, "T1 (новый)", t1.GetTokenValue())
	}
	p.call(c, "T0 после продления (П1-9)", t0.GetTokenValue())
	cc1()

	p.sleepUntil(ttl - 20)
	c, cc1 = uctx()
	var t2 *authpb.AuthenticateResponseEx
	if t1 != nil {
		t2 = p.renew(c, "RenewSession2(T1) -> T2", t1.GetTokenValue())
	}
	p.call(c, "T0 за 20 с до срока", t0.GetTokenValue())
	cc1()

	p.sleepUntil(ttl + 15)
	c, cc1 = uctx()
	fmt.Printf("== %s: срок T0 прошёл 15 с назад\n", p.at())
	p.call(c, "T0 после срока (П1-8)", t0.GetTokenValue())
	p.renew(c, "RenewSession2(T0) после срока (П1-8)", t0.GetTokenValue())
	if t1 != nil {
		p.call(c, "T1 после продления в T2 (П1-9)", t1.GetTokenValue())
	}
	cc1()
	p.report(s0)
	var s2 *stream
	if t2 != nil {
		s2 = p.open(ctx, "S2-T2", t2.GetTokenValue()) // П12-5: новый поток с продлённым токеном
		c, cc1 = uctx()
		p.call(c, "T2 (цепочка дольше срока без пароля, С-3)", t2.GetTokenValue())
		cc1()
	}

	p.sleepUntil(ttl + 15 + hold.Seconds())
	fmt.Printf("== %s: итог\n", p.at())
	p.report(s0)
	if s2 != nil {
		p.report(s2)
	}
}

package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc/metadata"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/standreset"
)

// Sessions даёт обработчикам сеанс NGP. Это единственное место, где архитектура знает
// о способе входа: разработческая заглушка З-1 (NewDevLogin) потом заменяется реальным
// входом по ADR-003 на месте реализации этого интерфейса.
type Sessions interface {
	// Do вызывает fn с контекстом, несущим токен NGP. Если NGP отклонил токен
	// (UNAUTHENTICATED), реализация входит заново и вызывает fn ещё один раз.
	Do(ctx context.Context, fn func(ctx context.Context, s ngp.Session) error) error
}

// StandStateReader читает состояние поддельного NGP для заглушки З-2.
type StandStateReader interface {
	State(ctx context.Context) (standreset.State, error)
}

type standExportGrantRequest struct {
	Allowed          *bool
	PasswordRequired *bool
	PrivacyForced    *bool
	Refusal          *string
}

type standRequest struct {
	generation uint64
	actor      string
	unread     int
	summaryOff bool
	timezone   string
	// hidden — stand.hiddenIds (В-81): не показывать в перечнях /units.
	hidden       map[string]bool
	exportGrant  *standExportGrantRequest
	exportDenied map[string]bool
	otherCluster map[string]string
	// warmUntil и unavailable — прогрев и частичный ответ стенда (Т10, warmup.go).
	warmUntil   time.Time
	unavailable json.RawMessage
}

func newStandRequest(state standreset.State) standRequest {
	request := standRequest{
		generation: state.Generation, actor: state.Actor,
		unread: state.Unread, summaryOff: state.SummaryOff, timezone: state.Timezone,
	}
	if len(state.HiddenIDs) > 0 {
		request.hidden = make(map[string]bool, len(state.HiddenIDs))
		for _, uid := range state.HiddenIDs {
			request.hidden[uid] = true
		}
	}
	if state.ExportGrant != nil {
		request.exportGrant = &standExportGrantRequest{
			Allowed: state.ExportGrant.Allowed, PasswordRequired: state.ExportGrant.PasswordRequired,
			PrivacyForced: state.ExportGrant.PrivacyForced, Refusal: state.ExportGrant.Refusal,
		}
	}
	if len(state.ExportDenied) > 0 {
		request.exportDenied = make(map[string]bool, len(state.ExportDenied))
		for _, uid := range state.ExportDenied {
			request.exportDenied[uid] = true
		}
	}
	request.otherCluster = state.OtherCluster
	request.warmUntil = state.WarmUntil
	request.unavailable = state.Unavailable
	return request
}

type standRequestKey struct{}

// WithStandState добавляет состояние стенда перед продуктовым запросом. Включать
// разрешено только ключом служебных операций; без enabled обработчик возвращается как есть.
func WithStandState(next http.Handler, stand StandStateReader, enabled bool) http.Handler {
	if !enabled {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" || r.URL.Path == "/ready" || strings.HasPrefix(r.URL.Path, "/test/") {
			next.ServeHTTP(w, r)
			return
		}
		state, err := stand.State(r.Context())
		if err != nil {
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable,
				"не удалось прочитать состояние стенда"))
			return
		}
		ctx := context.WithValue(r.Context(), standRequestKey{}, newStandRequest(state))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func standState(ctx context.Context) standRequest {
	state, _ := ctx.Value(standRequestKey{}).(standRequest)
	return state
}

func standGeneration(ctx context.Context) uint64 {
	return standState(ctx).generation
}

// reloginMargin — за сколько до ExpiresAt токен считается истёкшим.
// Если срок токена короче запаса, запас не применяется (см. remember).
const reloginMargin = 60 * time.Second

// renewRetryDelay ограничивает повторы после сбоя: не более 12 в минуту,
// при этом в минутном окне до ExpiresAt остаётся несколько попыток.
const renewRetryDelay = 5 * time.Second

// NewDevLogin — заглушка З-1 (docs/dev-notes/заглушки.md): запросы выполняются от имени
// одной учётки NGP из окружения. Токен лежит в памяти; пароль нигде не пишется в журнал
// и не попадает в ошибки. Включается только явно (CONFIGURATOR_DEV_LOGIN=1).
func NewDevLogin(conn *ngp.Conn, login, password string, now func() time.Time) Sessions {
	return &devLogin{conn: conn, login: login, password: password, now: now, sem: make(chan struct{}, 1)}
}

// NewStandDevLogin добавляет к З-1 состояние стенда З-2. Оно нужно и для прогрева
// индекса вне HTTP-запроса; в продуктовом запросе состояние уже даёт WithStandState.
// actAs — пароли учёток actAs из состояния стенда (В-82, Б-3).
func NewStandDevLogin(conn *ngp.Conn, login, password string, actAs ActAsPasswords, now func() time.Time, stand StandStateReader) Sessions {
	d := NewDevLogin(conn, login, password, now).(*devLogin)
	d.stand = stand
	d.actAs = actAs
	return d
}

// ActAsPasswords — пароли учёток actAs на стенде. ByLogin — свой пароль логина (Б-3, решение владельца
// 2026-11-30). Пользователь набора (FixtureLogins: логин → uid NGP) входит с паролем Fixture
// (С-Н5 доводки 0.11.1, standreset.FixtureUserPassword): набор заводит его без пароля (В-140), поэтому
// неудачный вход задаёт ему этот пароль учёткой З-1 и повторяется. Остальные логины — с Default
// (В-82), а при пустом Default — с паролем З-1.
type ActAsPasswords struct {
	Default       string
	ByLogin       map[string]string
	Fixture       string
	FixtureLogins map[string]string
}

// NewSystemLogin — сеанс системного аккаунта NGP, который строит общий индекс и держит его подписку
// (план «Большой домен», 3.5). Вход, продление токена до срока и повторный вход по UNAUTHENTICATED —
// как у З-1; учётка не меняется по состоянию стенда. На стенде — административная учётка (root).
func NewSystemLogin(conn *ngp.Conn, login, password string, now func() time.Time) Sessions {
	d := NewDevLogin(conn, login, password, now).(*devLogin)
	d.system = true
	return d
}

// SystemDo переводит сеанс в вызов с токеном без сведений о сеансе — форма standreset.KV.Do.
// Режим стенда читает своё состояние под системным аккаунтом (К-32): учётка запроса
// становится известна только из этого состояния.
func SystemDo(sessions Sessions) func(ctx context.Context, fn func(ctx context.Context) error) error {
	return func(ctx context.Context, fn func(ctx context.Context) error) error {
		return sessions.Do(ngp.WithOrigin(metadata.NewOutgoingContext(ctx, metadata.MD{}), ngp.Origin(ctx)), func(ctx context.Context, _ ngp.Session) error { return fn(ctx) })
	}
}

type devLogin struct {
	// system — сеанс системного аккаунта: состояние стенда не подменяет учётку (NewSystemLogin).
	system   bool
	conn     *ngp.Conn
	login    string
	password string
	// actAs — пароли учёток actAs, если они не совпадают с паролем З-1 (NewStandDevLogin).
	actAs ActAsPasswords
	// ensurePassword — у пользователя набора: задать ему пароль набора перед повтором входа (С-Н5).
	ensurePassword func(context.Context) error
	now            func() time.Time
	stand          StandStateReader

	actorsMu sync.Mutex
	actors   map[string]*devLogin

	sem    chan struct{} // один вход или продление на все параллельные запросы
	mu     sync.Mutex    // защищает cached, validUntil, renewAfter и lastErr
	cached *ngp.Session
	// validUntil — до какого момента cached годен без продления; нулевое время — до первого
	// UNAUTHENTICATED (срок неизвестен или уже прошёл по часам бакенда).
	validUntil time.Time
	// renewAfter — когда после неудачи снова можно пробовать продление. До этого
	// момента запросы используют cached, пока не наступил его ExpiresAt.
	renewAfter time.Time

	// Неудачный вход, закончившийся, пока запрос ждал мьютекс, отдаётся ждавшим как есть:
	// иначе при молчащем NGP N параллельных запросов выстроились бы в очередь по 3 с.
	failures atomic.Int64
	lastErr  error // под mu
}

// DoAs вызывает fn от имени автора фонового задания, сохраняя его права NGP.
// Состояние стенда кладётся в контекст, как в Do: по его поколению шаги операции берут индекс
// (cachedIndexSource.Index), без него — индекс поколения 0, устаревший после сброса (ПЗ-К1).
// Учётку состояние не подменяет: fn идёт от автора.
func (d *devLogin) DoAs(ctx context.Context, login string, fn func(context.Context, ngp.Session) error) error {
	// Метаданные сбрасываются, чтобы не задвоить токен; адрес клиента (G1) возвращается.
	ctx = ngp.WithOrigin(metadata.NewOutgoingContext(ctx, metadata.MD{}), ngp.Origin(ctx))
	if _, ok := ctx.Value(standRequestKey{}).(standRequest); !ok && d.stand != nil && !d.system {
		state, err := d.stand.State(ctx)
		if err != nil {
			return problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable,
				"не удалось прочитать состояние стенда")
		}
		ctx = context.WithValue(ctx, standRequestKey{}, newStandRequest(state))
	}
	return d.forLogin(login).do(ctx, fn)
}

func (d *devLogin) Do(ctx context.Context, fn func(context.Context, ngp.Session) error) error {
	if d.system {
		return d.do(ctx, fn)
	}
	state, ok := ctx.Value(standRequestKey{}).(standRequest)
	if !ok && d.stand != nil {
		standState, err := d.stand.State(ctx)
		if err != nil {
			return problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable,
				"не удалось прочитать состояние стенда")
		}
		state = newStandRequest(standState)
		ok = true
		ctx = context.WithValue(ctx, standRequestKey{}, state)
	}
	if ok {
		login := d.login
		if state.actor != "" {
			login = state.actor
		}
		return d.forLogin(login).do(ctx, fn)
	}
	return d.do(ctx, fn)
}

func (d *devLogin) forLogin(login string) *devLogin {
	d.actorsMu.Lock()
	defer d.actorsMu.Unlock()
	if d.actors == nil {
		d.actors = make(map[string]*devLogin)
	}
	if actor := d.actors[login]; actor != nil {
		return actor
	}
	password := d.password
	var ensure func(context.Context) error
	if own, ok := d.actAs.ByLogin[login]; ok && login != d.login {
		password = own
	} else if uid := d.actAs.FixtureLogins[login]; login != d.login && d.actAs.Fixture != "" && uid != "" {
		password = d.actAs.Fixture
		ensure = func(ctx context.Context) error {
			return d.do(ctx, func(ctx context.Context, _ ngp.Session) error {
				return d.conn.SetPasswords(ctx, []ngp.PasswordAssignment{{UserID: uid, Password: password}})
			})
		}
	} else if login != d.login && d.actAs.Default != "" {
		password = d.actAs.Default
	}
	actor := &devLogin{conn: d.conn, login: login, password: password, now: d.now, sem: make(chan struct{}, 1), ensurePassword: ensure}
	d.actors[login] = actor
	return actor
}

func (d *devLogin) do(ctx context.Context, fn func(context.Context, ngp.Session) error) error {
	s, err := d.session(ctx)
	if err != nil {
		return err
	}
	err = fn(ngp.WithToken(ctx, s.Token), s)
	if !ngp.IsUnauthenticated(err) {
		return err
	}
	d.drop(s.Token)
	s, err = d.session(ctx)
	if err != nil {
		return err
	}
	return fn(ngp.WithToken(ctx, s.Token), s)
}

// session возвращает токен из кэша, продлевает его перед сроком или входит заново.
// Вход и продление одни на всех: очередь — канал sem, ожидание ограничено контекстом клиента.
func (d *devLogin) session(ctx context.Context) (ngp.Session, error) {
	if s, ok := d.valid(); ok {
		return s, nil
	}
	seen := d.failures.Load()
	select {
	case d.sem <- struct{}{}:
		defer func() { <-d.sem }()
	case <-ctx.Done():
		return ngp.Session{}, ngp.ToProblem(ctx.Err())
	}
	// Токен, выданный соседом, пока мы ждали, важнее чужой неудачи.
	if s, ok := d.valid(); ok {
		return s, nil
	}
	d.mu.Lock()
	if d.failures.Load() != seen {
		err := d.lastErr
		d.mu.Unlock()
		return ngp.Session{}, err
	}
	cached := d.cached
	d.mu.Unlock()

	login := cached == nil
	var s ngp.Session
	var err error
	if cached != nil {
		now := d.now()
		s, err = d.conn.Renew(ctx, *cached, now)
		if err != nil && !errors.Is(err, ngp.ErrLoginRequired) && ctx.Err() == nil &&
			now.Before(cached.ExpiresAt) && ngp.ToProblem(err).Status >= 500 {
			slog.Default().Warn("продление не удалось, используется текущий токен до " + cached.ExpiresAt.Format(time.RFC3339))
			d.mu.Lock()
			d.renewAfter = now.Add(renewRetryDelay)
			d.mu.Unlock()
			return *cached, nil
		}
	}
	if login || errors.Is(err, ngp.ErrLoginRequired) {
		login = true
		s, err = d.conn.Authenticate(ctx, d.login, d.password)
		// С-Н5 доводки 0.11.1: пользователь набора без пароля (В-140) или с паролем, который сменил тест,
		// получает пароль набора, и вход повторяется один раз.
		if err != nil && d.ensurePassword != nil && ctx.Err() == nil {
			if ensureErr := d.ensurePassword(ctx); ensureErr != nil {
				slog.Default().Warn("пароль набора пользователю actAs не задан", "login", d.login, "error", ensureErr)
			} else {
				s, err = d.conn.Authenticate(ctx, d.login, d.password)
			}
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if err != nil {
		// После входа паролем и после 403 на продлении старый токен больше не используем.
		// Временные сбои NGP со статусом >= 500 при живом токене обработаны выше.
		if login || ngp.ToProblem(err).Status == 403 {
			d.cached = nil
		}
		// Отмена или срок самого клиента — не отказ NGP: ждавшие войдут сами.
		if ctx.Err() == nil {
			d.lastErr = err
			d.failures.Add(1)
		}
		return ngp.Session{}, err
	}
	d.remember(s)
	return s, nil
}

// remember кэширует сеанс (под mu). Обычно токен годен до ExpiresAt минус запас.
// Если срок короче запаса — до ExpiresAt; если срок неизвестен или не в будущем
// (expires_in 0, нераспознанный expires_at, расхождение часов) — до первого
// UNAUTHENTICATED. Иначе бакенд входил бы заново на каждый запрос.
func (d *devLogin) remember(s ngp.Session) {
	d.cached = &s
	d.renewAfter = time.Time{}
	now := d.now()
	switch {
	case s.ExpiresAt.Sub(now) >= reloginMargin:
		d.validUntil = s.ExpiresAt.Add(-reloginMargin)
	case s.ExpiresAt.After(now):
		d.validUntil = s.ExpiresAt
	default:
		d.validUntil = time.Time{}
	}
}

func (d *devLogin) valid() (ngp.Session, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cached == nil {
		return ngp.Session{}, false
	}
	now := d.now()
	if d.validUntil.IsZero() || now.Before(d.validUntil) ||
		(now.Before(d.renewAfter) && now.Before(d.cached.ExpiresAt)) {
		return *d.cached, true
	}
	return ngp.Session{}, false
}

// drop сбрасывает кэш, если в нём ещё тот токен, который отклонил NGP.
func (d *devLogin) drop(token string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cached != nil && d.cached.Token == token {
		d.cached = nil
	}
}

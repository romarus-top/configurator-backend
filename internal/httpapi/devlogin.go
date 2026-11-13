package httpapi

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/romarus-top/configurator-backend/internal/ngp"
)

// Sessions даёт обработчикам сеанс NGP. Это единственное место, где архитектура знает
// о способе входа: разработческая заглушка З-1 (NewDevLogin) потом заменяется реальным
// входом по ADR-003 на месте реализации этого интерфейса.
type Sessions interface {
	// Do вызывает fn с контекстом, несущим токен NGP. Если NGP отклонил токен
	// (UNAUTHENTICATED), реализация входит заново и вызывает fn ещё один раз.
	Do(ctx context.Context, fn func(ctx context.Context, s ngp.Session) error) error
}

// reloginMargin — за сколько до ExpiresAt токен считается истёкшим.
// Если срок токена короче запаса, запас не применяется (см. remember).
const reloginMargin = 30 * time.Second

// NewDevLogin — заглушка З-1 (docs/dev-notes/заглушки.md): запросы выполняются от имени
// одной учётки NGP из окружения. Токен лежит в памяти; пароль нигде не пишется в журнал
// и не попадает в ошибки. Включается только явно (CONFIGURATOR_DEV_LOGIN=1).
func NewDevLogin(conn *ngp.Conn, login, password string, now func() time.Time) Sessions {
	return &devLogin{conn: conn, login: login, password: password, now: now, sem: make(chan struct{}, 1)}
}

type devLogin struct {
	conn     *ngp.Conn
	login    string
	password string
	now      func() time.Time

	sem    chan struct{} // один вход на все параллельные запросы
	mu     sync.Mutex    // защищает cached, validUntil и lastErr
	cached *ngp.Session
	// validUntil — до какого момента cached годен; нулевое время — до первого
	// UNAUTHENTICATED (срок неизвестен или уже прошёл по часам бакенда).
	validUntil time.Time

	// Неудачный вход, закончившийся, пока запрос ждал мьютекс, отдаётся ждавшим как есть:
	// иначе при молчащем NGP N параллельных запросов выстроились бы в очередь по 3 с.
	failures atomic.Int64
	lastErr  error // под mu
}

func (d *devLogin) Do(ctx context.Context, fn func(context.Context, ngp.Session) error) error {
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

// session возвращает токен из кэша или входит заново, если токена нет или он скоро истечёт.
// Вход один на всех: очередь на него — канал sem, и ожидание ограничено контекстом клиента.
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
	d.mu.Unlock()
	s, err := d.conn.Authenticate(ctx, d.login, d.password)
	d.mu.Lock()
	defer d.mu.Unlock()
	if err != nil {
		d.cached = nil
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
	if d.cached != nil && (d.validUntil.IsZero() || d.now().Before(d.validUntil)) {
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

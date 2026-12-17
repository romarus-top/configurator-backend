// Пакет httpapi содержит HTTP-обработчик бакенда конфигуратора.
package httpapi

import (
	"context"
	"net/http"
	"net/netip"

	"configurator-backend/internal/access"
	"configurator-backend/internal/archfetch"
	"configurator-backend/internal/archview"
	"configurator-backend/internal/caps"
	"configurator-backend/internal/discovery"
	"configurator-backend/internal/exports"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/ptz"
	"configurator-backend/internal/rules"
	"configurator-backend/internal/schedules"
	"configurator-backend/internal/sse"
)

// Deps — зависимости обработчика. Следующие задачи добавляют сюда поля.
type Deps struct {
	// Caps — таблица операций контракта.
	Caps *caps.Table
	// AllowNullOrigin — отражать Origin: null (CONFIGURATOR_TEST_SUPPORT=1).
	AllowNullOrigin bool
	// LocalOriginsOnly — отражать только loopback-источники (CONFIGURATOR_DEV_LOGIN=1).
	LocalOriginsOnly bool
	// LoopbackHostOnly — пропускать только запросы с loopback-хостом в заголовке Host
	// (защита от DNS rebinding); включается при CONFIGURATOR_DEV_LOGIN=1 или
	// CONFIGURATOR_TEST_SUPPORT=1.
	LoopbackHostOnly bool
	// TrustedProxies — сети доверенных обратных прокси (CONFIGURATOR_TRUSTED_PROXIES): только
	// от них берётся адрес клиента из X-Forwarded-For / X-Real-IP; иначе — адрес сокета.
	TrustedProxies []netip.Prefix
	// Sessions — источник сеанса NGP. nil — входа нет: продуктовые операции отвечают 401.
	Sessions Sessions
	// Conn — соединение с NGP для обработчиков, которым нужны вызовы вне Sessions.
	Conn *ngp.Conn
	// IndexSource — кэшированный источник индекса дерева и объектов.
	IndexSource IndexSource
	// Tests — служебные операции /test/*; выключены, пока Enabled == false.
	Tests TestSupport
	// Stream — настройки потока GET /stream при создании Hub по умолчанию.
	Stream sse.Options
	// Hub — общий реестр потоков; nil — создать из Stream и Sessions.
	Hub *sse.Hub
	// Kinds — каталог описаний видов; nil — встроенный kinds.Default().
	Kinds *kinds.Catalog
	// Writer — запись камер PATCH /units/{uid} (план 1.1, W1); nil — 503.
	Writer *UnitWriter
	// Operations — групповые операции 1.2–1.3; nil — 503.
	Operations *OperationService
	// PTZ — аренда движения; nil — 503.
	PTZ *ptz.Service
	// ArchiveView — шкала, календарь и отметки; nil — 503.
	ArchiveView *archview.Service
	// ArchiveFetch — дозапись и общая квота; nil — 503.
	ArchiveFetch *archfetch.Service
	// Exports — задания выгрузки и их файлы; nil — 503.
	Exports *exports.Service
	// Discovery — общий поиск устройств домена; nil — 503.
	Discovery *discovery.Service
	// Access — модель прав и пользователей; nil — 503.
	Access *access.Service
	// Rules — правила автоматизации как макросы NGP; nil — 503.
	Rules *rules.Service
	// Schedules — расписания и режимы объекта в SharedKV; nil — 503.
	Schedules *schedules.Service
	// System — сеанс системной учётной записи бакенда. Модель прав строится по индексу этого сеанса,
	// а не по индексу, суженному видимостью вызывающего; nil — индекс сеанса запроса (тесты).
	System Sessions
}

// New собирает корневой обработчик. /health — не операция контракта,
// поэтому маршрутизацию по operationId он не проходит.
func New(d Deps) http.Handler {
	if d.Hub == nil {
		d.Hub = NewHub(d.Stream, d.Sessions)
	}
	h := withCORS(d.AllowNullOrigin, d.LocalOriginsOnly, withApplyWaitBudget(withLastQueryValues(newRouter(d.Caps, d.Conn, d.Sessions, d.Tests, d.Hub, d.IndexSource, d.Kinds, d.Writer, d.Operations, d.PTZ, d.ArchiveView, d.ArchiveFetch, d.Exports, d.Discovery, d.Access, d.Rules, d.Schedules, d.System))))
	if d.LoopbackHostOnly {
		h = withLoopbackHost(h)
	}
	return withClientOrigin(d.TrustedProxies, h)
}

// NewHub создаёт реестр потоков, где поток принадлежит пользователю сеанса NGP. Нужен снаружи
// New, когда тот же Hub получает разницу живого индекса (B4).
func NewHub(stream sse.Options, sessions Sessions) *sse.Hub {
	return NewVisibleHub(stream, sessions, nil)
}

// NewVisibleHub — как NewHub, и каждый поток получает только объекты, видимые его пользователю
// (план «Большой домен», 3.5). visibility == nil — видно всё.
func NewVisibleHub(stream sse.Options, sessions Sessions, visibility Visibility) *sse.Hub {
	o := sse.HubOptions{Options: stream, UserOf: streamUser(sessions)}
	if visibility != nil {
		o.VisibleOf = streamVisible(sessions, visibility)
	}
	return sse.NewHub(o)
}

// StreamVisibility — фильтр видимости с отдельным предикатом для долгоживущего потока SSE
// (ФВ-6). Пустая область For годится одному запросу индекса, но поток, открытый с ней, не
// заметил бы отзыва неограниченного права; предикат Stream читает текущее состояние набора
// на каждом вызове. *visibility.Store подходит.
type StreamVisibility interface {
	Stream(ctx context.Context, session ngp.Session) (func(uid string) bool, error)
}

func streamVisible(sessions Sessions, visibility Visibility) func(*http.Request) (func(string) bool, error) {
	return func(r *http.Request) (func(string) bool, error) {
		var visible func(string) bool
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			if stream, ok := visibility.(StreamVisibility); ok {
				var err error
				visible, err = stream.Stream(ctx, session)
				return err
			}
			scope, err := visibility.For(ctx, session)
			// Поток несёт только uid изменённых объектов, без writable: ReadOnly ему не нужен.
			visible = scope.Visible
			return err
		})
		if err != nil {
			return nil, ngp.ToProblem(err)
		}
		return visible, nil
	}
}

func streamUser(sessions Sessions) func(*http.Request) (string, error) {
	return func(r *http.Request) (string, error) {
		var user string
		err := sessions.Do(r.Context(), func(_ context.Context, session ngp.Session) error {
			user = session.UserID
			return nil
		})
		if err != nil {
			return "", ngp.ToProblem(err)
		}
		return user, nil
	}
}

// health отвечает на проверку живости процесса. Зависимости не опрашивает.
func health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

// withLastQueryValues оставляет у повторного параметра запроса последнее значение, как эталон
// consolem разбирает строку запроса для всех операций (../consolem/api/server.js:6787-6790).
// Иначе q.Get берёт первое: харнес consolem дописывает &cursor= к пути с cursor
// (../consolem/tests/harness.js:135-136), и обход страниц не кончается.
func withLastQueryValues(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		repeated := false
		for key, values := range q {
			if len(values) > 1 {
				q[key] = values[len(values)-1:]
				repeated = true
			}
		}
		if repeated {
			u := *r.URL
			u.RawQuery = q.Encode()
			r = r.Clone(r.Context())
			r.URL = &u
		}
		next.ServeHTTP(w, r)
	})
}

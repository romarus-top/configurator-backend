package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"configurator-backend/internal/access"
	"configurator-backend/internal/archfetch"
	"configurator-backend/internal/archview"
	"configurator-backend/internal/caps"
	"configurator-backend/internal/discovery"
	"configurator-backend/internal/exports"
	"configurator-backend/internal/journal"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/ptz"
	"configurator-backend/internal/rules"
	"configurator-backend/internal/schedules"
	"configurator-backend/internal/sse"
)

// handlers — карта operationId → обработчик. Задачи 6, 10, 11, 12 и 13
// дополняли её своими операциями.
func handlers(conn *ngp.Conn, sessions Sessions, tests TestSupport, hub *sse.Hub, source IndexSource, catalog *kinds.Catalog, writer *UnitWriter, operations *OperationService, ptzService *ptz.Service, archiveView *archview.Service, archiveFetch *archfetch.Service, exportService *exports.Service, discoveryService *discovery.Service, accessService *access.Service, rulesService *rules.Service, scheduleService *schedules.Service, system Sessions) map[string]http.Handler {
	source = indexSourceOrUnavailable(source)
	if catalog == nil {
		catalog = kinds.Default()
	}
	h := map[string]http.Handler{
		"getReference":    getReference(accessService, syncRuleCatalog(rulesService)),
		"stream":          warmOnStream(hub.Handler(), source, sessions),
		"putStreamWatch":  hub.WatchHandler(),
		"getTreeChildren": getTreeChildren(source, sessions),
		"getTreePaths":    getTreePaths(source, sessions),
		"listUnits":       listUnits(source, sessions, writer),
		"getUnit":         getUnit(source, sessions, writer, hub),
		"listKinds":       listKinds(catalog, sessions),
		"getKind":         getKind(catalog, sessions),
		"getUnitSchema":   getUnitSchema(source, sessions, catalog, writer),
		"patchUnit":       patchUnit(source, sessions, catalog, writer, hub, operations),
	}
	h["getMe"] = getMe(conn, sessions, source)
	for id, handler := range operationHandlers(operations, sessions) {
		h[id] = handler
	}
	for id, handler := range unitsWriteHandlers(operations, sessions) {
		h[id] = handler
	}
	for id, handler := range ptzHandlers(ptzService, sessions, source, writer, hub) {
		h[id] = handler
	}
	for id, handler := range archiveHandlers(archiveView, archiveFetch, conn, sessions, source) {
		h[id] = handler
	}
	for id, handler := range exportHandlers(exportService, sessions, source) {
		h[id] = handler
	}
	for id, handler := range discoveryHandlers(discoveryService, sessions, source) {
		h[id] = handler
	}
	for id, handler := range accessHandlers(accessService, sessions, system, source) {
		h[id] = handler
	}
	for id, handler := range schedulesHandlers(scheduleService, sessions) {
		h[id] = handler
	}
	for id, handler := range rulesHandlers(rulesService, sessions, system, source) {
		h[id] = handler
	}
	h["listUnitPosRaw"] = listUnitPosRaw(conn, sessions, source)
	h["listLicenses"] = listLicenses(conn, sessions, source)
	h["listJournal"] = listJournal(journal.Reader{Events: conn, Index: source}, conn, sessions)
	h["listJournalKinds"] = listJournalKinds(catalog, conn, sessions)
	h["exportJournal"] = exportJournal(journal.Reader{Events: conn, Index: source}, conn, conn, sessions, catalog,
		func(ctx context.Context) (*time.Location, error) { return archiveLocation(ctx, conn) }, time.Now)
	for id, th := range testHandlers(tests, sessions, source) {
		h[id] = th
	}
	return h
}

// warmOnStream прогревает индекс пользователя при открытии потока: прогрев включает живой индекс
// (подписку на события NGP) текущего поколения стенда. Без него экземпляр, к которому после
// /test/reset пришёл только поток, узнаёт о новом поколении опросом раз в 500 мс и строит индекс
// уже после чужой правки — правка не попадает в разницу и в поток (приёмка 1.1, К-1).
// Прогрев идёт в фоне: hello потока не ждёт сборки индекса.
func warmOnStream(stream http.Handler, source IndexSource, sessions Sessions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && sessions != nil {
			ctx := context.WithoutCancel(r.Context())
			go func() {
				if err := WarmIndex(ctx, source, sessions); err != nil {
					slog.Debug("прогрев индекса при открытии потока не удался", "error", err)
				}
			}()
		}
		stream.ServeHTTP(w, r)
	})
}

// router разбирает запрос в порядке из ../consolem/api/BACKEND.md:488
// (образец — ../consolem/api/server.js:6787-6797). Тело не читается.
type router struct {
	caps     *caps.Table
	handlers map[string]http.Handler
	declared map[string]bool
	sessions Sessions
	ready    http.Handler
	// testSupport — служебные операции включены: операция без обработчика отсутствует, а не выключена.
	testSupport bool
}

func newRouter(t *caps.Table, conn *ngp.Conn, sessions Sessions, tests TestSupport, hub *sse.Hub, source IndexSource, catalog *kinds.Catalog, writer *UnitWriter, operations *OperationService, ptzService *ptz.Service, archiveView *archview.Service, archiveFetch *archfetch.Service, exportService *exports.Service, discoveryService *discovery.Service, accessService *access.Service, rulesService *rules.Service, scheduleService *schedules.Service, system Sessions) *router {
	r := &router{caps: t, handlers: handlers(conn, sessions, tests, hub, source, catalog, writer, operations, ptzService, archiveView, archiveFetch, exportService, discoveryService, accessService, rulesService, scheduleService, system), declared: map[string]bool{}, sessions: sessions, ready: ready(source), testSupport: tests.Enabled}
	for _, id := range caps.Declared {
		r.declared[id] = true
	}
	if err := checkDeclared(r.handlers); err != nil {
		panic(err)
	}
	return r
}

// checkDeclared проверяет, что у каждой объявленной операции есть обработчик.
func checkDeclared(h map[string]http.Handler) error {
	for _, id := range caps.Declared {
		if h[id] == nil {
			return fmt.Errorf("httpapi: нет обработчика для объявленной операции %q", id)
		}
	}
	return nil
}

func (rt *router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.EscapedPath()
	if path == "/health" || path == "/ready" {
		if r.Method != http.MethodGet {
			problem.Write(w, noRoute(r.Method, path))
			return
		}
		if path == "/health" {
			health(w, r)
		} else {
			rt.ready.ServeHTTP(w, r)
		}
		return
	}
	if _, _, content := exportContentPath(path); content {
		if rt.sessions == nil {
			problem.Write(w, problem.New(http.StatusUnauthorized, problem.CodeUnauthorized, "нужен вход"))
			return
		}
		rt.handlers["exportDownload"].ServeHTTP(w, r)
		return
	}
	op, params, ok := rt.caps.Match(r.Method, path)
	if !ok {
		problem.Write(w, noRoute(r.Method, path))
		return
	}
	for name, value := range params {
		if strings.Contains(strings.ToLower(value), "%2f") {
			problem.Write(w, noRoute(r.Method, path))
			return
		}
		r.SetPathValue(name, value)
	}
	h := rt.handlers[op.ID]
	if op.TestSupport {
		if h == nil && rt.testSupport {
			problem.Write(w, noRoute(r.Method, path))
			return
		}
		if h == nil {
			problem.Write(w, problem.New(http.StatusNotFound, problem.CodeTestSupportOff,
				"Служебные операции тестового стенда выключены"))
			return
		}
		h.ServeHTTP(w, r)
		return
	}
	if !rt.declared[op.ID] {
		problem.Write(w, noRoute(r.Method, path))
		return
	}
	if rt.sessions == nil {
		// Входа нет: заглушка З-1 выключена, реального входа ещё нет.
		problem.Write(w, problem.New(http.StatusUnauthorized, problem.CodeUnauthorized,
			"нужен вход: разработческий вход З-1 выключен"))
		return
	}
	standFlagsRead(w, r, op.ID, h)
}

func noRoute(method, path string) *problem.Problem {
	return problem.New(http.StatusNotFound, problem.CodeNoRoute,
		method+" "+path+": такой операции нет")
}

// syncRuleCatalog — сверка справочника правил с SharedKV для GET /reference; без службы правил — nil.
func syncRuleCatalog(service *rules.Service) func(context.Context) error {
	if service == nil {
		return nil
	}
	return service.SyncCatalog
}

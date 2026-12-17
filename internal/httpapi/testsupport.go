package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/standreset"
)

// Resetter сбрасывает данные стенда на набор.
type Resetter interface {
	Reset(ctx context.Context, fixture string, patch json.RawMessage, actAs string) error
}

// Signaler меняет связь устройства в поддельном NGP; standreset.HTTP подходит.
type Signaler interface {
	Signal(ctx context.Context, deviceID string, online bool) error
}

// Loser удаляет объект в поддельном NGP мимо бакенда (device.lost, К2); standreset.HTTP подходит.
type Loser interface {
	Lost(ctx context.Context, deviceID string) error
}

// RawPoster подкладывает строку кассы в журнал поддельного NGP; standreset.HTTP подходит.
type RawPoster interface {
	PosRaw(ctx context.Context, source string, at time.Time, text string, clear bool) error
}

// ExportFixtureImporter подкладывает готовые выгрузки из fixturePatch.exports.
type ExportFixtureImporter interface {
	ImportFixture(context.Context, []byte) error
}

// StandFlags пишет флаги стенда, общие для всех экземпляров бакенда (Т10): прогрев и частичный
// ответ. standreset.HTTP и *standreset.KV подходят; читает их StandStateReader.
type StandFlags interface {
	Warmup(ctx context.Context, until time.Time) error
	Partial(ctx context.Context, unavailable json.RawMessage) error
	// ActAs меняет пользователя сессии стенда без сброса данных (testActAs, Т13);
	// неизвестный логин — standreset.ErrUnknownLogin.
	ActAs(ctx context.Context, login string) error
}

// TestSupport — служебные операции /test/* (CONFIGURATOR_TEST_SUPPORT=1).
type TestSupport struct {
	Enabled  bool
	Resetter Resetter
	// Events — управление событиями поддельного NGP для /test/events; nil — 404 NO_ROUTE.
	Events Signaler
	// AfterReset вызывается после удачного /test/reset до ответа: экземпляр сразу видит новое
	// поколение и шлёт test.reset (StandWatch.Check).
	AfterReset func(context.Context)
	// Elsewhere помечает открытые потоки экземпляра ушедшими (sse.Hub.MarkElsewhere).
	Elsewhere func()
	// Exports импортирует готовые выгрузки стенда после сброса.
	Exports ExportFixtureImporter
	// Rules приводит правила к набору после сброса (план 3.3, раздел 3.7): макросы и записи SharedKV.
	// nil — правила не засеваются.
	Rules RulesResetter
	// Schedules загружает расписания SharedKV после сброса подделки.
	Schedules standreset.ScheduleResetter
	// Flags — прогрев, частичный ответ и пользователь сессии стенда (testWarmup, testPartial,
	// testActAs); nil — 404 NO_ROUTE.
	Flags StandFlags
	// Now — часы для ответа testReset; по умолчанию time.Now.
	Now func() time.Time
}

// RulesResetter приводит правила стенда к набору; *standreset.Rules подходит.
type RulesResetter interface {
	Reset(ctx context.Context) error
}

// Перечень fixture схемы TestResetRequest.
var resetFixtures = map[string]bool{"demo": true, "one-domain": true, "large": true, "xl": true}

// linkAwait — сколько /test/events ждёт, пока событие дойдёт до индекса своего экземпляра.
const linkAwait = 2 * time.Second

// testHandlers — обработчики служебных операций, которые умеет стенд. Образец —
// ../consolem/api/server.js:6795 и ../consolem/api/BACKEND.md:540-550. Операции без обработчика
// (testClock, testPutKind, а без Events и Flags — и их операции) роутер отвечает 404 NO_ROUTE:
// по этому коду обвязка consolem пропускает тест (../consolem/tests/harness.js:83-95).
// sessions и source нужны /test/events: ответ уходит, когда связь видна в индексе экземпляра.
func testHandlers(t TestSupport, sessions Sessions, source IndexSource) map[string]http.Handler {
	if !t.Enabled {
		return nil
	}
	h := map[string]http.Handler{
		"testReset": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.reset(w, r, sessions) }),
		// Уже открытые потоки уходят «на другой экземпляр»: их PUT watch — 404 (план 0.3, раздел 3.5).
		"testStreamElsewhere": http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if t.Elsewhere != nil {
				t.Elsewhere()
			}
			w.WriteHeader(http.StatusNoContent)
		}),
	}
	if t.Events != nil {
		h["testEvent"] = t.event(linkSeen(sessions, source), objectGone(sessions, source), sessions, source)
	}
	if t.Flags != nil {
		h["testWarmup"] = http.HandlerFunc(t.warmup)
		h["testPartial"] = http.HandlerFunc(t.partial)
		h["testActAs"] = http.HandlerFunc(t.actAs)
	}
	return h
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// event — POST /test/events (план 0.3, раздел 3.7). device.signal уходит в управление поддельного NGP:
// тот меняет связь камеры и шлёт ObjectActivatedEvent всем подписчикам, и запись меняет живой индекс
// каждого экземпляра. deviceId поддельного NGP — uid набора, он же внешний uid (ADR-017), поэтому
// передаётся как есть. fault тела не применяется, device.fault — 422: причину NGP новому подписчику
// не повторяет (В-26 «б»). device.lost удаляет объект в поддельном NGP мимо бакенда; ответ ждёт, пока
// объект уйдёт из индекса своего экземпляра, а с ним — из recordDetectorIds камер (К2). pos.raw переводит внешний uid источника в его точку NGP и пишет
// строку через управление поддельным NGP (В-98). Остальные типы стенд не умеет.
// Образец — ../consolem/api/server.js:6286-6310.
// Эталон меняет запись до ответа (../consolem/api/server.js:6290-6309), и тест читает её сразу.
// Здесь запись меняет событие подписки, поэтому ответ ждёт его в индексе своего экземпляра
// не дольше linkAwait. Другой экземпляр получает то же событие одновременно, но не ждётся.
func (t TestSupport) event(seen func(ctx context.Context, uid, link string) bool, gone func(ctx context.Context, uid string) bool, sessions Sessions, source IndexSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Type     string `json:"type"`
			DeviceID string `json:"deviceId"`
			Online   any    `json:"online"`
			At       string `json:"at"`
			Text     string `json:"text"`
			Clear    bool   `json:"clear"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			problem.Write(w, invalid("", "тело не подходит под TestEventRequest: "+err.Error()))
			return
		}
		if req.Type == "pos.raw" {
			t.posRaw(w, r, req.DeviceID, req.At, req.Text, req.Clear, sessions, source)
			return
		}
		if req.Type == "device.lost" {
			t.lost(w, r, req.DeviceID, gone)
			return
		}
		if req.Type != "device.signal" {
			problem.Write(w, invalid("type", "стенд поддельного NGP умеет только device.signal, device.lost и pos.raw"))
			return
		}
		if !uuidPattern.MatchString(req.DeviceID) {
			problem.Write(w, invalid("deviceId", "нужен uuid устройства"))
			return
		}
		online, ok := req.Online.(bool)
		if !ok {
			problem.Write(w, invalid("online", "Нужно online"))
			return
		}
		if err := t.Events.Signal(r.Context(), req.DeviceID, online); err != nil {
			if errors.Is(err, standreset.ErrUnknownDevice) {
				problem.Write(w, problem.New(http.StatusNotFound, problem.CodeNotFound, "Устройство не найдено"))
				return
			}
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "событие стенда не передано"))
			return
		}
		link := "offline"
		if online {
			link = "online"
		}
		deadline := time.Now().Add(linkAwait)
		for seen != nil && !seen(r.Context(), req.DeviceID, link) && time.Now().Before(deadline) {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"applied":true}` + "\n"))
	})
}

// lost — device.lost (К2). Эталон удаляет объект и чистит камеры до ответа
// (../consolem/api/server.js:6611-6613, :1388-1390); здесь это делает событие подписки, и ответ его ждёт.
func (t TestSupport) lost(w http.ResponseWriter, r *http.Request, uid string, gone func(ctx context.Context, uid string) bool) {
	if !uuidPattern.MatchString(uid) {
		problem.Write(w, invalid("deviceId", "нужен uuid устройства"))
		return
	}
	loser, ok := t.Events.(Loser)
	if !ok {
		problem.Write(w, problem.New(http.StatusNotFound, problem.CodeNotFound, "стенд не умеет удалять устройства"))
		return
	}
	if err := loser.Lost(r.Context(), uid); err != nil {
		if errors.Is(err, standreset.ErrUnknownDevice) {
			problem.Write(w, problem.New(http.StatusNotFound, problem.CodeNotFound, "Устройство не найдено"))
			return
		}
		problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "событие стенда не передано"))
		return
	}
	deadline := time.Now().Add(linkAwait)
	for gone != nil && !gone(r.Context(), uid) && time.Now().Before(deadline) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(20 * time.Millisecond):
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"applied":true}` + "\n"))
}

func (t TestSupport) posRaw(w http.ResponseWriter, r *http.Request, uid, at, text string, clear bool, sessions Sessions, source IndexSource) {
	if !uuidPattern.MatchString(uid) {
		problem.Write(w, invalid("deviceId", "нужен uuid источника событий"))
		return
	}
	if !clear && text == "" {
		problem.Write(w, invalid("text", "строка кассы не должна быть пустой"))
		return
	}
	var occurred time.Time
	if at != "" {
		parsed, err := time.Parse(time.RFC3339, at)
		if err != nil {
			problem.Write(w, invalid("at", "at должен быть датой и временем"))
			return
		}
		occurred = parsed
	}
	poster, ok := t.Events.(RawPoster)
	if !ok || sessions == nil || source == nil {
		problem.Write(w, problem.New(http.StatusNotFound, problem.CodeNotFound, "стенд не умеет строки кассы"))
		return
	}
	var ngpSource string
	err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
		idx, err := source.Index(ctx, session)
		if err != nil {
			return err
		}
		entry, err := idx.Get(uid)
		if err != nil {
			return problem.New(http.StatusNotFound, problem.CodeNotFound, "источник событий не найден")
		}
		if entry.Kind != "eventsrc" {
			return notSupported("/kind", "объект не является источником событий")
		}
		ngpSource = entry.NGPUID
		return nil
	})
	if err == nil {
		err = poster.PosRaw(r.Context(), ngpSource, occurred, text, clear)
	}
	if err != nil {
		var p *problem.Problem
		switch {
		case errors.As(err, &p):
			problem.Write(w, p)
		case errors.Is(err, standreset.ErrUnknownDevice):
			problem.Write(w, problem.New(http.StatusNotFound, problem.CodeNotFound, "источник событий не найден"))
		default:
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "строка кассы не передана"))
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"applied":true}` + "\n"))
}

func invalid(field, msg string) *problem.Problem {
	p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, msg)
	p.Field = field
	return p
}

func (t TestSupport) reset(w http.ResponseWriter, r *http.Request, sessions Sessions) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		problem.Write(w, invalid("", "тело запроса не прочитано"))
		return
	}
	var req struct {
		Fixture      *string         `json:"fixture"`
		FixturePatch json.RawMessage `json:"fixturePatch"`
		FreezeClock  *bool           `json:"freezeClock"`
		ActAs        *string         `json:"actAs"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		field := ""
		var ute *json.UnmarshalTypeError
		if errors.As(err, &ute) {
			field = ute.Field
		}
		problem.Write(w, invalid(field, "тело не подходит под TestResetRequest: "+err.Error()))
		return
	}
	// После объекта допустимы только пробельные символы.
	if _, err := dec.Token(); err != io.EOF {
		problem.Write(w, invalid("", "тело не подходит под TestResetRequest: после JSON-объекта лишние данные"))
		return
	}
	if req.Fixture == nil || !resetFixtures[*req.Fixture] {
		problem.Write(w, invalid("fixture", "fixture вне перечня: demo, one-domain, large, xl"))
		return
	}
	if field := patchRoleWithoutObjectAccess(req.FixturePatch); field != "" {
		problem.Write(w, invalid(field, "роль fixturePatch.access.roles без objectAccess: это роль ответа GET /access, а не набора"))
		return
	}
	if *req.Fixture != "one-domain" || t.Resetter == nil {
		problem.Write(w, problem.New(http.StatusNotFound, problem.CodeNotFound, "стенд не умеет набор "+*req.Fixture))
		return
	}
	// Стенд на настоящих часах: ../consolem/api/BACKEND.md:559.
	if req.FreezeClock == nil || *req.FreezeClock {
		problem.Write(w, invalid("freezeClock", "стенд не умеет останавливать часы: нужен freezeClock: false"))
		return
	}
	actAs := ""
	if req.ActAs != nil {
		actAs = *req.ActAs
	}
	if err := t.Resetter.Reset(r.Context(), *req.Fixture, req.FixturePatch, actAs); err != nil {
		switch {
		case errors.Is(err, standreset.ErrBadPatch):
			problem.Write(w, invalid("fixturePatch", "fixturePatch отклонён стендом"))
		case errors.Is(err, standreset.ErrUnknownFixture):
			problem.Write(w, problem.New(http.StatusNotFound, problem.CodeNotFound, "стенд не знает набор или логин"))
		default:
			// Без записи причины 503 сброса на стенде не разобрать (повтор С-ЧТЕН, волна С2).
			slog.Warn("сброс стенда не удался", "error", err)
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "сброс стенда не удался"))
		}
		return
	}
	if t.Schedules != nil {
		if err := t.Schedules.ResetPatch(r.Context(), req.FixturePatch); err != nil {
			if errors.Is(err, standreset.ErrBadPatch) {
				problem.Write(w, invalid("fixturePatch", "расписания и режимы fixturePatch отклонены"))
				return
			}
			slog.Warn("сброс расписаний и режимов не удался", "error", err)
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "расписания и режимы стенда не загружены"))
			return
		}
	}
	if catalog, ok := t.Rules.(interface {
		ResetCatalog(context.Context, json.RawMessage) error
	}); ok {
		if err := catalog.ResetCatalog(r.Context(), req.FixturePatch); err != nil {
			slog.Warn("справочник правил стенда не записан", "error", err)
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "справочник правил стенда не записан"))
			return
		}
	}
	if t.Rules != nil {
		var err error
		if patched, ok := t.Rules.(interface {
			ResetPatch(context.Context, json.RawMessage) error
		}); ok {
			err = patched.ResetPatch(r.Context(), req.FixturePatch)
		} else {
			err = t.Rules.Reset(r.Context())
		}
		if err != nil {
			slog.Warn("сброс правил не удался", "error", err)
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "правила стенда не загружены"))
			return
		}
	}
	if t.Exports != nil {
		err := sessions.Do(r.Context(), func(ctx context.Context, _ ngp.Session) error {
			return t.Exports.ImportFixture(ctx, req.FixturePatch)
		})
		if err != nil {
			// Причина в журнале: разовый 503 сброса без записи (приёмка ФВ-1, П1 и П3).
			slog.Warn("выгрузки стенда не загружены", "error", err)
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "выгрузки стенда не загружены"))
			return
		}
	}
	if t.AfterReset != nil {
		t.AfterReset(r.Context())
	}
	now := time.Now
	if t.Now != nil {
		now = t.Now
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"fixture": *req.Fixture,
		"now":     now().UTC().Format(time.RFC3339),
		"frozen":  false,
	})
}

// objectGone проверяет, что объекта нет в индексе пользователя запроса; нет входа или индекса — «нет»:
// ждать нечего.
func objectGone(sessions Sessions, source IndexSource) func(ctx context.Context, uid string) bool {
	if sessions == nil || source == nil {
		return nil
	}
	return func(ctx context.Context, uid string) bool {
		gone := true
		_ = sessions.Do(ctx, func(ctx context.Context, session ngp.Session) error {
			idx, err := source.Index(ctx, session)
			if err != nil {
				return err
			}
			_, err = idx.Get(uid)
			gone = err != nil
			return nil
		})
		return gone
	}
}

// linkSeen проверяет связь объекта в индексе пользователя запроса; нет входа или индекса — «видно»:
// ждать нечего.
func linkSeen(sessions Sessions, source IndexSource) func(ctx context.Context, uid, link string) bool {
	if sessions == nil || source == nil {
		return nil
	}
	return func(ctx context.Context, uid, link string) bool {
		seen := true
		_ = sessions.Do(ctx, func(ctx context.Context, session ngp.Session) error {
			idx, err := source.Index(ctx, session)
			if err != nil {
				return err
			}
			entry, err := idx.Get(uid)
			seen = err != nil || entry.Status.Link == link
			return nil
		})
		return seen
	}
}

// patchRoleWithoutObjectAccess возвращает поле первой роли fixturePatch.access.roles без objectAccess.
// Так выглядит роль ответа GET /access (objectAccessCount вместо objectAccess), а набору нужен полный
// объектный доступ; это ошибка тела запроса, поэтому она проверяется до выбора набора
// (../consolem/tests/api-read.js:255-260). Остальное содержимое патча проверяет стенд.
func patchRoleWithoutObjectAccess(patch json.RawMessage) string {
	var doc struct {
		Access struct {
			Roles []map[string]json.RawMessage `json:"roles"`
		} `json:"access"`
	}
	if len(patch) == 0 || json.Unmarshal(patch, &doc) != nil {
		return ""
	}
	for i, role := range doc.Access.Roles {
		if raw, ok := role["objectAccess"]; !ok || len(raw) == 0 || raw[0] != '{' {
			return fmt.Sprintf("fixturePatch/access/roles/%d/objectAccess", i)
		}
	}
	return ""
}

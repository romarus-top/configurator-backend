// Пакет standreset сбрасывает данные стенда: просит поддельный NGP перезагрузить набор.
package standreset

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

var (
	// ErrUnknownFixture — стенд не умеет такой набор.
	ErrUnknownFixture = errors.New("стенд не знает такой набор")
	// ErrBadPatch — стенд отклонил fixturePatch.
	ErrBadPatch = errors.New("стенд отклонил fixturePatch")
	// ErrUnknownDevice — поддельный NGP не знает устройство события.
	ErrUnknownDevice = errors.New("стенд не знает устройство")
)

// defaultClient — клиент по умолчанию, таймаут 3 с.
var defaultClient = &http.Client{Timeout: 3 * time.Second}

// ScheduleResetter загружает расписания и режимы после сброса поддельного NGP.
type ScheduleResetter interface {
	ResetPatch(context.Context, json.RawMessage) error
}

// HTTP сбрасывает набор через управление поддельного NGP.
type HTTP struct {
	// URL — адрес управления, например http://127.0.0.1:21110.
	URL string
	// Client — по умолчанию клиент с таймаутом 3 с.
	Client *http.Client
}

// Reset вызывает POST <URL>/control/reset.
func (h HTTP) Reset(ctx context.Context, fixture string, patch json.RawMessage, actAs string) error {
	body, err := json.Marshal(struct {
		Fixture      string          `json:"fixture"`
		FixturePatch json.RawMessage `json:"fixturePatch,omitempty"`
		ActAs        string          `json:"actAs,omitempty"`
	}{Fixture: fixture, FixturePatch: patch, ActAs: actAs})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(h.URL, "/")+"/control/reset", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	c := h.Client
	if c == nil {
		c = defaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("управление стендом: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusNotFound:
		return ErrUnknownFixture
	case http.StatusBadRequest:
		return ErrBadPatch
	}
	return fmt.Errorf("управление стендом: статус %d", resp.StatusCode)
}

// Signal просит поддельный NGP сменить связь камеры и разослать событие всем подписчикам:
// POST <URL>/control/events {type: device.signal}. Так событие доходит и до экземпляра,
// на который запрос не пришёл (план 0.3, раздел 3.7).
func (h HTTP) Signal(ctx context.Context, deviceID string, online bool) error {
	return h.postEvent(ctx, struct {
		Type     string `json:"type"`
		DeviceID string `json:"deviceId"`
		Online   bool   `json:"online"`
	}{Type: "device.signal", DeviceID: deviceID, Online: online})
}

// Lost просит поддельный NGP удалить объект deviceId мимо бакенда и разослать события удаления
// всем подписчикам: POST <URL>/control/events {type: device.lost} (К2).
func (h HTTP) Lost(ctx context.Context, deviceID string) error {
	return h.postEvent(ctx, struct {
		Type     string `json:"type"`
		DeviceID string `json:"deviceId"`
	}{Type: "device.lost", DeviceID: deviceID})
}

func (h HTTP) postEvent(ctx context.Context, event any) error {
	body, err := json.Marshal(event)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(h.URL, "/")+"/control/events", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	c := h.Client
	if c == nil {
		c = defaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("управление стендом: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusNotFound:
		return ErrUnknownDevice
	}
	return fmt.Errorf("управление стендом: статус %d", resp.StatusCode)
}

// ExportGrantState — переопределения прав выгрузки из fixturePatch.stand.exportGrant.
type ExportGrantState struct {
	Allowed          *bool   `json:"allowed,omitempty"`
	PasswordRequired *bool   `json:"passwordRequired,omitempty"`
	PrivacyForced    *bool   `json:"privacyForced,omitempty"`
	Refusal          *string `json:"refusal,omitempty"`
}

// State — состояние поддельного NGP и приёмы его стенда.
type State struct {
	Generation uint64
	Actor      string
	Unread     int
	SummaryOff bool
	// Timezone — пояс /me из fixturePatch.timezone на стенде (В-85); пусто — пояс NGP.
	Timezone string
	// HiddenIDs — объекты из fixturePatch.stand.hiddenIds на стенде (В-81, К-36): бакенд не показывает
	// их в перечнях /units. Поддельный NGP скрывает их сам, поэтому через /control/state не приходят.
	HiddenIDs    []string
	ExportGrant  *ExportGrantState
	ExportDenied []string
	OtherCluster map[string]string
	// WarmUntil — до какого момента чтения индекса отвечают 503 starting (POST /test/warmup, Т10);
	// нулевое — прогрева нет.
	WarmUntil time.Time
	// Unavailable — список SourceUnavailable для ответов списков и дерева (POST /test/partial, Т10);
	// пусто — пометки нет.
	Unavailable json.RawMessage
}

// State читает поколение, логин actAs и флаги стенда одним запросом GET <URL>/control/state.
func (h HTTP) State(ctx context.Context) (State, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(h.URL, "/")+"/control/state", nil)
	if err != nil {
		return State{}, err
	}
	c := h.Client
	if c == nil {
		c = defaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return State{}, fmt.Errorf("состояние стенда: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return State{}, fmt.Errorf("состояние стенда: статус %d", resp.StatusCode)
	}
	var body struct {
		Generation  uint64          `json:"generation"`
		Actor       string          `json:"actor"`
		WarmUntil   time.Time       `json:"warmUntil"`
		Unavailable json.RawMessage `json:"unavailable"`
		Stand       *struct {
			Unread       int               `json:"unread"`
			SummaryOff   bool              `json:"summaryOff"`
			ExportGrant  *ExportGrantState `json:"exportGrant"`
			ExportDenied []string          `json:"exportDenied"`
			OtherCluster map[string]string `json:"otherCluster"`
		} `json:"stand"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&body); err != nil {
		return State{}, fmt.Errorf("состояние стенда: ответ не разобран: %w", err)
	}
	state := State{Generation: body.Generation, Actor: body.Actor, WarmUntil: body.WarmUntil}
	if len(body.Unavailable) > 0 && string(body.Unavailable) != "null" && string(body.Unavailable) != "[]" {
		state.Unavailable = body.Unavailable
	}
	if body.Stand != nil {
		state.Unread = body.Stand.Unread
		state.SummaryOff = body.Stand.SummaryOff
		state.ExportGrant = body.Stand.ExportGrant
		state.ExportDenied = body.Stand.ExportDenied
		state.OtherCluster = body.Stand.OtherCluster
	}
	return state, nil
}

// Warmup пишет момент конца прогрева стенда: POST <URL>/control/warmup {until}. Флаг общий
// для всех экземпляров бакенда: каждый читает его в State (Т10, запрос 174500Z).
func (h HTTP) Warmup(ctx context.Context, until time.Time) error {
	return h.postFlag(ctx, "/control/warmup", struct {
		Until time.Time `json:"until"`
	}{until})
}

// Partial пишет список SourceUnavailable частичного ответа: POST <URL>/control/partial
// {unavailable}; пустой список снимает пометку (Т10, контракт 0.65.0).
func (h HTTP) Partial(ctx context.Context, unavailable json.RawMessage) error {
	if len(unavailable) == 0 {
		unavailable = json.RawMessage("[]")
	}
	return h.postFlag(ctx, "/control/partial", struct {
		Unavailable json.RawMessage `json:"unavailable"`
	}{unavailable})
}

// ActAs меняет логин сессии стенда без сброса: POST <URL>/control/act-as {login} (testActAs, Т13).
// Логин общий для всех экземпляров: каждый читает его в State. 404 — ErrUnknownLogin.
func (h HTTP) ActAs(ctx context.Context, login string) error {
	err := h.postFlag(ctx, "/control/act-as", struct {
		Login string `json:"login"`
	}{login})
	if errors.Is(err, errControlNotFound) {
		return ErrUnknownLogin
	}
	return err
}

// errControlNotFound — управление стендом ответило 404.
var errControlNotFound = errors.New("управление стендом: 404")

func (h HTTP) postFlag(ctx context.Context, path string, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(h.URL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	c := h.Client
	if c == nil {
		c = defaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("управление стендом: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("%s: %w", path, errControlNotFound)
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("управление стендом %s: статус %d", path, resp.StatusCode)
	}
	return nil
}

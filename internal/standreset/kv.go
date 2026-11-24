package standreset

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/romarus-top/configurator-backend/internal/ngp"
)

// StateKey — ключ записи состояния стенда в SharedKV под префиксом configurator/
// (план С-стенд, раздел 3.2 и 6.2).
const StateKey = "test/stand"

// stateVersion — версия схемы записи StateKey.
const stateVersion = 1

// kvResetAttempts — сколько раз Reset повторяет коммит при EConflict: сброс через другой
// экземпляр мог записать StateKey между чтением и коммитом.
const kvResetAttempts = 5

// KVStore — операции SharedKV, которые нужны режиму стенда; *ngp.Conn подходит.
type KVStore interface {
	KVGet(ctx context.Context, items []ngp.KVRecord, stripped bool) ([]ngp.KVRecord, error)
	KVCommitBatch(ctx context.Context, set []ngp.KVRecord, remove []string) (ngp.KVCommitResult, error)
}

// LoginChecker проверяет логин actAs без пароля (Н-85, CheckLogin); *ngp.Conn подходит.
type LoginChecker interface {
	LoginExists(ctx context.Context, login string) (bool, error)
}

// ErrUnknownLogin — в NGP нет учётки actAs. Оборачивает ErrUnknownFixture: /test/reset
// отвечает 404, как поддельный NGP (../consolem/tests/api-read.js:266).
var ErrUnknownLogin = fmt.Errorf("стенд не знает логин actAs: %w", ErrUnknownFixture)

// KV — служебные операции на реальном NGP (CONFIGURATOR_TEST_STAND=ngp): состояние стенда
// хранится в одной записи SharedKV, общей для всех экземпляров бакенда (план С-стенд, 3.2).
// Reset сначала возвращает объекты через Objects (шаги 1–3), затем очищает configurator/
// и пишет новое поколение (шаги 4–5).
type KV struct {
	Store   KVStore
	Objects ObjectResetter
	// Logins проверяет логин actAs до записи состояния; nil — без проверки.
	Logins LoginChecker
	// Do вызывает fn с контекстом, несущим токен системного аккаунта (К-32): состояние
	// читается до того, как известна учётка запроса.
	Do func(ctx context.Context, fn func(ctx context.Context) error) error
	// Now — часы для поля at; по умолчанию time.Now.
	Now func() time.Time
}

// kvState — значение записи StateKey: {v, generation, actor, timezone, hiddenIds, at}.
type kvState struct {
	V          int      `json:"v"`
	Generation uint64   `json:"generation"`
	Actor      string   `json:"actor,omitempty"`
	Timezone   string   `json:"timezone,omitempty"`
	HiddenIDs  []string `json:"hiddenIds,omitempty"`
	At         string   `json:"at"`
}

// State читает запись StateKey. Записи нет — поколение 0: стенд ещё не сбрасывали.
func (k *KV) State(ctx context.Context) (State, error) {
	var state State
	err := k.Do(ctx, func(ctx context.Context) error {
		value, _, found, err := k.read(ctx)
		if err != nil || !found {
			return err
		}
		state = State{Generation: value.Generation, Actor: value.Actor, Timezone: value.Timezone}
		return nil
	})
	if err != nil {
		return State{}, fmt.Errorf("состояние стенда: %w", err)
	}
	return state, nil
}

// Reset проверяет actAs, возвращает объекты NGP, затем очищает ключи configurator/ и записывает
// поколение на единицу больше прежнего одним коммитом SharedKV. Так другой экземпляр видит либо
// старое состояние целиком, либо новое. Ошибка объектов останавливает сброс до коммита поколения.
func (k *KV) Reset(ctx context.Context, fixture string, patch json.RawMessage, actAs string) error {
	if fixture != "one-domain" {
		return ErrUnknownFixture
	}
	applied, err := parseStandPatch(patch)
	if err != nil {
		return err
	}
	now := time.Now
	if k.Now != nil {
		now = k.Now
	}
	return k.Do(ctx, func(ctx context.Context) error {
		// Неизвестный логин отклоняется до записи: иначе экземпляры входили бы под ним
		// и до следующего сброса отвечали 401 (находка Б-2, С-ЧТЕН).
		if actAs != "" && k.Logins != nil {
			exists, err := k.Logins.LoginExists(ctx, actAs)
			if err != nil {
				return fmt.Errorf("проверка логина actAs: %w", err)
			}
			if !exists {
				return ErrUnknownLogin
			}
		}
		if k.Objects != nil {
			if err := k.Objects.Reset(ctx); err != nil {
				return err
			}
		}
		for range kvResetAttempts {
			prev, revision, _, err := k.read(ctx)
			if err != nil {
				return err
			}
			all, err := k.Store.KVGet(ctx, nil, true)
			if err != nil {
				return err
			}
			remove := make([]string, 0, len(all))
			for _, record := range all {
				if record.Key != StateKey {
					remove = append(remove, record.Key)
				}
			}
			value, err := json.Marshal(kvState{
				V: stateVersion, Generation: prev.Generation + 1, Actor: actAs, Timezone: applied.timezone,
				At: now().UTC().Format(time.RFC3339Nano),
			})
			if err != nil {
				return err
			}
			res, err := k.Store.KVCommitBatch(ctx,
				[]ngp.KVRecord{{Key: StateKey, Revision: revision, Value: value}}, remove)
			if err != nil {
				return err
			}
			if !res.Conflict {
				return nil
			}
		}
		return errors.New("сброс стенда: запись состояния всё время меняется другим экземпляром")
	})
}

// read возвращает значение и ревизию записи StateKey.
func (k *KV) read(ctx context.Context) (kvState, string, bool, error) {
	records, err := k.Store.KVGet(ctx, []ngp.KVRecord{{Key: StateKey}}, false)
	if err != nil {
		return kvState{}, "", false, err
	}
	for _, record := range records {
		if record.Key != StateKey || len(record.Value) == 0 {
			continue
		}
		var value kvState
		if err := json.Unmarshal(record.Value, &value); err != nil {
			return kvState{}, "", false, fmt.Errorf("запись %s не разобрана: %w", StateKey, err)
		}
		if value.V != stateVersion {
			return kvState{}, "", false, fmt.Errorf("запись %s: версия схемы %d, ожидали %d", StateKey, value.V, stateVersion)
		}
		return value, record.Revision, true, nil
	}
	return kvState{}, "", false, nil
}

// standIgnoredPatch — поля fixturePatch, которые стенд принимает и не применяет
// (план С-стенд, 3.4): разрежённость и устройства на идущих часах внешний стенд не проверяет.
var standIgnoredPatch = map[string]bool{"devices": true}

// standPatch — приёмы fixturePatch, которые стенд применяет через запись состояния.
type standPatch struct {
	// timezone — подмена пояса /me (В-85): SetTimeZone меняет пояс ОС стенда (Н-84).
	timezone string
}

// parseStandPatch разбирает fixturePatch стенда: timezone — в состояние, поля из
// standIgnoredPatch и stand.sparsePages — принять без действия. Остальное (units,
// stand.hiddenIds) стенд пока отклоняет, а не делает вид, что применил.
func parseStandPatch(patch json.RawMessage) (standPatch, error) {
	var applied standPatch
	if len(patch) == 0 || string(patch) == "null" {
		return applied, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(patch, &fields); err != nil {
		return applied, ErrBadPatch
	}
	for name, raw := range fields {
		switch {
		case standIgnoredPatch[name]:
		case name == "timezone":
			// Пустой пояс и «Local» — не IANA-имя, которое ждёт Me.timezone.
			if err := json.Unmarshal(raw, &applied.timezone); err != nil || applied.timezone == "" || applied.timezone == "Local" {
				return applied, ErrBadPatch
			}
			if _, err := time.LoadLocation(applied.timezone); err != nil {
				return applied, ErrBadPatch
			}
		case name == "stand":
			var stand map[string]json.RawMessage
			if err := json.Unmarshal(raw, &stand); err != nil {
				return applied, ErrBadPatch
			}
			for inner := range stand {
				if inner != "sparsePages" {
					return applied, ErrBadPatch
				}
			}
		default:
			return applied, ErrBadPatch
		}
	}
	return applied, nil
}

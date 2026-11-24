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

// KV — служебные операции на реальном NGP (CONFIGURATOR_TEST_STAND=ngp): состояние стенда
// хранится в одной записи SharedKV, общей для всех экземпляров бакенда (план С-стенд, 3.2).
// Reset пока выполняет только шаги 4–5 раздела 3.3: очищает ключи configurator/ и пишет новое
// поколение. Объекты NGP он не меняет — это задача С-СБРОС.
type KV struct {
	Store KVStore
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
		state = State{Generation: value.Generation, Actor: value.Actor}
		return nil
	})
	if err != nil {
		return State{}, fmt.Errorf("состояние стенда: %w", err)
	}
	return state, nil
}

// Reset очищает ключи configurator/ и записывает поколение на единицу больше прежнего одним
// коммитом SharedKV. Так другой экземпляр видит либо старое состояние целиком, либо новое.
func (k *KV) Reset(ctx context.Context, fixture string, patch json.RawMessage, actAs string) error {
	if fixture != "one-domain" {
		return ErrUnknownFixture
	}
	if err := checkStandPatch(patch); err != nil {
		return err
	}
	now := time.Now
	if k.Now != nil {
		now = k.Now
	}
	return k.Do(ctx, func(ctx context.Context) error {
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
				V: stateVersion, Generation: prev.Generation + 1, Actor: actAs,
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

// checkStandPatch пропускает пустой патч и патч только из полей, которые стенд игнорирует.
// Остальные приёмы (timezone, units, stand.hiddenIds) появятся в С-ПРИЁМЫ; до тех пор
// стенд их отклоняет, а не делает вид, что применил.
func checkStandPatch(patch json.RawMessage) error {
	if len(patch) == 0 || string(patch) == "null" {
		return nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(patch, &fields); err != nil {
		return ErrBadPatch
	}
	for name, raw := range fields {
		if standIgnoredPatch[name] {
			continue
		}
		if name == "stand" {
			var stand map[string]json.RawMessage
			if err := json.Unmarshal(raw, &stand); err != nil {
				return ErrBadPatch
			}
			for inner := range stand {
				if inner != "sparsePages" {
					return ErrBadPatch
				}
			}
			continue
		}
		return ErrBadPatch
	}
	return nil
}

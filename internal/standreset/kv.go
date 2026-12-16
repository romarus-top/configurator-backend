package standreset

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"configurator-backend/internal/access"
	"configurator-backend/internal/caps"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/rules"
)

// StateKey — ключ записи состояния стенда в SharedKV под префиксом configurator/
// (план С-стенд, раздел 3.2 и 6.2).
const StateKey = "test/stand"

// stateVersion — версия схемы записи StateKey.
const stateVersion = 1

// kvResetBackoff — паузы между попытками коммита записи состояния после EConflict; попыток на
// одну больше. EConflict бывает от записи другого экземпляра и от отставшего снимка NGP:
// GetRecordsStream читает ConfigSnapshot в памяти, а не Consul, и снимок догоняет Consul через
// watch без верхней границы (Н-87…Н-89, docs/dev-notes/ngp-ответы-стенд-с2.md). Немедленный
// повтор со старой ревизией не проходит (Г-5: 9 сбросов подряд — 503). Всего ~168 с ожидания —
// бюджет бакенда, а не гарантия NGP.
var kvResetBackoff = []time.Duration{
	time.Second, 2 * time.Second, 5 * time.Second, 10 * time.Second,
	30 * time.Second, 60 * time.Second, 60 * time.Second,
}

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
	// Access сбрасывает права и пользователей после объектов (план 3.2, X17); его записи
	// SharedKV идут в коммит состояния. nil — права не сбрасываются.
	Access AccessResetter
	// Logins проверяет логин actAs до записи состояния; nil — без проверки.
	Logins LoginChecker
	// Do вызывает fn с контекстом, несущим токен системного аккаунта (К-32): состояние
	// читается до того, как известна учётка запроса.
	Do func(ctx context.Context, fn func(ctx context.Context) error) error
	// Aliases получает псевдонимы детекторов из записи состояния при каждом чтении State
	// (В-84); main передаёт их в extid.SetAliases. nil — псевдонимы не применяются.
	Aliases func(map[string]string)
	// RulesFixture — набор правил стенда (тот же, что у Rules.Fixture): по его kinds сброс проверяет
	// kinds из fixturePatch (ПС-1 приёмки 3.3). nil — kinds в fixturePatch стенд отклоняет.
	RulesFixture []byte
	// SchedulesFixture задаёт расписания и режимы для того же коммита, что и состояние стенда.
	SchedulesFixture []byte
	// Now — часы для поля at; по умолчанию time.Now.
	Now func() time.Time
	// Sleep — пауза между попытками коммита; по умолчанию таймер, прерываемый ctx.
	Sleep func(ctx context.Context, d time.Duration) error
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// kvState — значение записи StateKey: {v, generation, actor, timezone, hiddenIds, exportGrant, at}.
type kvState struct {
	V          int      `json:"v"`
	Generation uint64   `json:"generation"`
	Actor      string   `json:"actor,omitempty"`
	Timezone   string   `json:"timezone,omitempty"`
	HiddenIDs  []string `json:"hiddenIds,omitempty"`
	// ExportGrant — переопределения прав выгрузки (В-114).
	ExportGrant *ExportGrantState `json:"exportGrant,omitempty"`
	// Aliases — «uid NGP → внешний uid» пересозданных детекторов (В-84, риск Р-1).
	Aliases map[string]string `json:"aliases,omitempty"`
	// WarmUntil и Unavailable — прогрев и частичный ответ стенда (Т10); сброс их не переносит.
	WarmUntil   *time.Time      `json:"warmUntil,omitempty"`
	Unavailable json.RawMessage `json:"unavailable,omitempty"`
	At          string          `json:"at"`
}

// State читает запись StateKey. Записи нет — поколение 0: стенд ещё не сбрасывали.
func (k *KV) State(ctx context.Context) (State, error) {
	var state State
	err := k.Do(ctx, func(ctx context.Context) error {
		value, _, found, err := k.read(ctx)
		if err != nil {
			return err
		}
		if k.Aliases != nil {
			k.Aliases(value.Aliases)
		}
		if !found {
			return nil
		}
		state = State{Generation: value.Generation, Actor: value.Actor, Timezone: value.Timezone, HiddenIDs: value.HiddenIDs, ExportGrant: value.ExportGrant,
			Unavailable: value.Unavailable}
		if value.WarmUntil != nil {
			state.WarmUntil = *value.WarmUntil
		}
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
	applied, err := parseStandPatch(patch, k.RulesFixture)
	if err != nil {
		return err
	}
	var scheduleSeed []ngp.KVRecord
	if len(k.SchedulesFixture) > 0 {
		scheduleSeed, err = seedSchedules(k.SchedulesFixture, patch)
		if err != nil {
			return err
		}
	} else if applied.schedulesPatched {
		return ErrBadPatch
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
		var aliases map[string]string
		if k.Objects != nil {
			var err error
			if aliases, err = k.Objects.Reset(ctx); err != nil {
				return err
			}
		}
		var seed []ngp.KVRecord
		if k.Access != nil {
			var err error
			if seed, err = k.Access.Reset(ctx); err != nil {
				return err
			}
		}
		if applied.features != nil {
			patched, err := withReferenceFeatures(seed, *applied.features)
			if err != nil {
				return err
			}
			seed = patched
		}
		if applied.policyFields != nil {
			patched, err := withPolicyFields(seed, *applied.policyFields)
			if err != nil {
				return err
			}
			seed = patched
		}
		seed = append(seed, scheduleSeed...)
		seedKeys := make([]ngp.KVRecord, 0, len(seed))
		for _, record := range seed {
			seedKeys = append(seedKeys, ngp.KVRecord{Key: record.Key})
		}
		sleep := k.Sleep
		if sleep == nil {
			sleep = sleepCtx
		}
		started := time.Now()
		for attempt := 0; ; attempt++ {
			// Каждая попытка читает запись и список ключей заново: после паузы снимок мог догнать Consul.
			prev, revision, _, err := k.read(ctx)
			if err != nil {
				return err
			}
			all, err := k.Store.KVGet(ctx, nil, true)
			if err != nil {
				return err
			}
			// Записи прав пишутся поверх прежних с их ревизией, а не удаляются и создаются
			// в одном коммите: такой коммит NGP не проверен.
			seedRevisions := map[string]string{}
			if len(seedKeys) > 0 {
				current, err := k.Store.KVGet(ctx, seedKeys, false)
				if err != nil {
					return err
				}
				for _, record := range current {
					seedRevisions[record.Key] = record.Revision
				}
			}
			remove := make([]string, 0, len(all))
			for _, record := range all {
				// Записи правил приводит к набору Rules.Reset после сброса: он же удаляет макросы
				// правил вне набора, а без записи такой макрос стал бы чужим навсегда (П-33-1).
				if strings.HasPrefix(record.Key, rules.Prefix) {
					continue
				}
				if _, seeded := seedRevisions[record.Key]; record.Key != StateKey && !seeded {
					remove = append(remove, record.Key)
				}
			}
			value, err := json.Marshal(kvState{
				V: stateVersion, Generation: prev.Generation + 1, Actor: actAs, Timezone: applied.timezone, HiddenIDs: applied.hiddenIDs, ExportGrant: applied.exportGrant,
				Aliases: aliases, At: now().UTC().Format(time.RFC3339Nano),
			})
			if err != nil {
				return err
			}
			set := []ngp.KVRecord{{Key: StateKey, Revision: revision, Value: value}}
			for _, record := range seed {
				set = append(set, ngp.KVRecord{Key: record.Key, Revision: seedRevisions[record.Key], Value: record.Value})
			}
			res, err := k.Store.KVCommitBatch(ctx, set, remove)
			if err != nil {
				return err
			}
			if !res.Conflict {
				if k.Aliases != nil {
					k.Aliases(aliases)
				}
				if attempt > 0 {
					slog.Info("сброс стенда: запись состояния принята после EConflict", "attempts", attempt+1,
						"revision", revision, "wait_ms", time.Since(started).Milliseconds())
				}
				return nil
			}
			if attempt >= len(kvResetBackoff) {
				return fmt.Errorf("сброс стенда: SharedKV отвечает EConflict на запись состояния %d раз за %v: "+
					"снимок NGP отстаёт от Consul или запись меняет другой экземпляр (Н-87)", attempt+1, time.Since(started).Round(time.Second))
			}
			pause := kvResetBackoff[attempt]
			slog.Warn("сброс стенда: EConflict записи состояния, повтор после паузы", "attempt", attempt+1,
				"revision", revision, "generation", prev.Generation, "pause", pause)
			if err := sleep(ctx, pause); err != nil {
				return err
			}
		}
	})
}

// Warmup пишет конец прогрева стенда в запись состояния (Т10): поколение и прочие поля не меняются.
func (k *KV) Warmup(ctx context.Context, until time.Time) error {
	return k.update(ctx, func(value *kvState) {
		u := until.UTC()
		value.WarmUntil = &u
	})
}

// Partial пишет список частичного ответа в запись состояния (Т10); пустой — снимает пометку.
func (k *KV) Partial(ctx context.Context, unavailable json.RawMessage) error {
	return k.update(ctx, func(value *kvState) {
		value.Unavailable = nil
		if len(unavailable) > 0 && string(unavailable) != "[]" {
			value.Unavailable = unavailable
		}
	})
}

// ActAs меняет логин сессии стенда в записи состояния без сброса (testActAs, Т13): поколение и флаги
// не меняются. Неизвестный логин отклоняется до записи, как в Reset: иначе экземпляры входили бы под ним.
func (k *KV) ActAs(ctx context.Context, login string) error {
	if k.Logins != nil {
		var exists bool
		err := k.Do(ctx, func(ctx context.Context) error {
			var err error
			exists, err = k.Logins.LoginExists(ctx, login)
			return err
		})
		if err != nil {
			return fmt.Errorf("проверка логина act-as: %w", err)
		}
		if !exists {
			return ErrUnknownLogin
		}
	}
	return k.update(ctx, func(value *kvState) { value.Actor = login })
}

// update меняет запись состояния с её ревизией; EConflict — перечитать и повторить с паузами сброса.
func (k *KV) update(ctx context.Context, change func(*kvState)) error {
	sleep := k.Sleep
	if sleep == nil {
		sleep = sleepCtx
	}
	return k.Do(ctx, func(ctx context.Context) error {
		for attempt := 0; ; attempt++ {
			value, revision, found, err := k.read(ctx)
			if err != nil {
				return err
			}
			if !found {
				value = kvState{V: stateVersion, At: time.Now().UTC().Format(time.RFC3339Nano)}
			}
			change(&value)
			raw, err := json.Marshal(value)
			if err != nil {
				return err
			}
			res, err := k.Store.KVCommitBatch(ctx, []ngp.KVRecord{{Key: StateKey, Revision: revision, Value: raw}}, nil)
			if err != nil {
				return err
			}
			if !res.Conflict {
				return nil
			}
			if attempt >= len(kvResetBackoff) {
				return fmt.Errorf("флаг стенда: SharedKV отвечает EConflict на запись состояния %d раз", attempt+1)
			}
			if err := sleep(ctx, kvResetBackoff[attempt]); err != nil {
				return err
			}
		}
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
	// hiddenIDs — объекты, которые бакенд не показывает в перечнях /units (В-81, К-36).
	hiddenIDs []string
	// exportGrant — переопределения прав выгрузки (В-114).
	exportGrant *ExportGrantState
	// features — reference.capabilities.features на этот сброс: заменяет признаки
	// записи access/reference, которую читает проверка applyAccess (ПС-5, api-access.js:391).
	features *[]string
	// policyFields — reference.access.policyFields на этот сброс (контракт 0.90.0): в запись
	// access/reference, которую читает patchAccessPolicy; nil — поля в патче нет.
	policyFields     *[]string
	schedulesPatched bool
}

// standEmptyAccessPatch — списки access, которые сброс стенда не загружает (П-32-2, П-32-3):
// пустое значение совпадает с тем, что стенд и так даёт, непустое стенд отклоняет.
var standEmptyAccessPatch = map[string]bool{"catalogs": true, "groups": true}

// parseStandPatch разбирает fixturePatch стенда: timezone — в состояние, поля из
// standIgnoredPatch и stand.sparsePages — принять без действия, stand.hiddenIds (В-81) и stand.exportGrant (В-114) — в состояние,
// reference.capabilities.features — в запись access/reference, пустые access.catalogs/groups — без действия (ПС-5).
// exports загружает после сброса httpapi (ExportFixtureImporter), здесь проверяется только форма.
// Справочник правил — kinds и ключи standRuleCatalogPatch в reference — применяет после сброса
// ResetCatalog (rulecomp.Restrict); здесь проверяется, что сверх него патч ничего не меняет (ПС-1 приёмки 3.3).
// Остальное (units, stand.exportFail) стенд пока отклоняет, а не делает вид, что применил.
func parseStandPatch(patch json.RawMessage, rulesFixture []byte) (standPatch, error) {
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
		case name == "schedules" || name == "modes":
			applied.schedulesPatched = true
		case name == "timezone":
			// Пустой пояс и «Local» — не IANA-имя, которое ждёт Me.timezone.
			if err := json.Unmarshal(raw, &applied.timezone); err != nil || applied.timezone == "" || applied.timezone == "Local" {
				return applied, ErrBadPatch
			}
			if _, err := time.LoadLocation(applied.timezone); err != nil {
				return applied, ErrBadPatch
			}
		case name == "exports":
			var items []json.RawMessage
			if err := json.Unmarshal(raw, &items); err != nil || items == nil {
				return applied, ErrBadPatch
			}
		case name == "reference":
			var reference map[string]json.RawMessage
			if err := json.Unmarshal(raw, &reference); err != nil {
				return applied, ErrBadPatch
			}
			for inner, value := range reference {
				if standRuleCatalogPatch[inner] {
					if !ruleCatalogValue(inner, value) {
						return applied, ErrBadPatch
					}
					continue
				}
				if inner == "access" {
					fields, err := standPolicyFields(value, rulesFixture)
					if err != nil {
						return applied, err
					}
					applied.policyFields = fields
					continue
				}
				if inner != "capabilities" {
					return applied, ErrBadPatch
				}
				var capabilities map[string]json.RawMessage
				if err := json.Unmarshal(value, &capabilities); err != nil {
					return applied, ErrBadPatch
				}
				for key, list := range capabilities {
					var features []string
					if key != "features" || json.Unmarshal(list, &features) != nil || features == nil {
						return applied, ErrBadPatch
					}
					applied.features = &features
				}
			}
		case name == "kinds":
			if !catalogOnlyKinds(raw, rulesFixture) {
				return applied, ErrBadPatch
			}
		case name == "access":
			var lists map[string]json.RawMessage
			if err := json.Unmarshal(raw, &lists); err != nil {
				return applied, ErrBadPatch
			}
			for inner, value := range lists {
				var items []json.RawMessage
				if !standEmptyAccessPatch[inner] || json.Unmarshal(value, &items) != nil || items == nil || len(items) > 0 {
					return applied, ErrBadPatch
				}
			}
		case name == "stand":
			var stand map[string]json.RawMessage
			if err := json.Unmarshal(raw, &stand); err != nil {
				return applied, ErrBadPatch
			}
			for inner, value := range stand {
				switch inner {
				case "sparsePages":
				case "hiddenIds":
					if err := json.Unmarshal(value, &applied.hiddenIDs); err != nil {
						return applied, ErrBadPatch
					}
				case "exportGrant":
					dec := json.NewDecoder(bytes.NewReader(value))
					dec.DisallowUnknownFields()
					if err := dec.Decode(&applied.exportGrant); err != nil || applied.exportGrant == nil {
						return applied, ErrBadPatch
					}
				default:
					return applied, ErrBadPatch
				}
			}
		default:
			return applied, ErrBadPatch
		}
	}
	return applied, nil
}

// standRuleCatalogPatch — ключи reference из fixturePatch, которые применяет rulecomp.Restrict.
var standRuleCatalogPatch = map[string]bool{
	"ruleStarts": true, "ruleActions": true, "ruleConditions": true, "ruleControls": true,
	"ruleChecks": true, "ruleFeatures": true, "ruleStoredOnly": true, "templateVars": true, "ruleTargets": true,
	"ruleFields": true,
}

// ruleCatalogValue проверяет форму ключа справочника правил: список, а у ruleTargets —
// только areas и fromEvent (areaLayouts Restrict не применяет).
func ruleCatalogValue(name string, raw json.RawMessage) bool {
	if name != "ruleTargets" {
		var items []json.RawMessage
		return json.Unmarshal(raw, &items) == nil && items != nil
	}
	var targets map[string]json.RawMessage
	if json.Unmarshal(raw, &targets) != nil {
		return false
	}
	for key, value := range targets {
		switch key {
		case "areas":
			var areas []string
			if json.Unmarshal(value, &areas) != nil || areas == nil {
				return false
			}
		case "fromEvent":
			var fromEvent bool
			if json.Unmarshal(value, &fromEvent) != nil {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// catalogOnlyKinds — у каждого вида из патча относительно набора правил изменены только actions
// и events: их применяет Restrict, а схему и прочее (модели камер у подделки) стенд не меняет.
func catalogOnlyKinds(raw json.RawMessage, rulesFixture []byte) bool {
	if rulesFixture == nil {
		return false
	}
	var set struct {
		Kinds []map[string]json.RawMessage `json:"kinds"`
	}
	var kinds []map[string]json.RawMessage
	if json.Unmarshal(rulesFixture, &set) != nil || json.Unmarshal(raw, &kinds) != nil || kinds == nil {
		return false
	}
	byID := map[string]map[string]json.RawMessage{}
	for _, kind := range set.Kinds {
		byID[kindName(kind)] = kind
	}
	for _, kind := range kinds {
		if kind == nil {
			return false
		}
		before, ok := byID[kindName(kind)]
		if !ok {
			return false
		}
		for key := range mergedKeys(before, kind) {
			if key == "actions" || key == "events" {
				continue
			}
			a, inBefore := before[key]
			b, inPatch := kind[key]
			if inBefore != inPatch || !sameJSON(a, b) {
				return false
			}
		}
	}
	return true
}

func kindName(kind map[string]json.RawMessage) string {
	var name string
	if json.Unmarshal(kind["kind"], &name) == nil && name != "" {
		return name
	}
	_ = json.Unmarshal(kind["id"], &name)
	return name
}

func mergedKeys(a, b map[string]json.RawMessage) map[string]bool {
	keys := map[string]bool{}
	for key := range a {
		keys[key] = true
	}
	for key := range b {
		keys[key] = true
	}
	return keys
}

// withReferenceFeatures заменяет признаки записи access/reference в записях сброса.
// Без записи (в наборе нет reference.access) берёт справочник access встроенного reference.
func withReferenceFeatures(seed []ngp.KVRecord, features []string) ([]ngp.KVRecord, error) {
	for i, record := range seed {
		if record.Key != access.ReferenceKey {
			continue
		}
		var value map[string]json.RawMessage
		if err := json.Unmarshal(record.Value, &value); err != nil {
			return nil, fmt.Errorf("запись %s сброса: %w", access.ReferenceKey, err)
		}
		list, err := json.Marshal(features)
		if err != nil {
			return nil, err
		}
		value["features"] = list
		if seed[i].Value, err = json.Marshal(value); err != nil {
			return nil, err
		}
		return seed, nil
	}
	raw, err := caps.Reference()
	if err != nil {
		return nil, err
	}
	var doc struct {
		Access json.RawMessage `json:"access"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	value, err := json.Marshal(struct {
		V        int             `json:"v"`
		Access   json.RawMessage `json:"access"`
		Features []string        `json:"features"`
	}{1, doc.Access, features})
	if err != nil {
		return nil, err
	}
	return append(seed, ngp.KVRecord{Key: access.ReferenceKey, Value: value}), nil
}

// standPolicyFields разбирает fixturePatch.reference.access стенда. Стенд меняет в нём только
// policyFields — и только в пределах caps.PolicyFields: исполнения патч не добавляет. Остальные ключи
// тест присылает копией набора (../consolem/tests/api-access.js:769), их значение должно совпасть
// с reference.access набора, иначе патч отклоняется, а не делает вид, что применён.
func standPolicyFields(raw json.RawMessage, fixture []byte) (*[]string, error) {
	var patch map[string]json.RawMessage
	if err := json.Unmarshal(raw, &patch); err != nil || patch == nil {
		return nil, ErrBadPatch
	}
	var base map[string]json.RawMessage
	var doc struct {
		Reference struct {
			Access map[string]json.RawMessage `json:"access"`
		} `json:"reference"`
	}
	if len(fixture) > 0 && json.Unmarshal(fixture, &doc) == nil && doc.Reference.Access != nil {
		base = doc.Reference.Access
	} else {
		ref, err := caps.Reference()
		if err != nil {
			return nil, err
		}
		var embedded struct {
			Access map[string]json.RawMessage `json:"access"`
		}
		if err := json.Unmarshal(ref, &embedded); err != nil {
			return nil, err
		}
		base = embedded.Access
	}
	var fields *[]string
	for key, value := range patch {
		if key == "policyFields" {
			var list []string
			if json.Unmarshal(value, &list) != nil || list == nil {
				return nil, ErrBadPatch
			}
			for _, field := range list {
				if !slices.Contains(caps.PolicyFields, field) {
					return nil, ErrBadPatch
				}
			}
			fields = &list
			continue
		}
		if !sameJSON(value, base[key]) {
			return nil, ErrBadPatch
		}
	}
	return fields, nil
}

// withPolicyFields ставит access.policyFields в запись access/reference сброса; без записи берёт
// справочник access встроенного reference, как withReferenceFeatures.
func withPolicyFields(seed []ngp.KVRecord, fields []string) ([]ngp.KVRecord, error) {
	i := slices.IndexFunc(seed, func(r ngp.KVRecord) bool { return r.Key == access.ReferenceKey })
	if i < 0 {
		var err error
		if seed, err = withReferenceFeatures(seed, caps.Features); err != nil {
			return nil, err
		}
		i = len(seed) - 1
	}
	var value map[string]json.RawMessage
	if err := json.Unmarshal(seed[i].Value, &value); err != nil {
		return nil, fmt.Errorf("запись %s сброса: %w", access.ReferenceKey, err)
	}
	var section map[string]json.RawMessage
	if err := json.Unmarshal(value["access"], &section); err != nil || section == nil {
		return nil, fmt.Errorf("access записи %s сброса: %v", access.ReferenceKey, err)
	}
	list, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	section["policyFields"] = list
	if value["access"], err = json.Marshal(section); err != nil {
		return nil, err
	}
	if seed[i].Value, err = json.Marshal(value); err != nil {
		return nil, err
	}
	return seed, nil
}

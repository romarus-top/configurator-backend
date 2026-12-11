// Пакет rules — правила контракта как макросы NGP с записью бакенда в SharedKV (ADR-031, план 3.3).
// Здесь — ключи и форма записей SharedKV. Их используют протокол записи (X19), сброс набора
// на подделке и стенде (X22) и каскад gone (X21), поэтому форму меняют только вместе с ними.
package rules

import (
	"strconv"
	"strings"
	"time"

	"configurator-backend/internal/rulecomp"
)

// Prefix — префикс записей правил под configurator/ (ADR-031, «Модель хранения», п. 2).
const Prefix = "rules/"

// historySegment отделяет строки истории от записи правила: rules/<ruleId>/v/<number>.
const historySegment = "/v/"

// ResetMarkKey — метка сброса правил стенда (X22; приёмка 3.3, П0-1). Сброс пишет её новым
// значением тем же пакетом SharedKV, что и записи набора; подделка на сбросе стирает её вместе
// с остальным SharedKV. Опрос читает метку тем же KVGet, что и записи: смена метки значит, что
// разницу дал сброс, а не правка. Вне стенда метки нет. Ключ вне Prefix: ParseKey его не разбирает.
const ResetMarkKey = "rules-reset"

// RecordVersion — версия схемы Record и HistoryEntry (поле v, ADR-007).
const RecordVersion = 1

// RecordKey — ключ записи правила.
func RecordKey(ruleID string) string { return Prefix + ruleID }

// HistoryKey — ключ строки истории с номером number (с 1).
func HistoryKey(ruleID string, number int) string {
	return Prefix + ruleID + historySegment + strconv.Itoa(number)
}

// HistoryPrefix — префикс всех строк истории правила; удаление правила удаляет их вместе с записью.
func HistoryPrefix(ruleID string) string { return Prefix + ruleID + historySegment }

// ParseKey разбирает ключ под Prefix: запись (number == 0) или строку истории.
// Ключ вне формы — ok == false.
func ParseKey(key string) (ruleID string, number int, ok bool) {
	rest, found := strings.CutPrefix(key, Prefix)
	if !found || rest == "" {
		return "", 0, false
	}
	id, num, isHistory := strings.Cut(rest, historySegment)
	if !isHistory {
		if strings.Contains(rest, "/") {
			return "", 0, false
		}
		return rest, 0, true
	}
	n, err := strconv.Atoi(num)
	if err != nil || n < 1 || id == "" || strings.Contains(id, "/") {
		return "", 0, false
	}
	return id, n, true
}

// Record — значение RecordKey (ADR-031, «Модель хранения», п. 2; «Версия»).
// Revision служебная, в JSON не пишется.
type Record struct {
	V int `json:"v"`
	// Epoch и N дают Rule.version = "<epoch>.<n>" (ADR-008).
	Epoch string `json:"epoch"`
	N     int    `json:"n"`
	// Seed — версия правила из набора (Rule.version набора, ADR-031 и план 3.3, раздел 3.7): её отдаёт
	// запись сброса до первой правки (N == 0), потому что тесты контракта шлют If-Match из набора
	// (../consolem/tests/api-rules.js:15). Первая правка даёт <epoch>.1, версия набора не повторяется.
	Seed string `json:"seed,omitempty"`
	// MacroHash — rulecomp.Hash макроса, прочитанного BatchGetMacros после записи.
	MacroHash string `json:"macroHash"`
	// Content — RuleContent контракта (C/api/openapi.json:12786) без полей сервера:
	// id, version, order, status, createdAt/By, changedAt/By. Хранит и поля без пары NGP
	// (owner, purpose, serverId, runAsRoleId, allowChain, ratePerMinute, repeat, gone и т. д.).
	Content rulecomp.Content `json:"content"`
	// Enabled — Rule.enabled; макрос пишется с тем же MacroMode.enabled.
	Enabled bool `json:"enabled"`
	// Order — Rule.order; на исполнение не влияет (ADR-031, свойство 2).
	Order int `json:"order"`
	// Mute — приглушение записи Rule; nil означает JSON null. В RuleContent и историю не входит.
	Mute      map[string]any `json:"mute,omitempty"`
	CreatedAt time.Time      `json:"createdAt"`
	CreatedBy string         `json:"createdBy"`
	ChangedAt time.Time      `json:"changedAt"`
	ChangedBy string         `json:"changedBy"`
	// History — номер последней строки истории; 0 — истории нет.
	History int `json:"history"`
	// Refused — правка макроса мимо бакенда (В-147): Rule.status.state = refused с этой причиной.
	// Снимает следующая успешная запись бакенда.
	Refused *Refusal `json:"refused,omitempty"`
	// Pending — захват записи (ADR-031, протокол, шаг 5).
	Pending  *Pending `json:"pending,omitempty"`
	Revision string   `json:"-"`
}

// Version возвращает версию контракта <epoch>.<n>; пустая строка — запись не годна.
func (r Record) Version() string {
	if r.N == 0 && r.Seed != "" {
		return r.Seed
	}
	if r.Epoch == "" || r.N < 1 {
		return ""
	}
	return r.Epoch + "." + strconv.Itoa(r.N)
}

// Refusal — причина refused и момент, когда наблюдатель заметил чужую правку.
type Refusal struct {
	Code string    `json:"code"`
	At   time.Time `json:"at"`
}

// Pending — захват записи правила: владелец <экземпляр>/<запрос>, ожидаемое n, срок.
// NextContent заполняется при Put, если правило получает затвор или запуск по расписанию:
// исполнитель расписаний создаёт зоны по нему до вызова ChangeMacros (ADR-032, п. 14).
type Pending struct {
	Owner       string           `json:"owner"`
	Expected    int              `json:"expected"`
	Deadline    time.Time        `json:"deadline"`
	NextContent rulecomp.Content `json:"nextContent,omitempty"`
}

// HistoryEntry — значение HistoryKey: строка RuleVersion контракта (C/api/openapi.json:13236-13282)
// без ruleId, который выводится из ключа. ID — собственный UUID строки (RuleVersion.id).
type HistoryEntry struct {
	V      int       `json:"v"`
	ID     string    `json:"id"`
	Number int       `json:"number"`
	At     time.Time `json:"at"`
	By     string    `json:"by"`
	// Note — RuleVersion.note как есть ({code, params}).
	Note map[string]any `json:"note,omitempty"`
	// Rule — полный снимок RuleContent на момент строки; status и служебные поля не входят.
	Rule map[string]any `json:"rule"`
	// Was — служебные поля для undo (changedAt, changedBy, logOnlySince до правки);
	// наружу не выходят (C/tests/api-rules.js:105-113).
	Was map[string]any `json:"was,omitempty"`
	// Revision — ревизия строки в SharedKV при чтении; новая строка — пустая (запись только при отсутствии).
	Revision string `json:"-"`
}

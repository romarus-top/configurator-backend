package rules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"configurator-backend/gen/ngp/axxonsoft/bl/logic"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/rulecomp"
	"configurator-backend/internal/schedule"
)

// Rule — запись контракта в JSON-форме; Content хранит поля без пары NGP без потерь.
type Rule map[string]any

// RuleStatus — наблюдение сервера; порядок полей соответствует схеме и образцу consolem.
type RuleStatus struct {
	State  string `json:"state"`
	Reason string `json:"reason"`
	Code   string `json:"code,omitempty"`
	ModeID string `json:"modeId,omitempty"`
}

// RuleVersion — строка истории без служебного was.
type RuleVersion struct {
	ID     string         `json:"id"`
	RuleID string         `json:"ruleId"`
	Number int            `json:"number"`
	At     time.Time      `json:"at"`
	By     string         `json:"by"`
	Note   map[string]any `json:"note"`
	Rule   map[string]any `json:"rule"`
}

func (s *Service) snapshot(ctx context.Context, idx *index.Index) (map[string]Record, map[string]*logic.MacroConfig, error) {
	records, macros, _, err := s.snapshotMark(ctx, idx)
	return records, macros, err
}

// snapshotMark — snapshot и метка сброса стенда (ResetMarkKey), прочитанная вместе с записями.
func (s *Service) snapshotMark(ctx context.Context, idx *index.Index) (map[string]Record, map[string]*logic.MacroConfig, string, error) {
	var records map[string]Record
	var macros map[string]*logic.MacroConfig
	var mark string
	if err := s.do(ctx, func(system context.Context) error {
		var err error
		records, macros, mark, err = s.readRecordsMark(system)
		return err
	}); err != nil {
		return nil, nil, "", err
	}
	for id, record := range records {
		macro := macros[id]
		if macro == nil {
			continue
		}
		hash := rulecomp.Hash(macro)
		if hash == record.MacroHash || activePending(record, s.now()) {
			continue
		}
		updated, err := s.observeExternal(ctx, id, record, hash)
		if err != nil {
			return nil, nil, "", err
		}
		records[id] = updated
	}
	return records, macros, mark, nil
}

func activePending(record Record, now time.Time) bool {
	return record.Pending != nil && now.Before(record.Pending.Deadline)
}

func (s *Service) observeExternal(ctx context.Context, id string, record Record, hash string) (Record, error) {
	var out Record
	err := s.do(ctx, func(system context.Context) error {
		next := record
		next.N++
		next.MacroHash = hash
		next.Refused = &Refusal{Code: "refused", At: s.now().UTC()}
		if record.Pending != nil && !activePending(record, s.now()) {
			next.Pending = nil
		}
		row, err := setRecordFor(id, next)
		if err != nil {
			return err
		}
		result, err := s.kv.KVCommit(system, []ngp.KVRecord{row})
		if err != nil {
			return err
		}
		if result.Conflict {
			current, found, err := s.readRecord(system, id)
			if err != nil {
				return err
			}
			if !found {
				return notFound()
			}
			out = current
			return nil
		}
		next.Revision = revisionOf(result, RecordKey(id), next.Revision)
		out = next
		return nil
	})
	return out, err
}

// List — listRules; порядок стабилен по order, затем id.
func (s *Service) List(ctx context.Context, _ ngp.Session, idx *index.Index) ([]Rule, error) {
	records, macros, err := s.snapshot(ctx, idx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(records))
	for id := range records {
		if macros[id] != nil {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := records[ids[i]], records[ids[j]]
		if a.Order != b.Order {
			return a.Order < b.Order
		}
		return ids[i] < ids[j]
	})
	mode := s.activeMode(ctx)
	out := make([]Rule, 0, len(ids))
	for _, id := range ids {
		out = append(out, s.publicRule(id, records[id], idx, mode))
	}
	return out, nil
}

func (s *Service) Get(ctx context.Context, _ ngp.Session, id string, idx *index.Index) (Rule, error) {
	records, macros, err := s.snapshot(ctx, idx)
	if err != nil {
		return nil, err
	}
	record, ok := records[id]
	if !ok || macros[id] == nil {
		return nil, notFound()
	}
	return s.publicRule(id, record, idx, s.activeMode(ctx)), nil
}

func (s *Service) Versions(ctx context.Context, _ ngp.Session, id string, idx *index.Index) ([]RuleVersion, error) {
	records, macros, err := s.snapshot(ctx, idx)
	if err != nil {
		return nil, err
	}
	if _, ok := records[id]; !ok || macros[id] == nil {
		return nil, notFound()
	}
	var entries []HistoryEntry
	if err := s.do(ctx, func(system context.Context) error {
		var err error
		entries, err = s.history(system, id)
		return err
	}); err != nil {
		return nil, err
	}
	out := make([]RuleVersion, 0, len(entries))
	for _, entry := range entries {
		versionID := entry.ID
		if versionID == "" {
			versionID = stableHistoryID(id, entry.Number)
		}
		out = append(out, RuleVersion{
			ID: versionID, RuleID: id, Number: entry.Number,
			At: entry.At, By: entry.By, Note: cloneMap(entry.Note), Rule: cloneMap(entry.Rule),
		})
	}
	return out, nil
}

func (s *Service) activeMode(ctx context.Context) *schedule.ObjectMode {
	if s.ActiveMode == nil {
		return nil
	}
	mode, err := s.ActiveMode(ctx, s.now())
	if err != nil {
		s.Log.Warn("rules: не удалось определить текущий режим", "error", err)
		return nil
	}
	return mode
}

func (s *Service) publicRule(id string, record Record, idx *index.Index, mode *schedule.ObjectMode) Rule {
	rule := Rule(cloneContent(record.Content))
	rule["id"] = id
	rule["enabled"] = record.Enabled
	rule["createdAt"] = record.CreatedAt.UTC().Format(time.RFC3339Nano)
	rule["createdBy"] = record.CreatedBy
	rule["changedAt"] = record.ChangedAt.UTC().Format(time.RFC3339Nano)
	rule["changedBy"] = record.ChangedBy
	rule["mute"] = nil
	if record.Mute != nil {
		rule["mute"] = cloneMap(record.Mute)
	}
	rule["order"] = record.Order
	rule["version"] = record.Version()
	if status := s.ruleStatus(id, record, idx, mode); status != nil {
		rule["status"] = status
	} else {
		delete(rule, "status")
	}
	return rule
}

func (s *Service) ruleStatus(id string, record Record, idx *index.Index, mode *schedule.ObjectMode) *RuleStatus {
	if !record.Enabled {
		return nil
	}
	if record.Refused != nil {
		return &RuleStatus{State: "refused", Reason: "изменено вне конфигуратора", Code: "rule.changedOutside"}
	}
	if idx == nil {
		return &RuleStatus{State: "unchecked", Reason: "индекс объектов недоступен"}
	}
	adapter := indexAdapter{idx: idx}
	if issues := rulecomp.Check(record.Content, true, adapter); len(issues) > 0 {
		state := "unfit"
		if issues[0].Code == problem.CodeNotSupported {
			state = "refused"
		}
		return &RuleStatus{State: state, Reason: issueReason(issues[0])}
	}
	if mode != nil && modeDisablesRule(mode, id) {
		return &RuleStatus{
			State:  "off",
			Reason: fmt.Sprintf("выключено режимом «%s»", mode.Name),
			ModeID: mode.ID,
		}
	}
	if reason := presetIssue(record.Content, idx); reason != "" {
		return &RuleStatus{State: "unfit", Reason: reason}
	}
	if reason := offlineReason(record.Content, idx); reason != "" {
		return &RuleStatus{State: "unchecked", Reason: reason}
	}
	return &RuleStatus{State: "watching", Reason: ""}
}

func modeDisablesRule(mode *schedule.ObjectMode, ruleID string) bool {
	if mode == nil {
		return false
	}
	if mode.Off.All {
		return true
	}
	for _, id := range mode.Off.RuleIDs {
		if id == ruleID {
			return true
		}
	}
	return false
}

func issueReason(issue rulecomp.Issue) string {
	if code, _ := issue.Params["code"].(string); code != "" {
		return code
	}
	return issue.Code
}

func cloneContent(content rulecomp.Content) rulecomp.Content {
	if content == nil {
		return rulecomp.Content{}
	}
	raw, err := json.Marshal(content)
	if err != nil {
		return rulecomp.Content{}
	}
	var out rulecomp.Content
	if err := json.Unmarshal(raw, &out); err != nil {
		return rulecomp.Content{}
	}
	return out
}

func cloneMap(value map[string]any) map[string]any {
	if value == nil {
		return nil
	}
	return cloneContent(value)
}

func ruleSnapshot(content rulecomp.Content) map[string]any {
	return cloneMap(content)
}

func historyWas(record Record) map[string]any {
	return map[string]any{
		"changedAt": record.ChangedAt.UTC().Format(time.RFC3339Nano), "changedBy": record.ChangedBy,
		"logOnlySince": record.Content["logOnlySince"],
	}
}

func applyWas(record *Record, was map[string]any) {
	if at, _ := was["changedAt"].(string); at != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, at); err == nil {
			record.ChangedAt = parsed
		}
	}
	if by, ok := was["changedBy"].(string); ok {
		record.ChangedBy = by
	}
	if value, ok := was["logOnlySince"]; ok {
		record.Content["logOnlySince"] = value
	}
}

func normalizeContent(content rulecomp.Content) (rulecomp.Content, error) {
	if content == nil {
		return nil, invalidContent("", "тело правила не задано")
	}
	out := cloneContent(content)
	allowed := map[string]bool{}
	for _, key := range []string{"name", "enabled", "logOnly", "logOnlySince", "start", "runMode", "operatorMenu", "ratePerMinute", "windowSec", "whenLogic", "condLogic", "runAt", "repeat", "triggers", "conditions", "steps", "owner", "purpose", "serverId", "runAsRoleId", "allowChain", "labels", "validForSec"} {
		allowed[key] = true
	}
	for key := range out {
		if !allowed[key] {
			return nil, invalidContent(key, "неизвестное поле правила")
		}
	}
	for _, key := range []string{"name", "enabled", "logOnly", "logOnlySince", "start", "runMode", "operatorMenu", "ratePerMinute", "windowSec", "runAt", "repeat", "triggers", "conditions", "steps", "owner", "purpose", "serverId", "runAsRoleId", "allowChain"} {
		if _, ok := out[key]; !ok {
			return nil, invalidContent(key, "обязательное поле правила отсутствует")
		}
	}
	name, ok := out["name"].(string)
	if !ok || strings.TrimSpace(name) == "" {
		return nil, problem.New(http.StatusUnprocessableEntity, problem.CodeNameRequired, "Имя правила не должно быть пустым")
	}
	enabled, ok := out["enabled"].(bool)
	if !ok {
		return nil, invalidContent("enabled", "enabled — boolean")
	}
	for _, key := range []string{"triggers", "conditions", "steps"} {
		if _, ok := out[key].([]any); !ok {
			return nil, invalidContent(key, key+" — массив")
		}
	}
	if rate, ok := wholeNumber(out["ratePerMinute"]); !ok || rate < 1 || rate > 600 {
		return nil, invalidContent("ratePerMinute", "ratePerMinute — целое 1…600")
	}
	if window, ok := wholeNumber(out["windowSec"]); !ok || window < 0 {
		return nil, invalidContent("windowSec", "windowSec — неотрицательное целое")
	}
	if value, exists := out["validForSec"]; exists {
		seconds, ok := wholeNumber(value)
		if !ok || seconds < 10 || seconds > 600 {
			return nil, invalidContent("validForSec", "validForSec — целое 10…600")
		}
		if seconds != 30 {
			return nil, unsupportedField("validForSec")
		}
	} else {
		// cloneContent выше приводит JSON-числа к float64; умолчание должно иметь тот же тип для no-op.
		out["validForSec"] = float64(30)
	}
	if value, _ := out["logOnly"].(bool); value {
		return nil, unsupportedField("logOnly")
	}
	if value, exists := out["mute"]; exists && value != nil && value != false {
		return nil, unsupportedField("mute")
	}
	if role := out["runAsRoleId"]; role != nil && role != "" {
		return nil, unsupportedField("runAsRoleId")
	}
	// reference.ruleFields (контракт 0.90.0): вне списка — только значение «нет».
	if labels, _ := out["labels"].([]any); len(labels) > 0 && !slices.Contains(rulecomp.Catalog().Reference.RuleFields, "labels") {
		return nil, unsupportedField("labels")
	}
	if menu, _ := out["operatorMenu"].(bool); menu && !slices.Contains(rulecomp.Catalog().Reference.RuleFields, "operatorMenu") {
		return nil, unsupportedField("operatorMenu")
	}
	if window, _ := wholeNumber(out["windowSec"]); window > 0 {
		return nil, unsupportedField("windowSec")
	}
	if logic, _ := out["whenLogic"].(string); logic == "all" && len(out["triggers"].([]any)) > 1 {
		return nil, unsupportedField("triggers")
	}
	if err := validateStepTypes(out["steps"]); err != nil {
		return nil, err
	}
	_ = enabled
	return out, nil
}

func unsupportedField(field string) *problem.Problem {
	p := problem.New(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Поле правила не поддерживается этим бакендом")
	p.Field = field
	p.Params = map[string]any{"issue": map[string]any{"code": "rule.featureNotDeclared", "params": map[string]any{"feature": field}}}
	return p
}

func invalidContent(field, message string) *problem.Problem {
	p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, message)
	p.Field = field
	return p
}

func wholeNumber(value any) (int64, bool) {
	switch n := value.(type) {
	case int:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case float64:
		if n == float64(int64(n)) {
			return int64(n), true
		}
	case json.Number:
		v, err := n.Int64()
		return v, err == nil
	}
	return 0, false
}

func validateStepTypes(raw any) error {
	rows, _ := raw.([]any)
	for _, row := range rows {
		step, _ := row.(map[string]any)
		// Открытый вариант «действие системы» (с 0.54.0) — {source, action, …}; шаг управления или
		// команда объекта с source — не он и не проходит мимо своей схемы (../consolem/tests/api-automation.js:189-191).
		if _, hasSource := step["source"]; hasSource && (step["control"] != nil || step["type"] != nil) {
			return invalidContent("steps", "у шага управления или команды объекта нет поля source")
		}
		params, _ := step["params"].(map[string]any)
		for _, key := range []string{"port", "preset", "minutes", "speed", "holdSec", "preSec", "fps", "pulseMs", "beforeSec", "afterSec"} {
			if value, exists := params[key]; exists {
				if _, ok := wholeNumber(value); !ok {
					return invalidContent("steps", "числовой параметр действия имеет неверный тип")
				}
			}
		}
		for _, branch := range []string{"yes", "no"} {
			if err := validateStepTypes(step[branch]); err != nil {
				return err
			}
		}
	}
	return nil
}

func issueProblem(issue rulecomp.Issue) *problem.Problem {
	p := problem.New(http.StatusUnprocessableEntity, issue.Code, "Правило не проходит проверку")
	p.Field = issue.Field
	if issue.Code == problem.CodeValidationFailed {
		p.Params = issue.Params
	} else {
		p.Params = map[string]any{"issue": issue.Params}
	}
	return p
}

func checkContent(content rulecomp.Content, idx *index.Index) error {
	enabled, _ := content["enabled"].(bool)
	issues := rulecomp.Check(content, enabled, indexAdapter{idx: idx})
	if len(issues) > 0 {
		return issueProblem(issues[0])
	}
	return nil
}

func compileContent(id string, content rulecomp.Content, idx *index.Index) (*logic.MacroConfig, error) {
	macro, err := rulecomp.Compile(id, content, indexAdapter{idx: idx})
	if err == nil {
		return macro, nil
	}
	var compileErr *rulecomp.Error
	if errors.As(err, &compileErr) && len(compileErr.Issues) > 0 {
		return nil, issueProblem(compileErr.Issues[0])
	}
	return nil, fmt.Errorf("rules: компиляция: %w", err)
}

package rules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/problem"
)

const updateIdemPrefix = "ruleUpdateIdem/"

// UpdateItem — строка RulesUpdateRequest. Set намеренно карта: сервер отклоняет поля вне среза.
type UpdateItem struct {
	RuleID      string         `json:"ruleId"`
	Version     string         `json:"version"`
	Set         map[string]any `json:"set"`
	HistoryNote *HistoryNote   `json:"historyNote,omitempty"`
}

type UpdateRequest struct {
	IdempotencyKey string       `json:"idempotencyKey"`
	Items          []UpdateItem `json:"items"`
}

type UpdateFailure struct {
	RuleID string `json:"ruleId"`
	Code   string `json:"code"`
}

type UpdateResult struct {
	Done   []Rule          `json:"done"`
	Failed []UpdateFailure `json:"failed"`
}

type updateIdemRecord struct {
	At       time.Time    `json:"at"`
	BodyHash string       `json:"bodyHash"`
	Result   UpdateResult `json:"result"`
	Revision string       `json:"-"`
}

func (s *Service) Update(ctx context.Context, session ngp.Session, req UpdateRequest, idx *index.Index) (UpdateResult, error) {
	result := UpdateResult{Done: []Rule{}, Failed: []UpdateFailure{}}
	if len(req.IdempotencyKey) < 8 || len(req.Items) == 0 {
		return result, invalidContent("idempotencyKey", "нужен ключ идемпотентности и непустой items")
	}
	bodyHash := oprec.BodyHash(req)
	key := updateIdemPrefix + oprec.IdemKey(session.Login, req.IdempotencyKey)
	previous, found, err := s.readUpdateIdem(ctx, key)
	if err != nil {
		return result, err
	}
	if found && s.now().Before(previous.At.Add(10*time.Minute)) {
		if previous.BodyHash != bodyHash {
			return result, problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "Ключ идемпотентности уже использован для другого тела")
		}
		return previous.Result, nil
	}
	for _, item := range req.Items {
		rule, err := s.updateOne(ctx, session, item, idx)
		if err != nil {
			result.Failed = append(result.Failed, UpdateFailure{RuleID: item.RuleID, Code: updateFailureCode(err)})
			continue
		}
		result.Done = append(result.Done, rule)
	}
	raw, err := encode(updateIdemRecord{At: s.now().UTC(), BodyHash: bodyHash, Result: result})
	if err != nil {
		return result, err
	}
	for range 3 {
		revision := ""
		if found {
			revision = previous.Revision
		}
		commit, err := s.kv.KVCommit(ctx, []ngp.KVRecord{{Key: key, Revision: revision, Value: raw}})
		if err != nil {
			return result, err
		}
		if !commit.Conflict {
			return result, nil
		}
		previous, found, err = s.readUpdateIdem(ctx, key)
		if err != nil {
			return result, err
		}
		if found && s.now().Before(previous.At.Add(10*time.Minute)) {
			if previous.BodyHash != bodyHash {
				return result, problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "Ключ идемпотентности уже использован для другого тела")
			}
			return previous.Result, nil
		}
	}
	return result, busy()
}

func (s *Service) updateOne(ctx context.Context, session ngp.Session, item UpdateItem, idx *index.Index) (Rule, error) {
	record, found, err := s.readRecord(ctx, item.RuleID)
	if err != nil || !found {
		if err != nil {
			return nil, err
		}
		return nil, notFound()
	}
	content := cloneContent(record.Content)
	stateChanged := false
	for field, value := range item.Set {
		switch field {
		case "enabled":
			enabled, ok := value.(bool)
			if !ok {
				return nil, invalidContent("enabled", "enabled — boolean")
			}
			stateChanged = stateChanged || record.Enabled != enabled
			content["enabled"] = enabled
		case "logOnly":
			enabled, ok := value.(bool)
			if !ok {
				return nil, invalidContent("logOnly", "logOnly — boolean")
			}
			if enabled {
				return nil, unsupportedField("logOnly")
			}
		case "mute":
			if value != nil {
				return nil, unsupportedField("mute")
			}
		default:
			return nil, invalidContent(field, "поле нельзя менять через updateRules")
		}
	}
	var defaultNote map[string]any
	if stateChanged {
		defaultNote = stateNote(content)
	}
	return s.put(ctx, session, item.RuleID, item.Version, content, item.HistoryNote, idx, writeOptions{defaultNote: defaultNote})
}

func stateNote(content map[string]any) map[string]any {
	enabled, _ := content["enabled"].(bool)
	logOnly, _ := content["logOnly"].(bool)
	mode := "off"
	if enabled && logOnly {
		mode = "watch"
	} else if enabled {
		mode = "on"
	}
	return map[string]any{"code": "state", "params": map[string]any{"mode": mode}}
}

func updateFailureCode(err error) string {
	var p *problem.Problem
	if ok := errors.As(err, &p); ok {
		return p.Code
	}
	return problem.CodeUpstreamUnavailable
}

func (s *Service) readUpdateIdem(ctx context.Context, key string) (updateIdemRecord, bool, error) {
	rows, err := s.kv.KVGet(ctx, []ngp.KVRecord{{Key: key}}, false)
	if err != nil || len(rows) == 0 || rows[0].Revision == "" {
		return updateIdemRecord{}, false, err
	}
	var value updateIdemRecord
	if err := json.Unmarshal(rows[0].Value, &value); err != nil {
		return updateIdemRecord{}, false, fmt.Errorf("rules: идемпотентность update: %w", err)
	}
	for _, rule := range value.Result.Done {
		if status, ok := rule["status"].(map[string]any); ok {
			state, _ := status["state"].(string)
			reason, _ := status["reason"].(string)
			rule["status"] = &RuleStatus{State: state, Reason: reason}
		}
	}
	value.Revision = rows[0].Revision
	return value, true, nil
}

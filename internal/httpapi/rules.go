package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/rulecomp"
	"configurator-backend/internal/rules"
)

type ruleHTTPResult struct {
	body    any
	status  int
	version string
}

func rulesHandlers(service *rules.Service, sessions, system Sessions, source IndexSource) map[string]http.Handler {
	call := func(fn func(context.Context, ngp.Session, *index.Index, *http.Request) (ruleHTTPResult, error)) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if service == nil {
				problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "правила не настроены"))
				return
			}
			var result ruleHTTPResult
			err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
				if err := service.SyncCatalog(ctx); err != nil {
					return err
				}
				idx, err := accessIndex(ctx, source, system, session)
				if err != nil {
					return err
				}
				result, err = fn(ctx, session, idx, r)
				return err
			})
			if err != nil {
				writeRuleProblem(w, err)
				return
			}
			if result.version != "" {
				w.Header().Set("ETag", `"`+result.version+`"`)
			}
			w.Header().Set("Content-Type", "application/json")
			status := result.status
			if status == 0 {
				status = http.StatusOK
			}
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(result.body)
		})
	}
	return map[string]http.Handler{
		"listRules": call(func(ctx context.Context, session ngp.Session, idx *index.Index, _ *http.Request) (ruleHTTPResult, error) {
			items, err := service.List(ctx, session, idx)
			return ruleHTTPResult{body: map[string]any{"items": items}}, err
		}),
		"getRule": call(func(ctx context.Context, session ngp.Session, idx *index.Index, r *http.Request) (ruleHTTPResult, error) {
			rule, err := service.Get(ctx, session, r.PathValue("ruleId"), idx)
			return ruleResult(rule, http.StatusOK), err
		}),
		"listRuleVersions": call(func(ctx context.Context, session ngp.Session, idx *index.Index, r *http.Request) (ruleHTTPResult, error) {
			items, err := service.Versions(ctx, session, r.PathValue("ruleId"), idx)
			return ruleHTTPResult{body: map[string]any{"items": items}}, err
		}),
		"createRule": call(func(ctx context.Context, session ngp.Session, idx *index.Index, r *http.Request) (ruleHTTPResult, error) {
			content, _, err := decodeRuleBody(r)
			if err != nil {
				return ruleHTTPResult{}, err
			}
			rule, err := service.Create(ctx, session, content, idx)
			return ruleResult(rule, http.StatusCreated), err
		}),
		"putRule": call(func(ctx context.Context, session ngp.Session, idx *index.Index, r *http.Request) (ruleHTTPResult, error) {
			ifMatch, ok := parseIfMatch(r.Header.Get("If-Match"))
			if !ok {
				return ruleHTTPResult{}, problem.New(http.StatusPreconditionRequired, problem.CodePreconditionRequired, "Нужен заголовок If-Match с версией правила")
			}
			content, note, err := decodeRuleBody(r)
			if err != nil {
				return ruleHTTPResult{}, err
			}
			rule, err := service.Put(ctx, session, r.PathValue("ruleId"), ifMatch, content, note, idx)
			return ruleResult(rule, http.StatusOK), err
		}),
		"updateRules": call(func(ctx context.Context, session ngp.Session, idx *index.Index, r *http.Request) (ruleHTTPResult, error) {
			var req rules.UpdateRequest
			if err := decodeWriteBody(r, &req); err != nil {
				return ruleHTTPResult{}, err
			}
			result, err := service.Update(ctx, session, req, idx)
			return ruleHTTPResult{body: result}, err
		}),
		"runRule": call(func(ctx context.Context, session ngp.Session, idx *index.Index, r *http.Request) (ruleHTTPResult, error) {
			var req rules.RunRequest
			if err := decodeWriteBody(r, &req); err != nil {
				return ruleHTTPResult{}, err
			}
			fire, err := service.Run(ctx, session, r.PathValue("ruleId"), req, idx)
			return ruleHTTPResult{body: fire, status: http.StatusCreated}, err
		}),
		"reorderRules": call(func(ctx context.Context, session ngp.Session, idx *index.Index, r *http.Request) (ruleHTTPResult, error) {
			var req struct {
				Items []rules.ReorderItem `json:"items"`
			}
			if err := decodeWriteBody(r, &req); err != nil {
				return ruleHTTPResult{}, err
			}
			items, err := service.Reorder(ctx, session, req.Items, idx)
			return ruleHTTPResult{body: map[string]any{"items": items}}, err
		}),
	}
}

func ruleResult(rule rules.Rule, status int) ruleHTTPResult {
	if rule == nil {
		return ruleHTTPResult{status: status}
	}
	version, _ := rule["version"].(string)
	return ruleHTTPResult{body: rule, status: status, version: version}
}

func decodeRuleBody(r *http.Request) (rulecomp.Content, *rules.HistoryNote, error) {
	raw, err := rawRequestBody(r)
	if err != nil {
		return nil, nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, nil, problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "тело правила не разобрано")
	}
	var note *rules.HistoryNote
	if rawNote, ok := fields["historyNote"]; ok {
		var decoded rules.HistoryNote
		if err := json.Unmarshal(rawNote, &decoded); err != nil {
			return nil, nil, problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "historyNote не разобрано")
		}
		note = &decoded
		delete(fields, "historyNote")
	}
	content := rulecomp.Content{}
	for key, value := range fields {
		var decoded any
		if err := json.Unmarshal(value, &decoded); err != nil {
			return nil, nil, problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "поле правила не разобрано")
		}
		content[key] = decoded
	}
	return content, note, nil
}

func writeRuleProblem(w http.ResponseWriter, err error) {
	var p *problem.Problem
	if errors.As(err, &p) {
		problem.Write(w, p)
		return
	}
	problem.Write(w, ngp.ToProblem(err))
}

// RulesResetIndex — индекс для сброса правил (X22): системный сеанс, поколение стенда после сброса.
// Пути /test/* состояние стенда в контекст не кладут (WithStandState), поэтому его читает stand;
// nil stand — поколение 0, как у стенда без служебного состояния.
func RulesResetIndex(source IndexSource, system Sessions, stand StandStateReader) func(context.Context) (rulecomp.Index, error) {
	return func(ctx context.Context) (rulecomp.Index, error) {
		if stand != nil {
			state, err := stand.State(ctx)
			if err != nil {
				return nil, err
			}
			ctx = context.WithValue(ctx, standRequestKey{}, newStandRequest(state))
		}
		var idx *index.Index
		err := system.Do(ctx, func(ctx context.Context, session ngp.Session) error {
			var err error
			idx, err = source.Index(ctx, session)
			return err
		})
		if err != nil {
			return nil, err
		}
		return rules.NewIndexAdapter(idx), nil
	}
}

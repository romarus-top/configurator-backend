package rules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/rulecomp"
)

const runIdemPrefix = "ruleRunIdem/"

// runIdemTTL — срок ключа идемпотентности, как у updateRules (ADR-011).
const runIdemTTL = 10 * time.Minute

// Launcher — ручной запуск макроса; *ngp.Conn подходит.
type Launcher interface {
	LaunchMacro(context.Context, string) error
}

// RunRequest — RuleRunRequest контракта.
type RunRequest struct {
	IdempotencyKey string `json:"idempotencyKey"`
}

// RuleFire — ответ runRule (В-149): без трассы NGP шаги только ждут.
type RuleFire struct {
	ID              string     `json:"id"`
	RuleID          string     `json:"ruleId"`
	At              string     `json:"at"`
	By              string     `json:"by"`
	LogOnly         bool       `json:"logOnly"`
	SourceDeviceIDs []string   `json:"sourceDeviceIds"`
	Events          []any      `json:"events"`
	Checks          []any      `json:"checks"`
	Steps           []FireStep `json:"steps"`
	Result          string     `json:"result"`
}

type FireStep struct {
	Path     string         `json:"path"`
	DeviceID *string        `json:"deviceId"`
	Action   map[string]any `json:"action"`
	Label    map[string]any `json:"label"`
	Control  bool           `json:"control"`
	Skip     bool           `json:"skip"`
	State    string         `json:"state"`
	Reason   map[string]any `json:"reason"`
	Note     map[string]any `json:"note"`
	Depth    int            `json:"depth"`
}

type runIdemRecord struct {
	At       time.Time `json:"at"`
	BodyHash string    `json:"bodyHash"`
	Pending  bool      `json:"pending,omitempty"`
	Fire     *RuleFire `json:"fire,omitempty"`
	Revision string    `json:"-"`
}

// LaunchRetryDelay — пауза перед единственным повтором LaunchMacro после INTERNAL (план 3.3, раздел 3.4).
var LaunchRetryDelay = 500 * time.Millisecond

func notRunnable(reason map[string]any) *problem.Problem {
	p := problem.New(http.StatusConflict, problem.CodeNotRunnable, "Правило сейчас не запустить")
	p.Params = map[string]any{"reason": reason}
	return p
}

// Run — runRule (ADR-031, «Ручной запуск»; В-149). Бакенд проверяет, что правило есть, включено,
// в справочнике и годно; NGP запускает и выключенный макрос (П-С-115), поэтому это проверка бакенда.
func (s *Service) Run(ctx context.Context, session ngp.Session, id string, req RunRequest, idx *index.Index) (RuleFire, error) {
	if len(req.IdempotencyKey) < 8 {
		return RuleFire{}, invalidContent("idempotencyKey", "нужен ключ идемпотентности")
	}
	if s.Launcher == nil {
		return RuleFire{}, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "запуск правил не настроен")
	}
	bodyHash := oprec.BodyHash(map[string]any{"ruleId": id, "idempotencyKey": req.IdempotencyKey})
	key := runIdemPrefix + oprec.IdemKey(session.Login, req.IdempotencyKey)
	if fire, done, err := s.runIdemAnswer(ctx, key, bodyHash); done || err != nil {
		return fire, err
	}
	records, macros, err := s.snapshot(ctx, idx)
	if err != nil {
		return RuleFire{}, err
	}
	record, ok := records[id]
	if !ok || macros[id] == nil {
		return RuleFire{}, notFound()
	}
	if reason := runBlock(record, idx); reason != nil {
		return RuleFire{}, notRunnable(reason)
	}
	claim, err := encode(runIdemRecord{At: s.now().UTC(), BodyHash: bodyHash, Pending: true})
	if err != nil {
		return RuleFire{}, err
	}
	commit, err := s.kv.KVCommit(ctx, []ngp.KVRecord{{Key: key, Value: claim}})
	if err != nil {
		return RuleFire{}, err
	}
	if commit.Conflict {
		if fire, done, err := s.runIdemAnswer(ctx, key, bodyHash); done || err != nil {
			return fire, err
		}
		return RuleFire{}, busy()
	}
	revision := revisionOf(commit, key, "")
	if err := s.launch(ctx, id); err != nil {
		_, _ = s.kv.KVCommitBatch(context.WithoutCancel(ctx), nil, []string{key})
		return RuleFire{}, err
	}
	fireID, err := newUUID()
	if err != nil {
		return RuleFire{}, err
	}
	fire := RuleFire{
		ID: fireID, RuleID: id, At: s.now().UTC().Format(time.RFC3339Nano), By: "manual",
		SourceDeviceIDs: []string{}, Events: []any{}, Checks: []any{},
		Steps: fireSteps(record.Content, idx), Result: "waiting",
	}
	if logOnly, _ := record.Content["logOnly"].(bool); logOnly {
		fire.LogOnly = true
	}
	raw, err := encode(runIdemRecord{At: s.now().UTC(), BodyHash: bodyHash, Fire: &fire})
	if err == nil {
		// Запуск уже передан NGP: сбой записи ответа не превращается в отказ, повтор ключа получит 409 BUSY
		// до истечения срока.
		if _, commitErr := s.kv.KVCommit(context.WithoutCancel(ctx), []ngp.KVRecord{{Key: key, Revision: revision, Value: raw}}); commitErr != nil {
			s.Log.Warn("rules: ответ runRule не сохранён для идемпотентности", "rule", id, "error", commitErr)
		}
	}
	return fire, nil
}

// launch — LaunchMacro с одним повтором после INTERNAL: окно m_triggers после создания макроса
// (П-С-116, 26–29 мс на стенде). Второй INTERNAL — 503: отличить окно от пропавшего макроса нельзя.
func (s *Service) launch(ctx context.Context, id string) error {
	err := s.Launcher.LaunchMacro(ctx, id)
	if !errors.Is(err, ngp.ErrLaunchInternal) {
		return launchProblem(err)
	}
	select {
	case <-ctx.Done():
		return ngp.ToProblem(ctx.Err())
	case <-time.After(LaunchRetryDelay):
	}
	err = s.Launcher.LaunchMacro(ctx, id)
	if errors.Is(err, ngp.ErrLaunchInternal) {
		return problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "NGP не принял запуск правила, повторите позже")
	}
	return launchProblem(err)
}

// launchProblem переводит PERMISSION_DENIED от LaunchMacro в 403 с params.right (контракт 0.79.0).
func launchProblem(err error) error {
	if err == nil {
		return nil
	}
	var p *problem.Problem
	if errors.As(err, &p) && p.Code == problem.CodePermissionDenied {
		denied := problem.New(http.StatusForbidden, problem.CodePermissionDenied, "Нет права на запуск правила")
		denied.Params = map[string]any{"right": map[string]any{"class": "macro", "level": "FULL"}}
		return denied
	}
	return err
}

// runIdemAnswer — прежний ответ по ключу (done) или ничего, если ключа нет или срок вышел.
func (s *Service) runIdemAnswer(ctx context.Context, key, bodyHash string) (RuleFire, bool, error) {
	previous, found, err := s.readRunIdem(ctx, key)
	if err != nil || !found || !s.now().Before(previous.At.Add(runIdemTTL)) {
		return RuleFire{}, false, err
	}
	if previous.BodyHash != bodyHash {
		return RuleFire{}, true, problem.IdempotencyKeyReused()
	}
	if previous.Pending || previous.Fire == nil {
		return RuleFire{}, true, busy()
	}
	return *previous.Fire, true, nil
}

func (s *Service) readRunIdem(ctx context.Context, key string) (runIdemRecord, bool, error) {
	rows, err := s.kv.KVGet(ctx, []ngp.KVRecord{{Key: key}}, false)
	if err != nil || len(rows) == 0 || rows[0].Revision == "" {
		return runIdemRecord{}, false, err
	}
	var value runIdemRecord
	if err := json.Unmarshal(rows[0].Value, &value); err != nil {
		return runIdemRecord{}, false, fmt.Errorf("rules: идемпотентность run: %w", err)
	}
	value.Revision = rows[0].Revision
	return value, true, nil
}

// runBlock — причина 409 NOT_RUNNABLE (params.reason, RuleMessage) или nil. Порядок — как у образца
// (../consolem/api/server.js:5550-5552): выключено, вне справочника, негодно.
func runBlock(record Record, idx *index.Index) map[string]any {
	if !record.Enabled {
		return map[string]any{"code": "off", "params": map[string]any{}}
	}
	if idx == nil {
		return nil
	}
	issues := rulecomp.Check(record.Content, true, indexAdapter{idx: idx})
	for _, issue := range issues {
		if issue.Code == problem.CodeNotSupported {
			return issueMessage(issue)
		}
	}
	if len(issues) > 0 {
		return issueMessage(issues[0])
	}
	if reason := presetIssue(record.Content, idx); reason != "" {
		return map[string]any{"code": "preset.missing", "params": map[string]any{"text": reason}}
	}
	return nil
}

func issueMessage(issue rulecomp.Issue) map[string]any {
	if code, _ := issue.Params["code"].(string); code != "" {
		params, ok := issue.Params["params"].(map[string]any)
		if !ok && issue.Params["params"] != nil {
			// params упорядоченной структурой (rulecomp.checkParamIssue): в сообщение — те же поля.
			raw, _ := json.Marshal(issue.Params["params"])
			_ = json.Unmarshal(raw, &params)
		}
		if params == nil {
			params = map[string]any{}
		}
		return map[string]any{"code": code, "params": cloneMap(params)}
	}
	return map[string]any{"code": "rule.invalid", "params": cloneMap(issue.Params)}
}

// fireSteps — шаги ответа, развёрнутые по устройствам цели (В-149): область папки и домена — по
// текущим членам индекса, умеющим действие; итогов исполнения нет — state и result waiting.
func fireSteps(content rulecomp.Content, idx *index.Index) []FireStep {
	out := []FireStep{}
	var walk func(raw any, prefix string, depth int)
	walk = func(raw any, prefix string, depth int) {
		rows, _ := raw.([]any)
		for i, row := range rows {
			step, _ := row.(map[string]any)
			if step == nil {
				continue
			}
			path := strconv.Itoa(i)
			if prefix != "" {
				path = prefix + "." + path
			}
			noTrace := func() map[string]any {
				return map[string]any{"code": "fire.noTrace", "params": map[string]any{}}
			}
			if control, _ := step["control"].(string); control != "" {
				out = append(out, FireStep{Path: path, Control: true, State: "waiting", Depth: depth,
					Label: map[string]any{"code": "ctl." + control, "params": map[string]any{}}, Note: noTrace()})
				for _, branch := range []string{"yes", "no"} {
					if _, ok := step[branch]; ok {
						walk(step[branch], path+"."+branch, depth+1)
					}
				}
				continue
			}
			action := cloneMap(step)
			devices := stepDevices(step, idx)
			if len(devices) == 0 {
				out = append(out, FireStep{Path: path, Action: action, State: "waiting", Depth: depth, Note: noTrace()})
				continue
			}
			for _, device := range devices {
				out = append(out, FireStep{Path: path, DeviceID: &device, Action: cloneMap(step), State: "waiting", Depth: depth, Note: noTrace()})
			}
		}
	}
	walk(content["steps"], "", 0)
	return out
}

// stepDevices — объекты шага-действия: названные объекты, члены папок и объекты домена, у вида
// которых действие есть в справочнике. Системное действие (source) и fromEvent — без устройства.
func stepDevices(step map[string]any, idx *index.Index) []string {
	if source, _ := step["source"].(string); source != "" || idx == nil {
		return nil
	}
	action, _ := step["action"].(string)
	target, _ := step["target"].(map[string]any)
	rows, _ := target["include"].([]any)
	kinds := rulecomp.Catalog().Kinds
	can := func(kind string) bool {
		for _, name := range kinds[kind].RuleActions {
			if name == action {
				return true
			}
		}
		return false
	}
	var out []string
	seen := map[string]bool{}
	add := func(uid string) {
		if !seen[uid] {
			seen[uid] = true
			out = append(out, uid)
		}
	}
	for _, row := range rows {
		m, _ := row.(map[string]any)
		uid, _ := m["uid"].(string)
		area, _ := m["area"].(string)
		var filter index.Filter
		switch area {
		case "":
			if _, err := idx.Get(uid); err == nil {
				add(uid)
			}
			continue
		case "folder":
			filter = index.Filter{FolderID: uid}
		case "domain":
			filter = index.Filter{DomainID: uid}
		default:
			continue
		}
		page, err := idx.List(filter, "", 100000)
		if err != nil {
			continue
		}
		for _, item := range page.Items {
			if can(item.Entry.Kind) {
				add(item.Entry.UID)
			}
		}
	}
	return out
}

// Пакет opplan проверяет план групповой операции до создания записи и вызовов NGP.
package opplan

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"configurator-backend/internal/drvparams"
	"configurator-backend/internal/index"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/unitpatch"
)

// OperationRequest — тело POST /operations.
type OperationRequest struct {
	IdempotencyKey   string                 `json:"idempotencyKey"`
	Items            []OperationItemRequest `json:"items"`
	ExpectedVersions map[string]string      `json:"expectedVersions"`
	Wait             bool                   `json:"wait"`
}

// OperationItemRequest — шаг над одним объектом. RawMessage сохраняет присутствие
// patch/createUnit/move, включая явный null у move.
type OperationItemRequest struct {
	UID        string          `json:"uid"`
	Patch      json.RawMessage `json:"patch,omitempty"`
	Action     *string         `json:"action,omitempty"`
	Params     map[string]any  `json:"params,omitempty"`
	Delete     *bool           `json:"delete,omitempty"`
	Folders    *[]string       `json:"folders,omitempty"`
	CreateUnit json.RawMessage `json:"createUnit,omitempty"`
	Move       json.RawMessage `json:"move,omitempty"`
	// CreateRule — шаг правила (возможность ruleSteps). Бакенд её не объявляет: шаг принимается
	// и отказывает NOT_SUPPORTED, остальные шаги выполняются (К3; Capabilities.features.ruleSteps).
	CreateRule json.RawMessage `json:"createRule,omitempty"`
}

// Source — данные индекса и каталога видов, нужные проверке. Реализация не вызывает NGP.
type Source interface {
	Unit(uid string) (index.Entry, bool)
	Kind(code string) ([]byte, bool)
}

// Factory — сопоставление консольного детектора свойствам factory NGP.
type Factory struct {
	Detector string
	// SubDetector — detector поддетектора AppDataDetector, которого шаг заводит под новым трекером Detector;
	// пусто — детектор одним объектом AVDetector.
	SubDetector string
	// SensitivityProperty — целое свойство чувствительности; пусто — чувствительность не пишется.
	SensitivityProperty string
	// DefaultName — имя, если в createUnit его нет.
	DefaultName string
}

var detectorFactories = map[string]Factory{
	// Стенд П-С-137: пересечение линии — пара объектов, трекер AVDetector SceneDescription под видеоканалом и
	// AppDataDetector CrossOneLine под ним (Ф-10, docs/dev-notes/ngp-ответы-стенд-с1.md, раздел 6;
	// docs/dev-notes/работа/stand_probe_p511lc.out.txt). Свойства чувствительности у CrossOneLine нет.
	// Решение владельца 2026-12-10: новый трекер на каждый детектор, det консоли — трекер, удаление уносит оба.
	"linecross": {Detector: "SceneDescription", SubDetector: "CrossOneLine", DefaultName: "Пересечение линии"},
	// Стенд: MotionDetection в factory AVDetector видеоканала (docs/dev-notes/работа/stand_probe_factory_avdetector.out.txt);
	// у созданного детектора contrastSensitivity (int32, 12 по умолчанию) и sizeSensitivity
	// (docs/dev-notes/работа/stand_p2_motion_props.out.txt). Чувствительность консоли — контрастная:
	// «Sensitivity: Contrast» в документации Axxon One (../consolem/docs/axxon-one-coverage.html:1420).
	"motion": {Detector: "MotionDetection", SensitivityProperty: "contrastSensitivity", DefaultName: "Детектор движения"},
}

// FactoryFor возвращает сопоставление detectorKind с идентификатором и свойствами factory.
func FactoryFor(detectorKind string) (Factory, bool) {
	factory, ok := detectorFactories[detectorKind]
	return factory, ok
}

// CreateUnit — проверенное создание серверного AVDetector.
type CreateUnit struct {
	Kind                string
	DisplayName         string
	Detector            string
	SubDetector         string
	SensitivityProperty string
	Properties          map[string]any
}

// Item — проверенный шаг и снимок его цели.
type Item struct {
	Request OperationItemRequest
	Entry   index.Entry
	Patch   unitpatch.Patch
	Create  *CreateUnit
}

// Plan — проверенный запрос, готовый для записи операции.
type Plan struct {
	Request OperationRequest
	Items   []Item
}

// Validate проверяет весь план до выполнения первого шага.
func Validate(req OperationRequest, source Source, selectMax int) (Plan, *problem.Problem) {
	if len(req.Items) == 0 {
		return Plan{}, validationProblem("items", map[string]any{"keyword": "minItems"})
	}
	folderSteps := 0
	for _, item := range req.Items {
		if item.Folders != nil || patchOnlyFolders(item.Patch) {
			folderSteps++
		}
	}
	if folderSteps > selectMax {
		return Plan{}, validationProblem("items", nil)
	}

	plan := Plan{Request: req, Items: make([]Item, 0, len(req.Items))}
	mergedByUID := map[string]index.Entry{}
	recordStep := map[string]int{}
	for i, request := range req.Items {
		base := fmt.Sprintf("/items/%d", i)
		if actionCount(request) != 1 {
			return Plan{}, validationProblem(base, nil)
		}
		if request.Params != nil && request.Action == nil && len(request.Move) == 0 && request.Delete == nil {
			return Plan{}, validationProblem(base+"/params", map[string]any{"keyword": "additionalProperties"})
		}
		if request.Delete != nil && !*request.Delete {
			return Plan{}, validationProblem(base+"/delete", map[string]any{"keyword": "enum"})
		}
		entry, ok := source.Unit(request.UID)
		if !ok {
			return Plan{}, validationProblem(base+"/uid", map[string]any{
				"keyword": "x-ref", "targetId": request.UID,
			})
		}
		item := Item{Request: request, Entry: entry}
		if len(request.CreateUnit) > 0 {
			created, validation := validateCreateUnit(request.CreateUnit, base+"/createUnit")
			if validation != nil {
				return Plan{}, validation
			}
			item.Create = created
		}
		if request.Folders != nil {
			if problem := validateFolders(*request.Folders, entry, base, request.UID, source); problem != nil {
				return Plan{}, problem
			}
		}
		if len(request.Patch) > 0 {
			patchFolders, hasFolders := foldersFromPatch(request.Patch)
			if hasFolders {
				if problem := validateFolders(patchFolders, entry, base+"/patch", request.UID, source); problem != nil {
					return Plan{}, problem
				}
			}
			kindJSON, ok := source.Kind(entry.Kind)
			if !ok {
				return Plan{}, problem.New(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Вид объекта не пишется")
			}
			writable := kinds.Writable(entry.Kind)
			if len(writable) > 0 && hasFolders {
				writable = append(writable, "folders")
			}
			current := entry
			if previous, ok := mergedByUID[request.UID]; ok {
				current = previous
			}
			body := request.Patch
			if entry.Kind == "camera" {
				// Поля драйвера (drv.*) схема вида не перечисляет; пределы и readonly NGP проверяет шаг
				// по свежему чтению под сессией операции (opstep, execPatch): план строится без NGP.
				body, _ = drvparams.SplitBody(request.Patch)
			}
			patch, validation := unitpatch.Validate(kindJSON, writable, nil, current.Properties, body, refLookup{source: source})
			if validation != nil {
				return Plan{}, requestProblem(validation, base+"/patch", request.UID)
			}
			item.Patch = patch
			merged, _ := unitpatch.Merge(current, patch)
			mergedByUID[request.UID] = merged
			if unitpatch.HasRecording(patch) {
				recordStep[request.UID] = i
			}
		}
		plan.Items = append(plan.Items, item)
	}
	for uid, step := range recordStep {
		if validation := unitpatch.ValidateRecording(mergedByUID[uid], source); validation != nil {
			return Plan{}, requestProblem(validation, fmt.Sprintf("/items/%d/patch", step), uid)
		}
	}
	return plan, nil
}

func validateCreateUnit(raw json.RawMessage, base string) (*CreateUnit, *problem.Problem) {
	var body struct {
		Kind       string         `json:"kind"`
		Name       string         `json:"name"`
		Properties map[string]any `json:"properties"`
	}
	if json.Unmarshal(raw, &body) != nil || body.Kind == "" || body.Properties == nil {
		return nil, validationProblem(base, map[string]any{"keyword": "required"})
	}
	if body.Kind == "volume" {
		name := body.Name
		if name == "" {
			name = "Том"
		}
		return &CreateUnit{Kind: body.Kind, DisplayName: name, Properties: body.Properties}, nil
	}
	if body.Kind != "det" {
		return nil, validationProblem(base+"/kind", map[string]any{"keyword": "enum"})
	}
	detectorKind, _ := body.Properties["detectorKind"].(string)
	factory, ok := FactoryFor(detectorKind)
	if !ok {
		return nil, validationProblem(base+"/properties/detectorKind", map[string]any{"keyword": "enum"})
	}
	name := body.Name
	if name == "" {
		name = factory.DefaultName
	}
	return &CreateUnit{
		Kind: body.Kind, DisplayName: name, Detector: factory.Detector, SubDetector: factory.SubDetector,
		SensitivityProperty: factory.SensitivityProperty, Properties: body.Properties,
	}, nil
}

func actionCount(item OperationItemRequest) int {
	count := 0
	if len(item.Patch) > 0 {
		count++
	}
	if item.Action != nil {
		count++
	}
	if item.Delete != nil {
		count++
	}
	if item.Folders != nil {
		count++
	}
	if len(item.CreateUnit) > 0 {
		count++
	}
	if len(item.Move) > 0 {
		count++
	}
	if len(item.CreateRule) > 0 {
		count++
	}
	return count
}

func patchOnlyFolders(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) != nil || len(object) == 0 {
		return false
	}
	for name := range object {
		if name != "folders" {
			return false
		}
	}
	_, ok := object["folders"]
	return ok
}

func foldersFromPatch(raw json.RawMessage) ([]string, bool) {
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) != nil {
		return nil, false
	}
	value, ok := object["folders"]
	if !ok {
		return nil, false
	}
	var folders []string
	if json.Unmarshal(value, &folders) != nil {
		return nil, false
	}
	return folders, true
}

func validateFolders(folders []string, entry index.Entry, base, targetID string, source Source) *problem.Problem {
	for i, uid := range folders {
		folder, ok := source.Unit(uid)
		if ok && folder.Kind == "folder" && folder.DomainID == entry.DomainID {
			continue
		}
		return validationProblem(base+"/folders/"+strconv.Itoa(i), map[string]any{
			"keyword": "x-ref", "targetId": targetID,
		})
	}
	return nil
}

func requestProblem(validation *problem.Problem, base, targetID string) *problem.Problem {
	validation.Field = base + validation.Field
	if validation.Params == nil {
		validation.Params = map[string]any{}
	}
	validation.Params["targetId"] = targetID
	for i := range validation.Errors {
		validation.Errors[i].Field = base + validation.Errors[i].Field
	}
	return validation
}

func validationProblem(field string, params map[string]any) *problem.Problem {
	result := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "план операции не прошёл проверку")
	result.Field = field
	result.Params = params
	result.Errors = []problem.ProblemError{{Code: problem.CodeValidationFailed, Field: field, Params: params}}
	return result
}

type refLookup struct {
	source Source
}

func (l refLookup) Exists(uid string, ref unitpatch.Ref) bool {
	entry, ok := l.source.Unit(uid)
	if !ok {
		return false
	}
	if slices.Contains(ref.Kinds, entry.Kind) {
		return true
	}
	for _, profile := range kinds.Implements(entry.Kind) {
		if slices.Contains(ref.Implements, profile) {
			return true
		}
	}
	return len(ref.Kinds) == 0 && len(ref.Implements) == 0
}

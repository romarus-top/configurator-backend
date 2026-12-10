package opplan_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"configurator-backend/internal/index"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/opplan"
)

const (
	cameraUID = "camera-1"
	otherUID  = "camera-2"
	domainID  = "domain-1"
	folderUID = "folder-1"
	alienUID  = "folder-alien"
)

const testCameraKind = `{
  "kind":"camera",
  "schema":{
    "type":"object",
    "additionalProperties":false,
    "properties":{
      "short":{"type":"string"}
    }
  }
}`

type fakeSource struct {
	units map[string]index.Entry
}

func (s fakeSource) Unit(uid string) (index.Entry, bool) {
	entry, ok := s.units[uid]
	return entry, ok
}

func (s fakeSource) Kind(code string) ([]byte, bool) {
	return kinds.Default().Kind(code)
}

func planSource() fakeSource {
	return fakeSource{units: map[string]index.Entry{
		cameraUID: {UID: cameraUID, Kind: "camera", DomainID: domainID, Properties: map[string]any{}},
		otherUID:  {UID: otherUID, Kind: "camera", DomainID: domainID, Properties: map[string]any{}},
		folderUID: {UID: folderUID, Kind: "folder", DomainID: domainID, Properties: map[string]any{}},
		alienUID:  {UID: alienUID, Kind: "folder", DomainID: "domain-2", Properties: map[string]any{}},
	}}
}

func raw(t *testing.T, value any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func folders(ids ...string) *[]string {
	return &ids
}

func request(items ...opplan.OperationItemRequest) opplan.OperationRequest {
	return opplan.OperationRequest{
		IdempotencyKey: "test-key-123",
		Items:          items,
		ExpectedVersions: map[string]string{
			cameraUID: "1",
			otherUID:  "1",
			"missing": "1",
		},
	}
}

func TestValidateRejectsHardwarePlanCases(t *testing.T) {
	tests := []struct {
		name        string
		items       []opplan.OperationItemRequest
		wantField   string
		wantTarget  string
		wantKeyword string
	}{
		{
			name: "step with two actions",
			items: []opplan.OperationItemRequest{{
				UID: cameraUID, Patch: raw(t, map[string]any{"name": "x"}), Folders: folders(),
			}},
			wantField: "/items/0",
		},
		{
			name:      "empty step",
			items:     []opplan.OperationItemRequest{{UID: cameraUID}},
			wantField: "/items/0",
		},
		{
			name: "missing unit in second step",
			items: []opplan.OperationItemRequest{
				{UID: cameraUID, Folders: folders(folderUID)},
				{UID: "missing", Folders: folders(folderUID)},
			},
			wantField: "/items/1/uid", wantTarget: "missing", wantKeyword: "x-ref",
		},
		{
			name:        "alien folder",
			items:       []opplan.OperationItemRequest{{UID: cameraUID, Folders: folders(alienUID)}},
			wantField:   "/items/0/folders/0",
			wantTarget:  cameraUID,
			wantKeyword: "x-ref",
		},
		{
			name: "alien folder in patch",
			items: []opplan.OperationItemRequest{{
				UID: cameraUID, Patch: raw(t, map[string]any{"folders": []string{alienUID}}),
			}},
			wantField: "/items/0/patch/folders/0", wantTarget: cameraUID, wantKeyword: "x-ref",
		},
		{
			name: "alien folder rejects whole plan at second step",
			items: []opplan.OperationItemRequest{
				{UID: otherUID, Folders: folders(folderUID)},
				{UID: cameraUID, Folders: folders(folderUID, alienUID)},
			},
			wantField: "/items/1/folders/1", wantTarget: cameraUID, wantKeyword: "x-ref",
		},
		{
			name: "unitpatch property error gets request pointer",
			items: []opplan.OperationItemRequest{{
				UID: cameraUID, Patch: raw(t, map[string]any{"properties": map[string]any{"short": 12}}),
			}},
			wantField: "/items/0/patch/properties/short", wantTarget: cameraUID, wantKeyword: "type",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			plan, problem := opplan.Validate(request(test.items...), planSource(), 10)
			if problem == nil {
				t.Fatalf("план прошёл проверку: %+v", plan)
			}
			if problem.Status != 422 || problem.Code != problemCodeValidation || problem.Field != test.wantField {
				t.Fatalf("Problem = %+v, ожидали 422 VALIDATION_FAILED field=%q", problem, test.wantField)
			}
			if got := fmt.Sprint(problem.Params["targetId"]); got != test.wantTarget && test.wantTarget != "" {
				t.Fatalf("targetId = %q, ожидали %q", got, test.wantTarget)
			}
			if test.wantTarget == "" && problem.Params["targetId"] != nil {
				t.Fatalf("неожиданный targetId: %v", problem.Params)
			}
			if got := fmt.Sprint(problem.Params["keyword"]); got != test.wantKeyword && test.wantKeyword != "" {
				t.Fatalf("keyword = %q, ожидали %q", got, test.wantKeyword)
			}
		})
	}
}

const problemCodeValidation = "VALIDATION_FAILED"

func TestValidateEmptyPlan(t *testing.T) {
	_, problem := opplan.Validate(request(), planSource(), 10)
	if problem == nil || problem.Code != problemCodeValidation || problem.Field != "items" || problem.Params["keyword"] != "minItems" {
		t.Fatalf("пустой план = %+v", problem)
	}
}

func TestValidateFolderStepsSelectMax(t *testing.T) {
	for _, test := range []struct {
		name  string
		items []opplan.OperationItemRequest
	}{
		{
			name: "folders",
			items: []opplan.OperationItemRequest{
				{UID: cameraUID, Folders: folders(folderUID)},
				{UID: cameraUID, Folders: folders(folderUID)},
				{UID: cameraUID, Folders: folders(folderUID)},
			},
		},
		{
			name: "patch only folders",
			items: []opplan.OperationItemRequest{
				{UID: cameraUID, Patch: raw(t, map[string]any{"folders": []string{folderUID}})},
				{UID: cameraUID, Patch: raw(t, map[string]any{"folders": []string{folderUID}})},
				{UID: cameraUID, Patch: raw(t, map[string]any{"folders": []string{folderUID}})},
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, problem := opplan.Validate(request(test.items...), planSource(), 2)
			if problem == nil || problem.Code != problemCodeValidation || problem.Field != "items" {
				t.Fatalf("selectMax Problem = %+v", problem)
			}
		})
	}
}

func TestValidateNonFolderPatchesHaveNoSelectMax(t *testing.T) {
	plan, problem := opplan.Validate(request(
		opplan.OperationItemRequest{UID: cameraUID, Patch: raw(t, map[string]any{"name": "Имя 0"})},
		opplan.OperationItemRequest{UID: cameraUID, Patch: raw(t, map[string]any{"name": "Имя 1"})},
		opplan.OperationItemRequest{UID: cameraUID, Patch: raw(t, map[string]any{"name": "Имя 2"})},
	), planSource(), 2)
	if problem != nil {
		t.Fatalf("обычные patch получили предел папок: %+v", problem)
	}
	if len(plan.Items) != 3 || plan.Items[0].Entry.UID != cameraUID || plan.Items[0].Patch.Name == nil || *plan.Items[0].Patch.Name != "Имя 0" {
		t.Fatalf("разобранный план = %+v", plan)
	}
}
func TestValidateCreateUnitFactoryMapping(t *testing.T) {
	plan, validation := opplan.Validate(request(opplan.OperationItemRequest{
		UID: cameraUID,
		CreateUnit: raw(t, map[string]any{
			"kind":       "det",
			"properties": map[string]any{"detectorKind": "linecross", "sensitivity": 12},
		}),
	}), planSource(), 10)
	if validation != nil {
		t.Fatalf("известная factory отклонена: %+v", validation)
	}
	created := plan.Items[0].Create
	// Стенд П-С-137: пересечение линии — трекер SceneDescription и поддетектор CrossOneLine, без чувствительности.
	if created == nil || created.Detector != "SceneDescription" || created.SubDetector != "CrossOneLine" || created.SensitivityProperty != "" ||
		created.DisplayName != "Пересечение линии" {
		t.Fatalf("сопоставление factory = %+v", created)
	}
}

// Р-П0-4: на стенде factory AVDetector видеоканала знает MotionDetection, а не linecross;
// чувствительность MotionDetection — contrastSensitivity (docs/dev-notes/приёмка-С-находки.md, волна П2).
func TestValidateCreateUnitMotionFactory(t *testing.T) {
	plan, validation := opplan.Validate(request(opplan.OperationItemRequest{
		UID: cameraUID,
		CreateUnit: raw(t, map[string]any{
			"kind":       "det",
			"properties": map[string]any{"detectorKind": "motion", "sensitivity": 12},
		}),
	}), planSource(), 10)
	if validation != nil {
		t.Fatalf("motion отклонён: %+v", validation)
	}
	created := plan.Items[0].Create
	if created == nil || created.Detector != "MotionDetection" || created.SensitivityProperty != "contrastSensitivity" ||
		created.DisplayName != "Детектор движения" {
		t.Fatalf("сопоставление factory motion = %+v", created)
	}
}

func TestValidateCreateUnitUnknownFactory(t *testing.T) {
	_, validation := opplan.Validate(request(opplan.OperationItemRequest{
		UID: cameraUID,
		CreateUnit: raw(t, map[string]any{
			"kind":       "det",
			"properties": map[string]any{"detectorKind": "unknown"},
		}),
	}), planSource(), 10)
	if validation == nil || validation.Code != problemCodeValidation ||
		validation.Field != "/items/0/createUnit/properties/detectorKind" || validation.Params["keyword"] != "enum" {
		t.Fatalf("неизвестная factory = %+v", validation)
	}
}

func TestValidateMixedPatchDoesNotCountAsFolderOnly(t *testing.T) {
	_, problem := opplan.Validate(request(
		opplan.OperationItemRequest{UID: cameraUID, Patch: raw(t, map[string]any{"name": "0", "folders": []string{folderUID}})},
		opplan.OperationItemRequest{UID: cameraUID, Patch: raw(t, map[string]any{"name": "1", "folders": []string{folderUID}})},
		opplan.OperationItemRequest{UID: cameraUID, Patch: raw(t, map[string]any{"name": "2", "folders": []string{folderUID}})},
	), planSource(), 2)
	if problem != nil {
		t.Fatalf("смешанный patch ошибочно посчитан шагом только папок: %+v", problem)
	}
}

func TestPatchRecordPlanValidatedWhole(t *testing.T) {
	const (
		primary = "50000001-0000-4000-8000-000000000001"
		extra   = "50000001-0000-4000-8000-000000000002"
	)
	source := planSource()
	camera := source.units[cameraUID]
	camera.Properties = map[string]any{"archiveId": primary, "recordMode": "always", "stream": "main"}
	source.units[cameraUID] = camera
	source.units[primary] = index.Entry{UID: primary, Kind: "archive.local"}
	source.units[extra] = index.Entry{UID: extra, Kind: "archive.local"}
	step := func(properties map[string]any) opplan.OperationItemRequest {
		return opplan.OperationItemRequest{UID: cameraUID, Patch: raw(t, map[string]any{"properties": properties})}
	}
	_, validation := opplan.Validate(request(
		step(map[string]any{"extraArchives": []any{map[string]any{"archiveId": extra, "recordMode": "always", "stream": "main"}}}),
		step(map[string]any{"recordMode": "replica"}),
		step(map[string]any{"replicaFrom": extra}),
	), source, 10)
	if validation != nil {
		t.Fatalf("итоговый план с поздним replicaFrom отклонён: %+v", validation)
	}

	_, validation = opplan.Validate(request(step(map[string]any{
		"recordMode": "replica", "replicaFrom": primary,
	})), source, 10)
	if validation == nil || validation.Field != "/items/0/patch/properties/replicaFrom" {
		t.Fatalf("самоссылка итоговой записи: %+v", validation)
	}
}

package unitpatch

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/kinds"
	"github.com/romarus-top/configurator-backend/internal/problem"
)

type testLookup struct {
	exists bool
	uid    string
	ref    Ref
}

func (l *testLookup) Exists(uid string, ref Ref) bool {
	l.uid = uid
	l.ref = ref
	return l.exists
}

func kindSchema(t *testing.T, code string) []byte {
	t.Helper()
	raw, ok := kinds.Default().Kind(code)
	if !ok {
		t.Fatalf("нет вида %q", code)
	}
	return raw
}

func checkProblem(t *testing.T, got *problem.Problem, code, field, keyword string) {
	t.Helper()
	if got == nil {
		t.Fatal("ошибка не возвращена")
	}
	if got.Status != 422 || got.Code != code || got.Field != field {
		t.Fatalf("Problem = status %d, code %q, field %q; ожидалось 422, %q, %q", got.Status, got.Code, got.Field, code, field)
	}
	if keyword != "" && got.Params["keyword"] != keyword {
		t.Fatalf("params.keyword = %#v; ожидалось %q", got.Params["keyword"], keyword)
	}
	if len(got.Errors) != 1 {
		t.Fatalf("len(errors) = %d; ожидалась одна запись", len(got.Errors))
	}
	first := got.Errors[0]
	if first.Code != got.Code || first.Field != got.Field {
		t.Fatalf("errors[0] = %#v; должна повторять code и field", first)
	}
	if keyword != "" && first.Params["keyword"] != keyword {
		t.Fatalf("errors[0].params.keyword = %#v; ожидалось %q", first.Params["keyword"], keyword)
	}
}

func TestValidateReferenceCases(t *testing.T) {
	tests := []struct {
		name     string
		kind     string
		writable []string
		body     string
		code     string
		field    string
		keyword  string
	}{
		{name: "пустое имя", kind: "camera", writable: []string{"name"}, body: `{"name":""}`, code: "NAME_REQUIRED", field: "/name"},
		{name: "имя из пробелов", kind: "camera", writable: []string{"name"}, body: `{"name":"  \t\n"}`, code: "NAME_REQUIRED", field: "/name"},
		{name: "тип имени", kind: "camera", writable: []string{"name"}, body: `{"name":7}`, code: problem.CodeValidationFailed, field: "/name", keyword: "type"},
		{name: "неизвестный ключ UnitPatch", kind: "camera", body: `{"parentId":"x"}`, code: problem.CodeValidationFailed, field: "/parentId", keyword: "additionalProperties"},
		{name: "чужое свойство камеры", kind: "camera", body: `{"properties":{"colour":"red"}}`, code: problem.CodeValidationFailed, field: "/properties/colour", keyword: "additionalProperties"},
		{name: "свойство другого вида", kind: "camera", body: `{"properties":{"words":["чек"]}}`, code: problem.CodeValidationFailed, field: "/properties/words", keyword: "additionalProperties"},
		{name: "строка вместо числа", kind: "camera", body: `{"properties":{"port":"80"}}`, code: problem.CodeValidationFailed, field: "/properties/port", keyword: "type"},
		{name: "дробь вместо integer", kind: "camera", body: `{"properties":{"port":80.5}}`, code: problem.CodeValidationFailed, field: "/properties/port", keyword: "type"},
		{name: "минимум раньше writable", kind: "camera", body: `{"properties":{"port":-1}}`, code: problem.CodeValidationFailed, field: "/properties/port", keyword: "minimum"},
		{name: "максимум раньше writable", kind: "camera", body: `{"properties":{"port":65536}}`, code: problem.CodeValidationFailed, field: "/properties/port", keyword: "maximum"},
		{name: "enum readOnly камеры", kind: "camera", body: `{"properties":{"recordMode":"forever"}}`, code: problem.CodeValidationFailed, field: "/properties/recordMode", keyword: "readOnly"},
		{name: "readOnly камеры null", kind: "camera", body: `{"properties":{"codec":null}}`, code: problem.CodeValidationFailed, field: "/properties/codec", keyword: "readOnly"},
		{name: "readOnly сервера null раньше NOT_SUPPORTED", kind: "server", body: `{"properties":{"allocated":null}}`, code: problem.CodeValidationFailed, field: "/properties/allocated", keyword: "readOnly"},
		{name: "readOnly тома null", kind: "volume", body: `{"properties":{"state":null}}`, code: problem.CodeValidationFailed, field: "/properties/state", keyword: "readOnly"},
		{name: "readOnly потока null", kind: "stream", body: `{"properties":{"streamId":null}}`, code: problem.CodeValidationFailed, field: "/properties/streamId", keyword: "readOnly"},
		{name: "поле камеры вне writable", kind: "camera", writable: []string{"name"}, body: `{"properties":{"enabled":true}}`, code: problem.CodeNotSupported, field: "/properties/enabled"},
		{name: "имя сервера вне writable", kind: "server", body: `{"name":"Новый"}`, code: problem.CodeNotSupported, field: "/name"},
		{name: "папки вне writable", kind: "camera", writable: []string{"name"}, body: `{"folders":["a"]}`, code: problem.CodeNotSupported, field: "/folders"},
		{name: "свойство тома вне writable", kind: "volume", body: `{"properties":{"password":"x"}}`, code: problem.CodeNotSupported, field: "/properties/password"},
		{name: "свойство потока вне writable", kind: "stream", body: `{"properties":{"res":"1920x1080"}}`, code: problem.CodeNotSupported, field: "/properties/res"},
		{name: "тип properties", kind: "camera", body: `{"properties":[]}`, code: problem.CodeValidationFailed, field: "/properties", keyword: "type"},
		{name: "тип folders", kind: "camera", body: `{"folders":"a"}`, code: problem.CodeValidationFailed, field: "/folders", keyword: "type"},
		{name: "тип элемента folders", kind: "camera", body: `{"folders":[1]}`, code: problem.CodeValidationFailed, field: "/folders/0", keyword: "type"},
		{name: "null name запрещён", kind: "camera", body: `{"name":null}`, code: problem.CodeValidationFailed, field: "/name", keyword: "type"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, got := Validate(kindSchema(t, tt.kind), tt.writable, nil, nil, []byte(tt.body), &testLookup{exists: true})
			checkProblem(t, got, tt.code, tt.field, tt.keyword)
			if p.Name != nil || p.Folders != nil || p.Properties != nil || p.PasswordSet {
				t.Fatalf("Patch при ошибке должен быть пустым: %#v", p)
			}
		})
	}
}

func TestValidateSchemaKeywords(t *testing.T) {
	raw := []byte(`{"kind":"test","schema":{"type":"object","additionalProperties":false,"properties":{
		"choice":{"type":"string","enum":["one","two"]},
		"nested":{"type":"object","additionalProperties":false,"required":["keep"],"properties":{"keep":{"type":"string"},"n":{"type":"integer"}}},
		"list":{"type":"array","minItems":2,"items":{"type":"object","required":["ok"],"additionalProperties":false,"properties":{"ok":{"type":"boolean"}}}},
		"id":{"type":"string","format":"uuid"},
		"resolution":{"type":"string","pattern":"^[0-9]+x[0-9]+$"},
		"short":{"type":"string","minLength":2,"maxLength":3}
	}}}`)
	writable := []string{"choice", "nested", "list", "id", "resolution", "short"}
	tests := []struct {
		body    string
		field   string
		keyword string
	}{
		{`{"properties":{"choice":"three"}}`, "/properties/choice", "enum"},
		{`{"properties":{"nested":{"other":1}}}`, "/properties/nested/other", "additionalProperties"},
		{`{"properties":{"nested":{"n":"1"}}}`, "/properties/nested/n", "type"},
		{`{"properties":{"list":[]}}`, "/properties/list", "minItems"},
		{`{"properties":{"list":[{},{}]}}`, "/properties/list/0", "required"},
		{`{"properties":{"list":[{"ok":true},{"ok":true,"bad":1}]}}`, "/properties/list/1/bad", "additionalProperties"},
		{`{"properties":{"id":"not-uuid"}}`, "/properties/id", "format"},
		{`{"properties":{"resolution":"1920*1080"}}`, "/properties/resolution", "pattern"},
		{`{"properties":{"short":"я"}}`, "/properties/short", "minLength"},
		{`{"properties":{"short":"четыре"}}`, "/properties/short", "maxLength"},
	}
	for _, tt := range tests {
		t.Run(tt.keyword+tt.field, func(t *testing.T) {
			_, got := Validate(raw, writable, nil, nil, []byte(tt.body), &testLookup{exists: true})
			checkProblem(t, got, problem.CodeValidationFailed, tt.field, tt.keyword)
		})
	}

	t.Run("merge patch не требует отсутствующие required вложенного объекта", func(t *testing.T) {
		_, got := Validate(raw, writable, nil, nil, []byte(`{"properties":{"nested":{"n":1}}}`), &testLookup{exists: true})
		if got != nil {
			t.Fatalf("частичная правка вложенного объекта отклонена: %v", got)
		}
	})
}

func TestValidateAcceptsSchemaTypesAndFormats(t *testing.T) {
	raw := []byte(`{"schema":{"type":"object","additionalProperties":false,"properties":{
		"nullable":{"type":["string","null"]},
		"number":{"type":"number"},
		"integer":{"type":"integer"},
		"flag":{"type":"boolean"},
		"object":{"type":"object"},
		"array":{"type":"array"},
		"at":{"type":"string","format":"date-time"}
	}}}`)
	writable := []string{"nullable", "number", "integer", "flag", "object", "array", "at"}
	body := []byte(`{"properties":{"nullable":null,"number":1.5,"integer":2,"flag":true,"object":{},"array":[],"at":"2026-11-15T12:00:00Z"}}`)
	if _, got := Validate(raw, writable, nil, nil, body, &testLookup{exists: true}); got != nil {
		t.Fatalf("допустимые типы отклонены: %v", got)
	}
	_, got := Validate(raw, writable, nil, nil, []byte(`{"properties":{"at":"15.11.2026"}}`), &testLookup{exists: true})
	checkProblem(t, got, problem.CodeValidationFailed, "/properties/at", "format")
}

func TestValidateRejectsMalformedKindSchema(t *testing.T) {
	_, got := Validate([]byte(`{"schema":{"type":{}}}`), nil, nil, nil, []byte(`{}`), &testLookup{exists: true})
	checkProblem(t, got, problem.CodeValidationFailed, "", "type")
}

func TestValidateUnsupportedFeaturesPrecedeReadOnly(t *testing.T) {
	tests := []struct {
		feature string
		kind    string
		field   string
		body    string
	}{
		{feature: "serverRoles", kind: "server", field: "/properties/role", body: `{"properties":{"role":"standby"}}`},
		{feature: "serverNetwork", kind: "server", field: "/properties/dns", body: `{"properties":{"dns":"10.0.0.53"}}`},
		{feature: "archiveEncryption", kind: "archive.local", field: "/properties/encrypted", body: `{"properties":{"encrypted":true}}`},
	}
	for _, tt := range tests {
		t.Run(tt.feature, func(t *testing.T) {
			_, got := Validate(kindSchema(t, tt.kind), nil, nil, nil, []byte(tt.body), &testLookup{exists: true})
			checkProblem(t, got, problem.CodeNotSupported, tt.field, "")
			if got.Params != nil {
				t.Fatalf("у NOT_SUPPORTED не должно быть params: %#v", got.Params)
			}

			_, got = Validate(kindSchema(t, tt.kind), nil, []string{tt.feature}, nil, []byte(tt.body), &testLookup{exists: true})
			checkProblem(t, got, problem.CodeValidationFailed, tt.field, "readOnly")
		})
	}
}

func TestValidateImmutableComparesCurrentValue(t *testing.T) {
	current := map[string]any{"mac": "00:01"}
	tests := []struct {
		name    string
		body    string
		code    string
		keyword string
	}{
		{name: "другое значение", body: `{"properties":{"mac":"00:02"}}`, code: problem.CodeValidationFailed, keyword: "x-immutable"},
		{name: "null при заданном", body: `{"properties":{"mac":null}}`, code: problem.CodeValidationFailed, keyword: "x-immutable"},
		{name: "тип после immutable", body: `{"properties":{"mac":7}}`, code: problem.CodeValidationFailed, keyword: "x-immutable"},
		{name: "то же значение доходит до writable", body: `{"properties":{"mac":"00:01"}}`, code: problem.CodeNotSupported},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, got := Validate(kindSchema(t, "camera"), kinds.Writable("camera"), nil, current, []byte(tt.body), &testLookup{exists: true})
			checkProblem(t, got, tt.code, "/properties/mac", tt.keyword)
		})
	}
}

func TestValidateReadOnlyPrecedesImmutable(t *testing.T) {
	current := map[string]any{"configMode": "current"}
	_, got := Validate(kindSchema(t, "camera"), kinds.Writable("camera"), nil, current, []byte(`{"properties":{"configMode":"current"}}`), &testLookup{exists: true})
	checkProblem(t, got, problem.CodeValidationFailed, "/properties/configMode", "readOnly")
}

func TestValidateImmutableNestedValue(t *testing.T) {
	raw := []byte(`{"schema":{"type":"object","additionalProperties":false,"properties":{
		"outer":{"type":"object","additionalProperties":false,"properties":{"serial":{"type":"string","x-immutable":true}}}
	}}}`)
	current := map[string]any{"outer": map[string]any{"serial": "A-1"}}
	_, got := Validate(raw, []string{"outer"}, nil, current, []byte(`{"properties":{"outer":{"serial":"A-2"}}}`), &testLookup{exists: true})
	checkProblem(t, got, problem.CodeValidationFailed, "/properties/outer/serial", "x-immutable")
	if _, got := Validate(raw, []string{"outer"}, nil, current, []byte(`{"properties":{"outer":{"serial":"A-1"}}}`), &testLookup{exists: true}); got != nil {
		t.Fatalf("прежнее вложенное значение отклонено: %v", got)
	}
}

func TestValidateNullDeletesWritableProperty(t *testing.T) {
	p, got := Validate(kindSchema(t, "camera"), kinds.Writable("camera"), nil, nil, []byte(`{"properties":{"identifier":null}}`), &testLookup{exists: true})
	if got != nil {
		t.Fatalf("null должен удалять свойство: %v", got)
	}
	value, ok := p.Properties["identifier"]
	if !ok || value != nil {
		t.Fatalf("identifier = %#v, %v; ожидался явный null", value, ok)
	}
}

func TestValidateArchiveReference(t *testing.T) {
	lookup := &testLookup{}
	body := []byte(`{"properties":{"archiveId":"50009999-0000-4000-8000-000000000000"}}`)
	_, got := Validate(kindSchema(t, "camera"), kinds.Writable("camera"), nil, nil, body, lookup)
	checkProblem(t, got, problem.CodeValidationFailed, "/properties/archiveId", "x-ref")
	if lookup.uid != "50009999-0000-4000-8000-000000000000" || len(lookup.ref.Implements) != 1 || lookup.ref.Implements[0] != "vms.archive/1" {
		t.Fatalf("запрос ссылки = uid %q, ref %#v", lookup.uid, lookup.ref)
	}

	lookup.exists = true
	writable := append(kinds.Writable("camera"), "archiveId")
	if _, got := Validate(kindSchema(t, "camera"), writable, nil, nil, body, lookup); got != nil {
		t.Fatalf("существующая ссылка отклонена: %v", got)
	}
	if _, got := Validate(kindSchema(t, "camera"), writable, nil, nil, []byte(`{"properties":{"archiveId":null}}`), lookup); got != nil {
		t.Fatalf("null не должен искать объект: %v", got)
	}
}

func TestValidatePasswordSeparated(t *testing.T) {
	p, got := Validate(kindSchema(t, "camera"), kinds.Writable("camera"), nil, nil, []byte(`{"name":"Камера","properties":{"login":"admin","password":"s3cret"}}`), &testLookup{exists: true})
	if got != nil {
		t.Fatalf("правильная правка отклонена: %v", got)
	}
	if p.Name == nil || *p.Name != "Камера" || p.Properties["login"] != "admin" {
		t.Fatalf("разобранная правка = %#v", p)
	}
	if _, ok := p.Properties["password"]; ok {
		t.Fatal("пароль остался в обычных свойствах")
	}
	if !p.PasswordSet || p.Password == nil || *p.Password != "s3cret" {
		t.Fatalf("пароль не вынесен отдельно: %#v", p)
	}

	p, got = Validate(kindSchema(t, "camera"), kinds.Writable("camera"), nil, nil, []byte(`{"properties":{"password":null}}`), &testLookup{exists: true})
	if got != nil || !p.PasswordSet || p.Password != nil {
		t.Fatalf("снятие пароля = %#v, %v", p, got)
	}
}

func TestValidatePasswordErrorDoesNotLeakValue(t *testing.T) {
	const secret = "s3cret-not-in-error"
	_, got := Validate(kindSchema(t, "camera"), kinds.Writable("camera"), nil, nil, []byte(`{"properties":{"password":["`+secret+`"]}}`), &testLookup{exists: true})
	checkProblem(t, got, problem.CodeValidationFailed, "/properties/password", "type")
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), secret) {
		t.Fatalf("значение пароля попало в ошибку: %s", encoded)
	}
}

func TestValidateRejectsMalformedBody(t *testing.T) {
	for _, body := range []string{`{`, `{} {}`, `[]`, `null`} {
		t.Run(body, func(t *testing.T) {
			_, got := Validate(kindSchema(t, "camera"), kinds.Writable("camera"), nil, nil, []byte(body), &testLookup{exists: true})
			checkProblem(t, got, problem.CodeValidationFailed, "", "type")
		})
	}
}

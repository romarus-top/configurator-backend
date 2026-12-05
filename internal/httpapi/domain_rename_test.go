package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func domainUnit(t *testing.T, e *edgeEnv) edgeUnit {
	t.Helper()
	for _, unit := range e.units(t) {
		if unit.Kind == "domain" {
			return unit
		}
	}
	t.Fatal("в индексе нет домена")
	return edgeUnit{}
}

func patchDomainProblem(t *testing.T, e *edgeEnv, body string) (int, map[string]any) {
	t.Helper()
	rec := patchEdgeResponse(e, domainUnit(t, e), body)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// План 3.1, раздел 3.4: шаг patch с ChangeConfig.changed display_name; бакенд обрезает пробелы.
func TestDomainRenameDisplayName(t *testing.T) {
	e := newEdgeEnv(t, nil)
	before := domainUnit(t, e)
	if w := strings.Join(before.Writable, ","); w != "name" {
		t.Fatalf("writable домена: %q", w)
	}
	rec := patchEdgeResponse(e, before, `{"name":"  Новое имя  "}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH домена: %d %s", rec.Code, rec.Body)
	}
	var answered edgeUnit
	if err := json.Unmarshal(rec.Body.Bytes(), &answered); err != nil {
		t.Fatal(err)
	}
	if answered.Name != "Новое имя" || answered.Version == before.Version {
		t.Fatalf("ответ: имя %q, версия %q (была %q)", answered.Name, answered.Version, before.Version)
	}
	if etag := rec.Header().Get("ETag"); etag != `"`+answered.Version+`"` {
		t.Fatalf("ETag %s, версия %s", etag, answered.Version)
	}
	// NGP получил имя: его видит EnumerateNodes-независимое чтение — ListUnitsStream корня.
	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{"root"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, root := range units {
		for _, child := range root.Children {
			if child.Type == "Domain" {
				found = child.DisplayName == "Новое имя"
			}
		}
	}
	if !found {
		t.Fatal("display_name домена в NGP не изменился")
	}
	if again := domainUnit(t, e); again.Name != "Новое имя" || again.Version != answered.Version {
		t.Fatalf("чтение после записи: %+v", again)
	}
	// Старая версия — 412.
	if rec := patchEdgeResponse(e, before, `{"name":"Ещё"}`); rec.Code != http.StatusPreconditionFailed {
		t.Fatalf("старая версия: %d %s", rec.Code, rec.Body)
	}
}

func TestDomainRenameEmpty422(t *testing.T) {
	e := newEdgeEnv(t, nil)
	code, body := patchDomainProblem(t, e, `{"name":"   "}`)
	if code != http.StatusUnprocessableEntity || body["code"] != "NAME_REQUIRED" || body["field"] != "/name" {
		t.Fatalf("пустое имя: %d %v", code, body)
	}
}

func TestDomainRenameTooLong422(t *testing.T) {
	e := newEdgeEnv(t, nil)
	code, body := patchDomainProblem(t, e, `{"name":"`+strings.Repeat("я", 101)+`"}`)
	if code != http.StatusUnprocessableEntity || body["field"] != "/name" {
		t.Fatalf("длинное имя: %d %v", code, body)
	}
	// 100 знаков с пробелами по краям — можно: предел считается после обрезки.
	rec := patchEdgeResponse(e, domainUnit(t, e), `{"name":" `+strings.Repeat("я", 100)+` "}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("100 знаков: %d %s", rec.Code, rec.Body)
	}
}

// Отмена операции переименования возвращает прежнее имя (ADR-009, откат шага patch).
func TestDomainRenameRevert(t *testing.T) {
	e := newEdgeEnv(t, nil)
	before := domainUnit(t, e)
	if rec := patchEdgeResponse(e, before, `{"name":"Временное"}`); rec.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", rec.Code, rec.Body)
	}
	opID := lastOperationID(t, e)
	if rec := doReq(e.h, http.MethodPost, "/operations/"+opID+"/revert", ""); rec.Code != http.StatusAccepted {
		t.Fatalf("revert: %d %s", rec.Code, rec.Body)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if domainUnit(t, e).Name == before.Name {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("после отмены имя %q, ждали %q", domainUnit(t, e).Name, before.Name)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func lastOperationID(t *testing.T, e *edgeEnv) string {
	t.Helper()
	rec := doReq(e.h, http.MethodGet, "/operations", "")
	var body struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Items) == 0 {
		t.Fatalf("операции: %d %s", rec.Code, rec.Body)
	}
	return body.Items[0].ID
}

// Имя сменил другой экземпляр (или клиент AxxonNext): индекс берёт его по событию NGP
// SharedConfigChangedEvent DOMAIN/COMMON.CFG (стенд-3.1-пробы.md, раздел 7) без перезапуска.
func TestDomainRenameSeenByOtherInstance(t *testing.T) {
	e := newEdgeEnv(t, nil)
	if _, err := e.conn.SetDomainDisplayName(e.ctx, "Снаружи"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for domainUnit(t, e).Name != "Снаружи" {
		if time.Now().After(deadline) {
			t.Fatalf("имя домена в индексе: %q", domainUnit(t, e).Name)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

package httpapi

import (
	"net/http"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/unitver"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

// Р-ПП-2 (docs/dev-notes/приёмка-С-находки.md, «Волна ПП»): клиент AxxonNext показывает имя камеры
// с одним каналом по устройству (../axxonnext.ui/.../CameraTypeDescriptor.cs:55), а NGP наследует
// имя устройства, если имя канала пустое и канал один
// (../ngp.axxon/BL/NativeBL/FriendlyNameDecorator.cpp:160-170). Правка имени пишет имя в устройство
// и очищает имя канала, как при создании камеры (решение владельца 2026-11-24, вариант «б»).

const multiChannelSecond = "30000038-0000-4000-8000-000000000000"

func nameChanges(changed []ngp.UnitChange) map[string]any {
	out := map[string]any{}
	for _, change := range changed {
		if value, ok := change.Props["display_name"]; ok {
			out[change.Type] = value
		}
	}
	return out
}

func (e *patchEnv) changedUnits() []ngp.UnitChange {
	e.ngp.mu.Lock()
	defer e.ngp.mu.Unlock()
	return append([]ngp.UnitChange(nil), e.ngp.changed...)
}

func TestPatchRenameSingleChannelWritesDevice(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	rec := e.patch(patchCamera, version, `{"name":"Вход из WebUI"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", rec.Code, rec.Body)
	}
	got := nameChanges(e.changedUnits())
	if got["DeviceIpint"] != "Вход из WebUI" || got["VideoChannel"] != "" {
		t.Fatalf("имя записано так: %v, ожидали DeviceIpint=«Вход из WebUI», VideoChannel=«»", got)
	}
	if unit, _ := e.get(t, patchCamera); unit["name"] != "Вход из WebUI" {
		t.Fatalf("имя камеры после правки: %v", unit["name"])
	}
}

func TestPatchRenameMultiChannelWritesChannel(t *testing.T) {
	e := newPatchEnvFixture(t, fakengp.Options{}, unitver.Options{}, []byte(`{"stand":{"multiChannel":true}}`))
	_, version := e.get(t, patchCamera)
	rec := e.patch(patchCamera, version, `{"name":"Первый канал"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", rec.Code, rec.Body)
	}
	got := nameChanges(e.changedUnits())
	if _, device := got["DeviceIpint"]; device || got["VideoChannel"] != "Первый канал" {
		t.Fatalf("имя записано так: %v, ожидали только VideoChannel=«Первый канал»", got)
	}
	if unit, _ := e.get(t, multiChannelSecond); unit["name"] == "Первый канал" {
		t.Fatal("имя второго канала того же устройства сменилось")
	}
}

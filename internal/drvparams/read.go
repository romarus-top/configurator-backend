package drvparams

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
)

// Source — чтение объектов камеры из NGP; *ngp.Conn подходит.
type Source interface {
	ListUnitsStream(ctx context.Context, uids []string, mask int32) ([]ngp.Unit, []string, []string, error)
	ListUnitsByAccessPointsStream(ctx context.Context, accessPoints []string, mask int32) ([]ngp.Unit, []string, []string, error)
}

// ReadCamera читает параметры драйвера камеры свежим ListUnits с маской ngp.MaskDriverSchema на
// устройство и видеоканал (с детьми: потоки, PTZ, входы и выходы, звук, встроенное хранилище). Индекс
// параметры не хранит: они нужны только карточке и правке. Читает под сессией из ctx: readonly NGP зависит
// от прав. Объект, которого NGP не отдал этой сессии (нет права настройки устройств), параметров не даёт.
func ReadCamera(ctx context.Context, src Source, idx *index.Index, entry index.Entry) ([]Field, error) {
	device, channel, _ := idx.CameraObjects(entry.UID)
	var units []ngp.Unit
	if channel == "" {
		// Пакет видеоканалов индекс не прочитал: канал — по точке доступа камеры (Camera.access_point).
		read, _, unreachable, err := src.ListUnitsByAccessPointsStream(ctx, []string{entry.NGPUID}, ngp.MaskDriverSchema)
		if err != nil {
			return nil, err
		}
		if len(unreachable) > 0 {
			return nil, fmt.Errorf("%w: %v", index.ErrCameraUnreachable, unreachable)
		}
		units = append(units, read...)
		for _, unit := range read {
			if unit.Type == "VideoChannel" && device == "" {
				device, _, _ = strings.Cut(unit.UID, "/VideoChannel.")
			}
		}
	}
	uids := make([]string, 0, 2)
	if device != "" {
		uids = append(uids, device)
	}
	if channel != "" {
		uids = append(uids, channel)
	}
	if len(uids) > 0 {
		read, _, unreachable, err := src.ListUnitsStream(ctx, uids, ngp.MaskDriverSchema)
		if err != nil {
			return nil, err
		}
		if len(unreachable) > 0 {
			return nil, fmt.Errorf("%w: %v", index.ErrCameraUnreachable, unreachable)
		}
		units = append(units, read...)
	}
	return Collect(units), nil
}

// Split убирает поля drv.* из props (на месте) и возвращает их; nil — полей нет.
func Split(props map[string]any) map[string]any {
	var driver map[string]any
	for name, value := range props {
		if IsField(name) {
			if driver == nil {
				driver = map[string]any{}
			}
			driver[name] = value
			delete(props, name)
		}
	}
	return driver
}

// SplitBody отделяет поля drv.* от тела UnitPatch: тело без них проверяет схема вида (unitpatch.Validate),
// их — схема объекта (Check). Тело, которое не разбирается, возвращается как есть: отказ даст unitpatch.Validate.
func SplitBody(body []byte) ([]byte, map[string]any) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(body, &object); err != nil {
		return body, nil
	}
	raw, ok := object["properties"]
	if !ok {
		return body, nil
	}
	var properties map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if err := decoder.Decode(&properties); err != nil || properties == nil {
		return body, nil
	}
	driver := Split(properties)
	if len(driver) == 0 {
		return body, nil
	}
	rest, err := json.Marshal(properties)
	if err != nil {
		return body, nil
	}
	object["properties"] = rest
	stripped, err := json.Marshal(object)
	if err != nil {
		return body, nil
	}
	return stripped, driver
}

// Pointer — указатель JSON на поле в теле правки: /properties/<имя>.
func Pointer(name string) string {
	return "/properties/" + strings.ReplaceAll(strings.ReplaceAll(name, "~", "~0"), "/", "~1")
}

// FirstPointer — указатель на первое по имени поле values; "" — полей нет.
func FirstPointer(values map[string]any) string {
	keys := slices.Sorted(maps.Keys(values))
	if len(keys) == 0 {
		return ""
	}
	return Pointer(keys[0])
}

// Matches сообщает, что текущие значения полей (Values) равны wanted (значения в виде Unit.properties).
func Matches(fields []Field, wanted map[string]any) bool {
	current := Values(fields)
	for name, value := range wanted {
		if !sameJSON(current[name], value) {
			return false
		}
	}
	return true
}

// sameJSON сравнивает значения по записи JSON: int32 из NGP и float64 из тела равны.
func sameJSON(a, b any) bool {
	ra, errA := json.Marshal(a)
	rb, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(ra, rb)
}

// MergeUnitChanges сливает элементы changed одного объекта NGP в один: правка шага (имя канала, поток)
// и параметр драйвера того же объекта уходят одним элементом.
func MergeUnitChanges(changes []ngp.UnitChange) []ngp.UnitChange {
	result := make([]ngp.UnitChange, 0, len(changes))
	at := map[string]int{}
	for _, change := range changes {
		i, ok := at[change.UID]
		if !ok || change.UID == "" {
			at[change.UID] = len(result)
			result = append(result, ngp.UnitChange{UID: change.UID, Type: change.Type, Props: maps.Clone(change.Props)})
			continue
		}
		if result[i].Props == nil {
			result[i].Props = map[string]any{}
		}
		maps.Copy(result[i].Props, change.Props)
	}
	return result
}

package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"

	"configurator-backend/internal/drvparams"
	"configurator-backend/internal/index"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

// driverSource — чтение объектов камеры из NGP; *ngp.Conn и WriteNGP подходят.
type driverSource interface {
	ListUnitsStream(ctx context.Context, uids []string, mask int32) ([]ngp.Unit, []string, []string, error)
	ListUnitsByAccessPointsStream(ctx context.Context, accessPoints []string, mask int32) ([]ngp.Unit, []string, []string, error)
}

// readCameraDriver читает параметры драйвера камеры свежим ListUnits с маской ngp.MaskDriverSchema на
// устройство и видеоканал (с детьми: потоки, PTZ, входы и выходы, звук, встроенное хранилище). Индекс
// параметры не хранит: они нужны только карточке. Читает под сессией запроса: readonly NGP зависит от прав.
// Объект, которого NGP не отдал этой сессии (нет права настройки устройств), параметров не даёт.
func readCameraDriver(ctx context.Context, src driverSource, idx *index.Index, entry index.Entry) ([]drvparams.Field, error) {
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
	return drvparams.Collect(units), nil
}

// getUnitSchema — GET /units/{uid}/schema. Схема объекта есть у видов с schemaPerUnit; сейчас это камера:
// схема вида с решёнными условиями и параметры драйвера NGP. Объект другого вида — 422 NOT_SUPPORTED, нет — 404.
// ETag — хэш тела: схема зависит от прав сессии (readonly NGP), поэтому ответ не кэшируется между пользователями.
func getUnitSchema(src IndexSource, sessions Sessions, catalog *kinds.Catalog, wr *UnitWriter) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body []byte
		var unsupported bool
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			body, unsupported = nil, false
			idx, err := src.Index(ctx, session)
			if err != nil {
				return err
			}
			entry, err := idx.Get(r.PathValue("uid"))
			if err != nil {
				return err
			}
			kindJSON, ok := catalog.Kind(entry.Kind)
			if !ok || !schemaPerUnit(kindJSON) || entry.Kind != "camera" {
				unsupported = true
				return nil
			}
			var fields []drvparams.Field
			if wr != nil && wr.NGP != nil {
				if fields, err = readCameraDriver(ctx, wr.NGP, idx, entry); err != nil {
					return err
				}
			}
			body, err = drvparams.Schema(kindJSON, entry.Properties, fields)
			return err
		})
		if err != nil {
			writeIndexProblem(w, err, "Объект")
			return
		}
		if unsupported {
			problem.Write(w, problem.New(http.StatusUnprocessableEntity, problem.CodeNotSupported,
				"У вида объекта нет своей схемы объекта (schemaPerUnit)"))
			return
		}
		sum := sha256.Sum256(body)
		etag := `"` + hex.EncodeToString(sum[:16]) + `"`
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", "private")
		w.Header().Add("Vary", "Accept-Language")
		if etagMatches(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		writeRawJSON(w, body)
	})
}

// schemaPerUnit — описание вида объявляет schemaPerUnit: true.
func schemaPerUnit(kindJSON []byte) bool {
	var kind struct {
		SchemaPerUnit bool `json:"schemaPerUnit"`
	}
	return json.Unmarshal(kindJSON, &kind) == nil && kind.SchemaPerUnit
}

// cameraDriverValues читает текущие значения drv.* камеры для ответа GET и PATCH. Сбой чтения не мешает
// ответу: объект отдаётся без параметров драйвера, причина — в журнале.
func cameraDriverValues(ctx context.Context, src driverSource, idx *index.Index, entry index.Entry) []drvparams.Field {
	if src == nil || idx == nil || entry.Kind != "camera" {
		return nil
	}
	fields, err := readCameraDriver(ctx, src, idx, entry)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			slog.Warn("параметры драйвера камеры не прочитаны", "uid", entry.UID, "error", err)
		}
		return nil
	}
	return fields
}

// withDriverValues дополняет отрисованный объект значениями drv.* и их именами в writable:
// без имени в writable консоль показывает поле только для чтения (../consolem/webui/src/form/SchemaFields.tsx:108).
func withDriverValues(out map[string]any, fields []drvparams.Field) map[string]any {
	if len(fields) == 0 {
		return out
	}
	if properties, ok := out["properties"].(map[string]any); ok {
		for name, value := range drvparams.Values(fields) {
			properties[name] = value
		}
	}
	if writable, ok := out["writable"].([]string); ok {
		writable = slices.Clone(writable)
		writable = append(writable, drvparams.Writable(fields)...)
		out["writable"] = writable
	}
	return out
}

// splitDriverFields отделяет поля drv.* от тела UnitPatch: тело без них проверяет схема вида, их — схема
// объекта (drvparams.Check). Тело, которое не разбирается, возвращается как есть: отказ даст unitpatch.Validate.
func splitDriverFields(body []byte) ([]byte, map[string]any) {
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
	driver := map[string]any{}
	for name, value := range properties {
		if drvparams.IsField(name) {
			driver[name] = value
			delete(properties, name)
		}
	}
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

func firstKey(values map[string]any) string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	if len(keys) == 0 {
		return ""
	}
	return strings.ReplaceAll(strings.ReplaceAll(keys[0], "~", "~0"), "/", "~1")
}

// addDriver кладёт правку параметров драйвера в ту же запись: свойства видеоканала и устройства — к их
// правке (один объект — один элемент changed), остальные объекты — отдельными элементами.
func (t *writeTarget) addDriver(changes []drvparams.Change, fresh index.FreshCamera) {
	for _, change := range drvparams.UnitChanges(changes) {
		switch {
		case change.UID == fresh.ChannelUID && change.UID != "":
			if t.channel == nil {
				t.channel = map[string]any{}
			}
			maps.Copy(t.channel, change.Props)
		case change.UID == fresh.DeviceUID && change.UID != "":
			if t.device == nil {
				t.device = map[string]any{}
			}
			maps.Copy(t.device, change.Props)
		default:
			t.changed = append(t.changed, change)
		}
	}
}

// mergeUnitChanges сливает элементы changed одного объекта (поток из правки res/fps и его параметр драйвера).
func mergeUnitChanges(changes []ngp.UnitChange) []ngp.UnitChange {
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

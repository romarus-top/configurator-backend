package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"

	"configurator-backend/internal/drvparams"
	"configurator-backend/internal/index"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

// driverSource — чтение объектов камеры из NGP; *ngp.Conn и WriteNGP подходят.
type driverSource = drvparams.Source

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
				if fields, err = drvparams.ReadCamera(ctx, wr.NGP, idx, entry); err != nil {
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
	fields, err := drvparams.ReadCamera(ctx, src, idx, entry)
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
// readOnly — объект только для чтения пользователю (index.ReadOnly): значения есть, имён в writable нет.
func withDriverValues(out map[string]any, fields []drvparams.Field, readOnly bool) map[string]any {
	if len(fields) == 0 {
		return out
	}
	if properties, ok := out["properties"].(map[string]any); ok {
		for name, value := range drvparams.Values(fields) {
			properties[name] = value
		}
	}
	if writable, ok := out["writable"].([]string); ok && !readOnly {
		writable = slices.Clone(writable)
		writable = append(writable, drvparams.Writable(fields)...)
		out["writable"] = writable
	}
	return out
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

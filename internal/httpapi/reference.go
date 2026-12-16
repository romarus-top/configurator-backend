package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"

	"configurator-backend/internal/access"
	"configurator-backend/internal/caps"
)

// getReference отдаёт справочники. JSON собирается один раз при старте;
// ошибка сборки означает битый встроенный файл, поэтому это паника. access.passwordPolicy — по
// текущей политике NGP (план 3.2, раздел 3.6; ../consolem/tests/api-access.js:617): без службы прав
// или при ошибке чтения политики — значение набора.
func getReference(service *access.Service, syncRules func(context.Context) error) http.Handler {
	body, err := caps.Reference()
	if err != nil {
		panic("справочники: " + err.Error())
	}
	var parts map[string]json.RawMessage
	if err := json.Unmarshal(body, &parts); err != nil {
		panic("справочники: " + err.Error())
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Справочник правил — текущий: сброс стенда с fixturePatch мог пройти на другом экземпляре
		// (rules.Service.SyncCatalog), а проверка правил идёт по нему же (Р10, К6 доводки 0.11.1).
		if syncRules != nil {
			if err := syncRules(r.Context()); err != nil {
				slog.Warn("справочник: справочник правил не сверен, отдаю справочник процесса", "error", err)
			}
		}
		current := maps.Clone(parts)
		if err := caps.PutRuleCatalog(current); err != nil {
			panic("справочники: " + err.Error())
		}
		out, err := json.Marshal(current)
		if err != nil {
			panic("справочники: " + err.Error())
		}
		if service != nil {
			if patched, err := withPasswordPolicy(r, service, current); err != nil {
				slog.Warn("справочник: политика паролей не прочитана, отдаю значение набора", "error", err)
			} else {
				out = patched
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(out)
	})
}

func withPasswordPolicy(r *http.Request, service *access.Service, parts map[string]json.RawMessage) ([]byte, error) {
	ref, err := service.PasswordPolicy(r.Context())
	if err != nil {
		return nil, err
	}
	var section map[string]json.RawMessage
	if err := json.Unmarshal(parts["access"], &section); err != nil {
		return nil, err
	}
	if section == nil {
		section = map[string]json.RawMessage{}
	}
	if section["passwordPolicy"], err = json.Marshal(ref); err != nil {
		return nil, err
	}
	fields, err := service.PolicyFields(r.Context())
	if err != nil {
		return nil, err
	}
	if section["policyFields"], err = json.Marshal(fields); err != nil {
		return nil, err
	}
	next := make(map[string]json.RawMessage, len(parts))
	for k, v := range parts {
		next[k] = v
	}
	if next["access"], err = json.Marshal(section); err != nil {
		return nil, err
	}
	return json.Marshal(next)
}

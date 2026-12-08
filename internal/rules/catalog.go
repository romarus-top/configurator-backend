package rules

import (
	"context"
	"encoding/json"
	"fmt"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/rulecomp"
)

// CatalogKey — справочник правил набора стенда после /test/reset с fixturePatch (ADR-023): встроенный
// справочник, суженный rulecomp.Restrict. Нет записи — встроенный. Ключ вне префикса rules/, чтобы
// перечисление записей правил его не видело.
const CatalogKey = "rulecatalog"

// CatalogKV — чтение и запись CatalogKey; *ngp.Conn и KV сервиса подходят.
type CatalogKV interface {
	KVGet(context.Context, []ngp.KVRecord, bool) ([]ngp.KVRecord, error)
	KVCommitBatch(context.Context, []ngp.KVRecord, []string) (ngp.KVCommitResult, error)
}

// ResetCatalog пишет справочник по fixturePatch сброса относительно набора fixture (или снимает запись без подмены) и сразу
// ставит его процессу: сброс правил набора компилирует уже по нему.
func ResetCatalog(ctx context.Context, kv CatalogKV, fixture, patch json.RawMessage) error {
	catalog, err := rulecomp.Restrict(rulecomp.Builtin(), fixture, patch)
	if err != nil {
		return fmt.Errorf("rules: справочник fixturePatch: %w", err)
	}
	if catalog == nil {
		if _, err := kv.KVCommitBatch(ctx, nil, []string{CatalogKey}); err != nil {
			return err
		}
		rulecomp.SetOverride(nil)
		return nil
	}
	raw, err := json.Marshal(catalog)
	if err != nil {
		return err
	}
	rows, err := kv.KVGet(ctx, []ngp.KVRecord{{Key: CatalogKey}}, false)
	if err != nil {
		return err
	}
	revision := ""
	if len(rows) > 0 {
		revision = rows[0].Revision
	}
	result, err := kv.KVCommitBatch(ctx, []ngp.KVRecord{{Key: CatalogKey, Revision: revision, Value: raw}}, nil)
	if err != nil {
		return err
	}
	if result.Conflict {
		return fmt.Errorf("rules: справочник fixturePatch: конфликт записи")
	}
	rulecomp.SetOverride(catalog)
	return nil
}

// SyncCatalog ставит процессу справочник из CatalogKey: сброс мог пройти на другом экземпляре.
func (s *Service) SyncCatalog(ctx context.Context) error {
	return s.do(ctx, func(system context.Context) error {
		rows, err := s.kv.KVGet(system, []ngp.KVRecord{{Key: CatalogKey}}, false)
		if err != nil {
			return err
		}
		if len(rows) == 0 || rows[0].Revision == "" || len(rows[0].Value) == 0 {
			rulecomp.SetOverride(nil)
			return nil
		}
		var catalog rulecomp.CatalogData
		if err := json.Unmarshal(rows[0].Value, &catalog); err != nil {
			return fmt.Errorf("rules: справочник %s: %w", CatalogKey, err)
		}
		rulecomp.SetOverride(&catalog)
		return nil
	})
}

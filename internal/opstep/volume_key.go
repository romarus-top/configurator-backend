package opstep

import (
	"context"
	"strings"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
)

// execVolumeKey — правка шифрования object-тома (vms.volume/1 1.6, ../consolem/api/BACKEND.md:166).
// Опора — стенд (docs/dev-notes/стенд-2.1-пробы.md:150):
//   - снять шифрование NGP не даёт (пустая строка — ответ {}, том остаётся зашифрованным) — NOT_SUPPORTED;
//   - смена ключа у тома с записями не перешифровывает их и ломает запись — NOT_SUPPORTED;
//   - ключ проверяется ProbeVolume (ENCRYPTED — ключ не тот), но только по сброшенным на диск данным.
//
// Том без ключа в конфигурации, чьи данные зашифрованы (перенесённый диск, keyRequired), принимает
// только ключ, которым данные открываются; другой — keyMismatch. Шаг не откатывается: ключ NGP не отдаёт.
func (s *Stepper) execVolumeKey(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, entry index.Entry, props map[string]any) oprun.StepResult {
	if op.RevertOf != nil || op.RedoOf != nil {
		return unsupported(item, "encryptionKey")
	}
	for name := range props {
		if name != "encrypted" && name != "encryptionKey" {
			return failResult(item, "NOT_SUPPORTED", map[string]any{"field": "/properties/" + name})
		}
	}
	storage, err := s.idx.Get(entry.ParentID)
	if err != nil {
		return failResult(item, "PARENT_MISMATCH", nil)
	}
	if storage.Properties["storage"] != "object" {
		return failResult(item, "NOT_SUPPORTED", map[string]any{"field": "/properties/encrypted"})
	}
	current := entry.Properties["encrypted"] == true
	enabled, hasEnabled := props["encrypted"].(bool)
	key, _ := props["encryptionKey"].(string)
	if hasEnabled && !enabled && current {
		return failResult(item, "NOT_SUPPORTED", map[string]any{"field": "/properties/encrypted"})
	}
	if key == "" {
		if hasEnabled && enabled && !current {
			return failResult(item, "VALIDATION_FAILED", map[string]any{"field": "/properties/encryptionKey", "reason": "keyRequired"})
		}
		return okResult(item)
	}
	dir, _ := entry.Properties["dir"].(string)
	probe, err := conn.ProbeVolume(ctx, s.storageNode(storage), dir, key)
	if err != nil {
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "probeFailed"})
	}
	switch {
	case probe.Status == "ENCRYPTED" && current:
		return failResult(item, "NOT_SUPPORTED", map[string]any{"field": "/properties/encryptionKey", "reason": "recordsEncrypted"})
	case probe.Status == "ENCRYPTED":
		return failResult(item, "VALIDATION_FAILED", map[string]any{"field": "/properties/encryptionKey", "reason": "keyMismatch"})
	case probe.Status == "OK" && current && probe.UsedBytes > 0:
		// Ключ открывает записанное — он и есть ключ тома: повторная запись ничего не меняет.
		return okResult(item)
	}
	result, err := conn.ChangeConfig(ctx, nil, []ngp.UnitChange{{
		UID: entry.NGPUID, Type: "ArchiveVolume", Props: map[string]any{"aes_key_hex": key},
	}}, nil)
	if err != nil {
		return unknownResult(item)
	}
	if len(result.Failed) > 0 {
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": result.Failed[0].Reason})
	}
	return okResult(item)
}

// resolveVolumeKey — исход правки ключа после потерянного ответа: NGP ключ не отдаёт (стенд-2.1-пробы.md:150),
// поэтому применённость видна только по непустому aes_key_hex в конфигурации тома.
func (s *Stepper) resolveVolumeKey(ctx context.Context, conn *ngp.Conn, item oprec.Item, entry index.Entry, now, waitUntil time.Time) oprun.StepResult {
	units, _, _, err := conn.ListUnitsStream(ctx, []string{entry.NGPUID}, 5)
	if err == nil && len(units) == 1 {
		if key, _ := units[0].Properties["aes_key_hex"].(string); key != "" {
			return okResult(item)
		}
	}
	if now.Before(waitUntil) {
		return waitResult(item, waitUntil)
	}
	return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
}

// storageNode — имя узла хранилища для ProbeVolume: node_name без префикса hosts/.
func (s *Stepper) storageNode(storage index.Entry) string {
	return strings.TrimPrefix(s.serverNode(storage.ParentID), "hosts/")
}

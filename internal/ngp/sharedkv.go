package ngp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"time"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
)

const configuratorKVPrefix = "configurator"

// zeroKVRevision — ревизия «записи нет», как пустая (так её принимает поддельный NGP, zeroSharedKVRevision).
const zeroKVRevision = "0.0.0.0.0"

// kvKeyType — тип в имени пакета SharedKV: ключ хранится как «k.<экранированный ключ>».
const kvKeyType = "k."

// EncodeKVKey переводит ключ бакенда в ключ SharedKV, который NGP может записать.
// NGP складывает запись в пакет roles/<префикс>/<ключ> и требует, чтобы ключ был одним
// сегментом без «/» вида «Тип.Номер» с непустыми частями; иначе хранилище на Consul отвечает
// EConflict на весь коммит (../ngp.axxon/Primitives/CorbaHelpers/include/CorbaHelpers/ObjectName.h:263-311,
// ../ngp.axxon/CIS/InfraServer/ConfigBackendConsul.cpp:101-104; стенд этапа С, Ф-7).
// «%», «/», «.» и «\» (экранирование имён NGP) заменяются на %XX, поэтому перевод обратим.
func EncodeKVKey(key string) string {
	var b strings.Builder
	b.WriteString(kvKeyType)
	for i := 0; i < len(key); i++ {
		switch c := key[i]; c {
		case '%', '/', '.', '\\':
			fmt.Fprintf(&b, "%%%02X", c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// DecodeKVKey возвращает ключ бакенда по ключу SharedKV. Ключ не из EncodeKVKey — false:
// под тем же префиксом его мог записать кто-то другой.
func DecodeKVKey(stored string) (string, bool) {
	rest, ok := strings.CutPrefix(stored, kvKeyType)
	if !ok || rest == "" {
		return "", false
	}
	var b strings.Builder
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		switch c {
		case '/', '.', '\\':
			return "", false
		case '%':
			if i+2 >= len(rest) {
				return "", false
			}
			hi, okHi := unhex(rest[i+1])
			lo, okLo := unhex(rest[i+2])
			if !okHi || !okLo {
				return "", false
			}
			b.WriteByte(hi<<4 | lo)
			i += 2
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), true
}

func unhex(c byte) (byte, bool) {
	switch {
	case '0' <= c && c <= '9':
		return c - '0', true
	case 'A' <= c && c <= 'F':
		return c - 'A' + 10, true
	case 'a' <= c && c <= 'f':
		return c - 'a' + 10, true
	}
	return 0, false
}

// KVRecord — запись SharedKV. Value пусто в stripped-ответе и в Updated после Commit.
type KVRecord struct {
	Key      string
	Revision string
	Value    []byte
	// Unchanged — в Commit: значение совпадает с прочитанным. Адаптер не ждёт новую ревизию
	// ключа, а читает её один раз без пауз: на Hg и на поддельном NGP она не сменится
	// (../ngp.axxon/CIS/InfraServer/ConfigBackendHg.cpp:170-171, Н-185). На Consul в Updated
	// может остаться ревизия запроса — тогда следующий CAS с ней даст EConflict.
	Unchanged bool
}

// KVCommitResult — итог SharedKV Commit. EConflict возвращается в Conflict, не в error.
type KVCommitResult struct {
	Conflict bool
	Updated  []KVRecord
}

// KVCommit атомарно записывает записи под префиксом configurator/.
func (c *Conn) KVCommit(ctx context.Context, set []KVRecord) (KVCommitResult, error) {
	return c.KVCommitBatch(ctx, set, nil)
}

// KVRemove атомарно удаляет ключи под префиксом configurator/. Ревизии removed NGP не проверяет.
func (c *Conn) KVRemove(ctx context.Context, keys []string) (KVCommitResult, error) {
	return c.KVCommitBatch(ctx, nil, keys)
}

// KVCommitBatch атомарно записывает set и удаляет remove одним SharedKV Commit.
func (c *Conn) KVCommitBatch(ctx context.Context, set []KVRecord, remove []string) (KVCommitResult, error) {
	return c.commitBatch(ctx, set, remove, true)
}

// commitBatch — Commit; settle дочитывает настоящие ревизии. Толчок watch пишет без досчёта:
// иначе его служебный ключ сам ждал бы ревизию и толкал watch снова.
func (c *Conn) commitBatch(ctx context.Context, set []KVRecord, remove []string, settle bool) (KVCommitResult, error) {
	req := &configpb.SharedKVCommitRequest{
		Prefix:  configuratorKVPrefix,
		Set:     make([]*configpb.SharedKVRecord, 0, len(set)),
		Removed: make([]*configpb.SharedKVRecordInfo, 0, len(remove)),
	}
	for _, record := range set {
		req.Set = append(req.Set, &configpb.SharedKVRecord{
			Key: EncodeKVKey(record.Key), Revision: record.Revision, Value: record.Value,
		})
	}
	for _, key := range remove {
		req.Removed = append(req.Removed, &configpb.SharedKVRecordInfo{Key: EncodeKVKey(key)})
	}
	resp, err := c.kv.Commit(ctx, req)
	if err != nil {
		return KVCommitResult{}, ToProblem(err)
	}
	result := KVCommitResult{
		Conflict: resp.GetErrorCode() == configpb.SharedKVCommitResponse_EConflict,
		Updated:  make([]KVRecord, 0, len(resp.GetUpdated())),
	}
	if result.Conflict {
		// Ответ не говорит, какой ключ не прошёл CAS: журнал сохраняет ключи и ревизии запроса,
		// чтобы отличить отставший снимок (Н-87) от чужой записи.
		sent := make([]string, 0, len(set))
		for _, record := range set {
			sent = append(sent, record.Key+"@"+record.Revision)
		}
		slog.Warn("SharedKV: EConflict", "set", sent, "removed", remove)
	}
	for _, record := range resp.GetUpdated() {
		key, ok := DecodeKVKey(record.GetKey())
		if !ok {
			continue
		}
		result.Updated = append(result.Updated, KVRecord{Key: key, Revision: record.GetRevision()})
	}
	if settle && !result.Conflict {
		c.settleRevisions(ctx, set, &result)
	}
	return result, nil
}

// kvSettlePauses — паузы перед чтениями, которые ищут настоящую ревизию после Commit. На стенде
// watch обычно приносит её за 10–150 мс (волна С2, часть 4). Если за ~0,4 с не принёс, адаптер
// толкает watch (kvSettlePokeAfter) и ждёт ещё до ~1,6 с.
var kvSettlePauses = []time.Duration{0, 10 * time.Millisecond, 20 * time.Millisecond, 50 * time.Millisecond,
	100 * time.Millisecond, 200 * time.Millisecond,
	10 * time.Millisecond, 20 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond,
	200 * time.Millisecond, 400 * time.Millisecond, 800 * time.Millisecond}

// kvSettlePokeAfter — после стольких чтений без новой ревизии адаптер толкает watch.
const kvSettlePokeAfter = 6

// kvSettlePokePrefix — служебный ключ толчка: создаётся и сразу удаляется.
const kvSettlePokePrefix = "settle/"

// settleRevisions заменяет в Updated ревизию из запроса настоящей. На Consul перезапись ключа
// отдаёт в Updated ревизию запроса: хранилище помечает записанный объект неполным
// (../ngp.axxon/CIS/InfraServer/ConfigBackendConsul.cpp:152-173), и ApplyLocalCommit склеивает
// версию из запроса (ConfigSnapshot.cpp:486-495, ConfigCodec.cpp:325-343). Ту же ревизию держит
// снимок до прихода watch, а Commit с ней конфликтует. Поэтому адаптер читает ключ, пока ревизия
// не сменится.
//
// Иногда эхо держится до следующего изменения Consul: Commit ставит индекс подписки до
// ApplyLocalCommit (ConfigBackendConsul.cpp:147-151), а ApplyLocalCommit пишет эхо без проверки
// свежести (ConfigSnapshot.cpp:451-505). На стенде так было в 3 записях из 300, дольше 15 с
// (docs/dev-notes/работа/stand_c2_echo_race.out.txt). Тогда адаптер создаёт и удаляет служебный
// ключ: новое изменение будит watch, и снимок получает настоящие ревизии.
//
// Создание ключа тоже бывает эхом (Г-7): если watch принёс новый ключ в снимок раньше
// ApplyLocalCommit, тот склеивает версию из пустой ревизии запроса, и Updated отдаёт 0.0.0.0.0
// (ConfigSnapshot.cpp:480-493, ConfigCodec.cpp:38-41). Поэтому пустая ревизия запроса
// сравнивается как 0.0.0.0.0.
//
// На Hg запись без изменений ревизию сохраняет (ConfigBackendHg.cpp:170-171): ключи с Unchanged
// адаптер читает один раз без пауз и больше не ждёт (Н-185, docs/dev-notes/ngp-ответы-3.4-пп.md).
func (c *Conn) settleRevisions(ctx context.Context, set []KVRecord, result *KVCommitResult) {
	sent := make(map[string]string, len(set))
	unchanged := map[string]bool{}
	for _, record := range set {
		if record.Unchanged {
			unchanged[record.Key] = true
		}
		sent[record.Key] = record.Revision
		if record.Revision == "" {
			sent[record.Key] = zeroKVRevision
		}
	}
	at := map[string]int{}
	var pending []KVRecord
	for i, record := range result.Updated {
		if record.Revision == "" {
			continue
		}
		if rev, ok := sent[record.Key]; ok && record.Revision == rev {
			at[record.Key] = i
			pending = append(pending, KVRecord{Key: record.Key, Revision: rev})
		}
	}
	if len(pending) == 0 {
		return
	}
	start := time.Now()
	poked := false
	for i, pause := range kvSettlePauses {
		if i == kvSettlePokeAfter {
			poked = true
			c.pokeWatch(ctx, pending, time.Since(start))
		}
		if pause > 0 {
			timer := time.NewTimer(pause)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
		// Непустой items: NGP отдаёт только ключи, чья ревизия отличается от переданной.
		records, err := c.KVGet(ctx, pending, true)
		if err != nil {
			slog.Warn("SharedKV: ревизия после Commit не дочитана", "error", err)
			return
		}
		for _, record := range records {
			if record.Revision == "" || record.Revision == sent[record.Key] {
				continue
			}
			result.Updated[at[record.Key]].Revision = record.Revision
			pending = slices.DeleteFunc(pending, func(p KVRecord) bool { return p.Key == record.Key })
		}
		if i == 0 && len(unchanged) != 0 {
			pending = slices.DeleteFunc(pending, func(p KVRecord) bool { return unchanged[p.Key] })
		}
		if len(pending) == 0 {
			if poked {
				slog.Info("SharedKV: ревизия после Commit дочитана после толчка", "wait_ms", time.Since(start).Milliseconds())
			}
			return
		}
	}
	slog.Warn("SharedKV: ревизия после Commit не сменилась", "keys", kvKeys(pending), "wait_ms", time.Since(start).Milliseconds())
}

// pokeWatch создаёт и удаляет служебный ключ, чтобы индекс Consul сдвинулся и watch NGP перечитал снимок.
func (c *Conn) pokeWatch(ctx context.Context, pending []KVRecord, waited time.Duration) {
	var id [8]byte
	_, _ = rand.Read(id[:])
	key := kvSettlePokePrefix + hex.EncodeToString(id[:])
	slog.Info("SharedKV: снимок NGP держит ревизию запроса — толкаю watch",
		"keys", kvKeys(pending), "wait_ms", waited.Milliseconds())
	if res, err := c.commitBatch(ctx, []KVRecord{{Key: key, Value: []byte("{}")}}, nil, false); err != nil || res.Conflict {
		slog.Warn("SharedKV: толчок watch не записан", "conflict", res.Conflict, "error", err)
		return
	}
	if res, err := c.commitBatch(ctx, nil, []string{key}, false); err != nil || res.Conflict {
		slog.Warn("SharedKV: служебный ключ толчка не удалён", "key", key, "conflict", res.Conflict, "error", err)
	}
}

// KVPokeWatch толкает watch NGP служебным ключом: снимок перечитает настоящие ревизии. Нужен
// читателю, у которого Commit конфликтует с ревизией, которую снимок держит после чужой записи.
func (c *Conn) KVPokeWatch(ctx context.Context) {
	c.pokeWatch(ctx, nil, 0)
}

func kvKeys(records []KVRecord) []string {
	keys := make([]string, 0, len(records))
	for _, record := range records {
		keys = append(keys, record.Key)
	}
	return keys
}

// KVGet читает записи под префиксом configurator/ через GetRecordsStream и собирает значения из порций.
// Пустой items — все ключи; в виде stripped их ревизии пустые
// (../ngp.axxon/BL/NativeBL/SharedKVStorageService.cpp:208-216). Непустой items — ключи с прежними
// ревизиями (Value не используется): NGP вернёт только изменённые и отсутствующие (:217-232).
func (c *Conn) KVGet(ctx context.Context, items []KVRecord, stripped bool) ([]KVRecord, error) {
	req := &configpb.GetRecordsStreamRequest{
		Prefix:      configuratorKVPrefix,
		View:        configpb.ESharedKVRecordView_ESHKV_FULL,
		Items:       make([]*configpb.SharedKVRecordInfo, 0, len(items)),
		ChunkSizeKb: 32,
	}
	if stripped {
		req.View = configpb.ESharedKVRecordView_ESHKV_STRIPPED
	}
	for _, item := range items {
		req.Items = append(req.Items, &configpb.SharedKVRecordInfo{Key: EncodeKVKey(item.Key), Revision: item.Revision})
	}
	stream, err := c.kv.GetRecordsStream(ctx, req)
	if err != nil {
		return nil, ToProblem(err)
	}

	var records []KVRecord
	var current KVRecord
	var total uint64
	var nextChunk uint64
	inRecord := false
	finish := func() error {
		if !inRecord {
			return nil
		}
		if uint64(len(current.Value)) != total {
			return fmt.Errorf("ngp: значение SharedKV %q неполное: %d из %d байт", current.Key, len(current.Value), total)
		}
		inRecord = false
		key, ok := DecodeKVKey(current.Key)
		if !ok {
			return nil // чужой ключ под префиксом configurator
		}
		current.Key = key
		records = append(records, current)
		return nil
	}
	start := func(info *configpb.SharedKVRecordInfo, response *configpb.GetRecordsStreamResponse) error {
		if info == nil {
			return errors.New("ngp: порция SharedKV без info")
		}
		if response.GetChunkIndex() != 0 {
			return fmt.Errorf("ngp: значение SharedKV %q начинается с порции %d", info.GetKey(), response.GetChunkIndex())
		}
		current = KVRecord{Key: info.GetKey(), Revision: info.GetRevision()}
		total = response.GetTotalSizeBytes()
		nextChunk = 0
		inRecord = true
		return nil
	}

	for {
		response, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			if err := finish(); err != nil {
				return nil, err
			}
			return records, nil
		}
		if err != nil {
			return nil, ToProblem(err)
		}
		info := response.GetInfo()
		if inRecord && (info == nil || info.GetKey() != current.Key || info.GetRevision() != current.Revision) {
			if err := finish(); err != nil {
				return nil, err
			}
		}
		if !inRecord {
			if err := start(info, response); err != nil {
				return nil, err
			}
		} else if response.GetChunkIndex() != nextChunk {
			return nil, fmt.Errorf("ngp: значение SharedKV %q: порция %d вместо %d", current.Key, response.GetChunkIndex(), nextChunk)
		}
		if response.GetTotalSizeBytes() != total {
			return nil, fmt.Errorf("ngp: значение SharedKV %q меняет общий размер между порциями", current.Key)
		}
		current.Value = append(current.Value, response.GetChunkData()...)
		if uint64(len(current.Value)) > total {
			return nil, fmt.Errorf("ngp: значение SharedKV %q больше объявленных %d байт", current.Key, total)
		}
		nextChunk++
	}
}

package ngp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
)

const configuratorKVPrefix = "configurator"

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
	for _, record := range resp.GetUpdated() {
		key, ok := DecodeKVKey(record.GetKey())
		if !ok {
			continue
		}
		result.Updated = append(result.Updated, KVRecord{Key: key, Revision: record.GetRevision()})
	}
	return result, nil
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

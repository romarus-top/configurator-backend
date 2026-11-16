package ngp

import (
	"context"
	"errors"
	"fmt"
	"io"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
)

const configuratorKVPrefix = "configurator"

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
	req := &configpb.SharedKVCommitRequest{
		Prefix: configuratorKVPrefix,
		Set:    make([]*configpb.SharedKVRecord, 0, len(set)),
	}
	for _, record := range set {
		req.Set = append(req.Set, &configpb.SharedKVRecord{
			Key:      record.Key,
			Revision: record.Revision,
			Value:    record.Value,
		})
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
		result.Updated = append(result.Updated, KVRecord{Key: record.GetKey(), Revision: record.GetRevision()})
	}
	return result, nil
}

// KVRemove атомарно удаляет ключи под префиксом configurator/. Ревизии removed NGP не проверяет.
func (c *Conn) KVRemove(ctx context.Context, keys []string) (KVCommitResult, error) {
	req := &configpb.SharedKVCommitRequest{
		Prefix:  configuratorKVPrefix,
		Removed: make([]*configpb.SharedKVRecordInfo, 0, len(keys)),
	}
	for _, key := range keys {
		req.Removed = append(req.Removed, &configpb.SharedKVRecordInfo{Key: key})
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
		result.Updated = append(result.Updated, KVRecord{Key: record.GetKey(), Revision: record.GetRevision()})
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
		req.Items = append(req.Items, &configpb.SharedKVRecordInfo{Key: item.Key, Revision: item.Revision})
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
		records = append(records, current)
		inRecord = false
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

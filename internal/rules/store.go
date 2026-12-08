package rules

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"configurator-backend/gen/ngp/axxonsoft/bl/logic"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

func (s *Service) readRecord(ctx context.Context, id string) (Record, bool, error) {
	rows, err := s.kv.KVGet(ctx, []ngp.KVRecord{{Key: RecordKey(id)}}, false)
	if err != nil {
		return Record{}, false, err
	}
	if len(rows) == 0 || rows[0].Revision == "" {
		return Record{}, false, nil
	}
	var record Record
	if err := json.Unmarshal(rows[0].Value, &record); err != nil || record.V != RecordVersion {
		return Record{}, false, problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, "Запись правила имеет незнакомый формат")
	}
	record.Revision = rows[0].Revision
	return record, true, nil
}

func (s *Service) readRecords(ctx context.Context) (map[string]Record, map[string]*logic.MacroConfig, error) {
	records, macros, _, err := s.readRecordsMark(ctx)
	return records, macros, err
}

// readRecordsMark — readRecords и метка сброса ResetMarkKey из того же KVGet.
func (s *Service) readRecordsMark(ctx context.Context) (map[string]Record, map[string]*logic.MacroConfig, string, error) {
	rows, err := s.kv.KVGet(ctx, nil, false)
	if err != nil {
		return nil, nil, "", err
	}
	records := map[string]Record{}
	mark := ""
	for _, row := range rows {
		if row.Key == ResetMarkKey && row.Revision != "" {
			mark = string(row.Value)
			continue
		}
		id, number, ok := ParseKey(row.Key)
		if !ok || number != 0 || row.Revision == "" {
			continue
		}
		var record Record
		if err := json.Unmarshal(row.Value, &record); err != nil || record.V != RecordVersion {
			return nil, nil, "", problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, "Запись правила имеет незнакомый формат")
		}
		record.Revision = row.Revision
		records[id] = record
	}
	macros, err := s.macros.ListMacros(ctx)
	if err != nil {
		return nil, nil, "", err
	}
	byID := map[string]*logic.MacroConfig{}
	for _, macro := range macros {
		if macro.MacroConfig != nil {
			byID[macro.GetGuid()] = macro.MacroConfig
		}
	}
	return records, byID, mark, nil
}

func encode(value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("rules: кодирование SharedKV: %w", err)
	}
	return raw, nil
}

func setRecordFor(id string, record Record) (ngp.KVRecord, error) {
	raw, err := encode(record)
	return ngp.KVRecord{Key: RecordKey(id), Revision: record.Revision, Value: raw}, err
}

func setHistory(id string, entry HistoryEntry) (ngp.KVRecord, error) {
	raw, err := encode(entry)
	return ngp.KVRecord{Key: HistoryKey(id, entry.Number), Revision: entry.Revision, Value: raw}, err
}

func revisionOf(result ngp.KVCommitResult, key, fallback string) string {
	for _, row := range result.Updated {
		if row.Key == key {
			return row.Revision
		}
	}
	return fallback
}

func (s *Service) history(ctx context.Context, id string) ([]HistoryEntry, error) {
	rows, err := s.kv.KVGet(ctx, nil, false)
	if err != nil {
		return nil, err
	}
	out := []HistoryEntry{}
	for _, row := range rows {
		if !strings.HasPrefix(row.Key, HistoryPrefix(id)) || row.Revision == "" {
			continue
		}
		var entry HistoryEntry
		if err := json.Unmarshal(row.Value, &entry); err != nil || entry.V != RecordVersion {
			return nil, problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, "История правила имеет незнакомый формат")
		}
		entry.Revision = row.Revision
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out, nil
}

func (s *Service) historyOne(ctx context.Context, id string, number int) (HistoryEntry, error) {
	rows, err := s.kv.KVGet(ctx, []ngp.KVRecord{{Key: HistoryKey(id, number)}}, false)
	if err != nil {
		return HistoryEntry{}, err
	}
	if len(rows) == 0 || rows[0].Revision == "" {
		return HistoryEntry{}, invalidHistory(number)
	}
	var entry HistoryEntry
	if err := json.Unmarshal(rows[0].Value, &entry); err != nil || entry.V != RecordVersion {
		return HistoryEntry{}, problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, "История правила имеет незнакомый формат")
	}
	return entry, nil
}

func invalidHistory(number int) *problem.Problem {
	p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "Версия истории не найдена или не последняя")
	p.Field = "historyNote.params.number"
	p.Params = map[string]any{"number": number}
	return p
}

func noteNumber(note *HistoryNote) (int, error) {
	if note == nil {
		return 0, nil
	}
	value, ok := note.Params["number"]
	if !ok {
		return 0, invalidHistory(0)
	}
	switch n := value.(type) {
	case float64:
		return int(n), nil
	case int:
		return n, nil
	case json.Number:
		parsed, err := strconv.Atoi(n.String())
		return parsed, err
	default:
		return 0, invalidHistory(0)
	}
}

func (s *Service) removeRecordAndHistory(ctx context.Context, id string) error {
	rows, err := s.kv.KVGet(ctx, nil, false)
	if err != nil {
		return err
	}
	keys := []string{RecordKey(id)}
	for _, row := range rows {
		if strings.HasPrefix(row.Key, HistoryPrefix(id)) {
			keys = append(keys, row.Key)
		}
	}
	_, err = s.kv.KVCommitBatch(ctx, nil, keys)
	return err
}

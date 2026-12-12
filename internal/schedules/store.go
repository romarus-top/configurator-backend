// Пакет schedules хранит расписания и режимы объекта в SharedKV.
package schedules

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/schedule"
)

const (
	SchedulePrefix = "schedules/"
	ModesKey       = "modes"
	CurrentKey     = "modes/current"
	recordVersion  = 1
	commitAttempts = 4
)

type KV interface {
	KVGet(context.Context, []ngp.KVRecord, bool) ([]ngp.KVRecord, error)
	KVCommitBatch(context.Context, []ngp.KVRecord, []string) (ngp.KVCommitResult, error)
}

type version struct {
	V     int    `json:"v"`
	Epoch string `json:"epoch"`
	N     uint64 `json:"n"`
	Seed  string `json:"seed,omitempty"`
}

func newVersion(seed string) version {
	var epoch [4]byte
	rand.Read(epoch[:])
	v := version{V: recordVersion, Epoch: hex.EncodeToString(epoch[:]), Seed: seed}
	if seed == "" {
		v.N = 1
	}
	return v
}

func (v version) token() string {
	if v.N == 0 {
		return v.Seed
	}
	return v.Epoch + "." + strconv.FormatUint(v.N, 10)
}

func (v version) bump() version {
	v.N++
	v.Seed = ""
	return v
}

type scheduleRecord struct {
	version
	schedule.Schedule
	// У removed нет проверки ревизии в NGP. Надгробие фиксирует удаление по CAS.
	Deleted bool `json:"deleted,omitempty"`
}

type modesRecord struct {
	version
	schedule.Modes
}

type currentRecord struct {
	V int `json:"v"`
	schedule.ManualMode
}

type stored[T any] struct {
	value T
	row   ngp.KVRecord
}

// SeedRecords сохраняет исходные поля набора, в том числе старые виды расписаний.
// До первой правки версия из набора служит If-Match в контрактных тестах.
func SeedRecords(items []schedule.Schedule, modes schedule.Modes) ([]ngp.KVRecord, error) {
	rows := make([]ngp.KVRecord, 0, len(items)+1)
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if !validUUID(item.ID) || seen[item.ID] {
			return nil, fmt.Errorf("неверный или повторный id расписания %q", item.ID)
		}
		seen[item.ID] = true
		v := newVersion(item.Version)
		item.Version = ""
		row, err := recordRow(SchedulePrefix+item.ID, "", scheduleRecord{version: v, Schedule: item})
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	v := newVersion(modes.Version)
	modes.Version = ""
	normalizeModes(&modes)
	row, err := recordRow(ModesKey, "", modesRecord{version: v, Modes: modes})
	if err != nil {
		return nil, err
	}
	return append(rows, row), nil
}

func recordRow(key, revision string, value any) (ngp.KVRecord, error) {
	raw, err := json.Marshal(value)
	return ngp.KVRecord{Key: key, Revision: revision, Value: raw}, err
}

func decodeRecord[T any](row ngp.KVRecord, out *T) error {
	if err := json.Unmarshal(row.Value, out); err != nil {
		return badRecord()
	}
	return nil
}

func badRecord() *problem.Problem {
	return problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, "Запись расписаний или режимов имеет незнакомый формат")
}

type snapshot struct {
	inputs    schedule.Inputs
	schedules map[string]stored[scheduleRecord]
	modes     stored[modesRecord]
	current   ngp.KVRecord
}

func (s *Service) readSnapshot(ctx context.Context) (snapshot, error) {
	rows, err := s.kv.KVGet(ctx, nil, false)
	if err != nil {
		return snapshot{}, err
	}
	out := snapshot{
		inputs:    schedule.Inputs{Schedules: map[string]schedule.Schedule{}},
		schedules: map[string]stored[scheduleRecord]{},
		modes:     emptyModes(),
	}
	for _, row := range rows {
		if row.Revision == "" {
			continue
		}
		switch {
		case row.Key == ModesKey:
			out.modes, err = decodeModes(row)
		case row.Key == CurrentKey:
			out.current = row
			var record currentRecord
			err = decodeRecord(row, &record)
			if err == nil && (record.V != recordVersion || record.Until.IsZero()) {
				err = badRecord()
			}
			out.inputs.Current = &record.ManualMode
		case strings.HasPrefix(row.Key, SchedulePrefix):
			record, e := decodeSchedule(row)
			if e != nil {
				return snapshot{}, e
			}
			if !record.value.Deleted {
				id := record.value.ID
				out.schedules[id] = record
				out.inputs.Schedules[id] = record.value.Schedule
			}
		}
		if err != nil {
			return snapshot{}, err
		}
	}
	out.inputs.Modes = out.modes.value.Modes
	if current := out.inputs.Current; current != nil && current.ModeID != nil && findMode(out.inputs.Modes, *current.ModeID) == nil {
		out.inputs.Current = nil
	}
	return out, nil
}

func emptyModes() stored[modesRecord] {
	return stored[modesRecord]{
		value: modesRecord{
			version: version{V: recordVersion, Seed: "0"},
			Modes:   schedule.Modes{Items: []schedule.ObjectMode{}, Version: "0"},
		},
		row: ngp.KVRecord{Key: ModesKey},
	}
}

func decodeSchedule(row ngp.KVRecord) (stored[scheduleRecord], error) {
	var record scheduleRecord
	if err := decodeRecord(row, &record); err != nil || record.V != recordVersion ||
		record.token() == "" || row.Key != SchedulePrefix+record.ID {
		return stored[scheduleRecord]{}, badRecord()
	}
	record.Schedule.Version = record.token()
	return stored[scheduleRecord]{value: record, row: row}, nil
}

func decodeModes(row ngp.KVRecord) (stored[modesRecord], error) {
	var record modesRecord
	// У старых данных built-in выводился по system. У записанного false другой смысл.
	var legacy struct {
		Items []struct {
			Builtin *bool `json:"builtin"`
		} `json:"items"`
	}
	if err := decodeRecord(row, &record); err != nil || record.V != recordVersion || record.token() == "" {
		return stored[modesRecord]{}, badRecord()
	}
	if err := decodeRecord(row, &legacy); err != nil {
		return stored[modesRecord]{}, err
	}
	for i := range record.Items {
		if legacy.Items[i].Builtin == nil {
			record.Items[i].Builtin = record.Items[i].System == "service"
		}
	}
	normalizeModes(&record.Modes)
	record.Modes.Version = record.token()
	return stored[modesRecord]{value: record, row: row}, nil
}

func normalizeModes(modes *schedule.Modes) {
	if modes.Items == nil {
		modes.Items = []schedule.ObjectMode{}
	}
	for i := range modes.Items {
		if modes.Items[i].Off.RuleIDs == nil {
			modes.Items[i].Off.RuleIDs = []string{}
		}
	}
}

func (s *Service) readSchedule(ctx context.Context, id string) (stored[scheduleRecord], error) {
	if !validUUID(id) {
		return stored[scheduleRecord]{}, notFound("Расписание не найдено")
	}
	row, err := s.readKey(ctx, SchedulePrefix+id)
	if err != nil {
		return stored[scheduleRecord]{}, err
	}
	if row.Revision == "" {
		return stored[scheduleRecord]{}, notFound("Расписание не найдено")
	}
	record, err := decodeSchedule(row)
	if err == nil && record.value.Deleted {
		return stored[scheduleRecord]{}, notFound("Расписание не найдено")
	}
	return record, err
}

func (s *Service) readKey(ctx context.Context, key string) (ngp.KVRecord, error) {
	rows, err := s.kv.KVGet(ctx, []ngp.KVRecord{{Key: key}}, false)
	if err != nil || len(rows) == 0 {
		return ngp.KVRecord{}, err
	}
	return rows[0], nil
}

func modesRowFor(record stored[modesRecord], next schedule.Modes, changed bool) (ngp.KVRecord, string, error) {
	v := record.value.version
	if record.row.Revision == "" {
		v = newVersion(v.Seed)
	}
	if changed {
		v = v.bump()
	}
	next.Version = ""
	row, err := recordRow(ModesKey, record.row.Revision, modesRecord{version: v, Modes: next})
	// Н-185: строку тех же байтов пишем только ради CAS-ревизии; адаптер не ждёт её новую ревизию —
	// на Hg и на подделке она не сменится (docs/dev-notes/ngp-ответы-3.4-пп.md).
	row.Unchanged = err == nil && record.row.Revision != "" && bytes.Equal(row.Value, record.row.Value)
	return row, v.token(), err
}

// commit перечитывает неизвестный исход и узнаёт уже применённый набор записей.
func (s *Service) commit(ctx context.Context, set []ngp.KVRecord, remove []string) (bool, error) {
	res, err := s.kv.KVCommitBatch(ctx, set, remove)
	if err == nil {
		return !res.Conflict, nil
	}
	keys := make([]ngp.KVRecord, 0, len(set)+len(remove))
	for _, row := range set {
		keys = append(keys, ngp.KVRecord{Key: row.Key})
	}
	for _, key := range remove {
		keys = append(keys, ngp.KVRecord{Key: key})
	}
	rows, readErr := s.kv.KVGet(ctx, keys, false)
	if readErr != nil {
		return false, err
	}
	actual := make(map[string]ngp.KVRecord, len(rows))
	for _, row := range rows {
		actual[row.Key] = row
	}
	for _, row := range set {
		if current := actual[row.Key]; current.Revision == row.Revision || !bytes.Equal(current.Value, row.Value) {
			return false, err
		}
	}
	for _, key := range remove {
		if actual[key].Revision != "" {
			return false, err
		}
	}
	return true, nil
}

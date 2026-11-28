package fakengp

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
)

const zeroSharedKVRevision = "0.0.0.0.0"

type sharedKVEntry struct {
	revision string
	value    []byte
	// echo — ревизия из запроса, которую снимок держит до echoUntil (Options.KVEchoLag).
	echo      string
	echoUntil time.Time
}

// visible — ревизия, которую отдаёт чтение: в окне эха — ревизия из запроса.
func (e sharedKVEntry) visible() string {
	if time.Now().Before(e.echoUntil) {
		return e.echo
	}
	return e.revision
}

func (e sharedKVEntry) echoing() bool { return time.Now().Before(e.echoUntil) }

// NGP: ../ngp.axxon/BL/NativeBL/SharedKVStorageService.cpp:23-36 — SharedKV живёт под roles/.
func sharedKVPrefix(prefix string) string {
	if prefix == "" {
		return "roles/"
	}
	return "roles/" + prefix + "/"
}

// sharedKVKeyConsistent — ключ SharedKV даёт согласованное ролевое имя: без «/», с точкой,
// непустые тип до первой точки и номер после неё. UNVERIFIED: как NGP делит ключ с несколькими
// точками; на стенде «op.x.1» принят (docs/dev-notes/работа/stand_probe_kv.out.txt).
func sharedKVKeyConsistent(key string) bool {
	if strings.ContainsAny(key, "/\\") {
		return false
	}
	dot := strings.IndexByte(key, '.')
	return dot > 0 && !strings.HasSuffix(key, ".")
}

func (s *Server) sharedKVOffline() bool {
	s.control.mu.Lock()
	defer s.control.mu.Unlock()
	return s.control.kvOffline
}

// NGP: ../ngp.axxon/BL/NativeBL/SharedKVStorageService.cpp:262-321 — Commit и его error_code в теле.
func (s *Server) Commit(ctx context.Context, req *configpb.SharedKVCommitRequest) (*configpb.SharedKVCommitResponse, error) {
	if s.sharedKVOffline() {
		return nil, status.Error(codes.Unavailable, "SharedKV offline")
	}
	if forwarded, resp, err := s.forwardKVCommit(ctx, req); forwarded {
		return resp, err
	}
	resp, err := s.commitLocal(req)
	if err == nil {
		s.scheduleReplicaSync()
	}
	return resp, err
}

func (s *Server) commitLocal(req *configpb.SharedKVCommitRequest) (*configpb.SharedKVCommitResponse, error) {
	prefix := sharedKVPrefix(req.GetPrefix())
	s.mu.Lock()
	defer s.mu.Unlock()

	conflict := &configpb.SharedKVCommitResponse{ErrorCode: configpb.SharedKVCommitResponse_EConflict}
	// NGP: ../ngp.axxon/CIS/InfraServer/ConfigSnapshot.cpp:377-381 — пустой changeset отклоняется.
	if len(req.GetSet()) == 0 && len(req.GetRemoved()) == 0 {
		return conflict, nil
	}

	// NGP: ../ngp.axxon/Primitives/CorbaHelpers/include/CorbaHelpers/ObjectName.h:263-311 — имя пакета
	// roles/<префикс>/<ключ> согласовано, только если ключ — один сегмент «Тип.Номер»; хранилище на Consul
	// иначе отвергает весь changeset (ConfigBackendConsul.cpp:101-104). Проверено на стенде этапа С (Ф-7).
	for _, record := range req.GetSet() {
		if !sharedKVKeyConsistent(record.GetKey()) {
			return conflict, nil
		}
	}
	for _, record := range req.GetRemoved() {
		if !sharedKVKeyConsistent(record.GetKey()) {
			return conflict, nil
		}
	}

	// NGP: ../ngp.axxon/CIS/InfraServer/ConfigSnapshot.cpp:425-439 — повтор ключа делает changeset некорректным.
	seen := make(map[string]bool, len(req.GetSet())+len(req.GetRemoved()))
	for _, record := range req.GetSet() {
		key := prefix + record.GetKey()
		if seen[key] {
			return conflict, nil
		}
		seen[key] = true
	}
	for _, record := range req.GetRemoved() {
		key := prefix + record.GetKey()
		if seen[key] {
			return conflict, nil
		}
		seen[key] = true
	}

	// NGP: ../ngp.axxon/CIS/InfraServer/ConfigSnapshot.cpp:383-419 — все ревизии set проверяются до фиксации группы.
	for _, record := range req.GetSet() {
		current, exists := s.kv[prefix+record.GetKey()]
		if exists {
			// Окно эха: снимок держит ревизию запроса, Consul — настоящую; не пройдёт ни одна.
			if current.echoing() || record.GetRevision() != current.revision {
				return conflict, nil
			}
		} else if record.GetRevision() != "" && record.GetRevision() != zeroSharedKVRevision {
			return conflict, nil
		}
	}

	echo := s.opts.KVEchoLag > 0
	changed := false
	hasEmptyValue := false
	for _, record := range req.GetSet() {
		current, exists := s.kv[prefix+record.GetKey()]
		// К1-1: пустой blob удаляет существующий ключ, а для отсутствующего не создаёт запись
		// (../ngp.axxon/CIS/InfraServer/ConfigBackendConsul.cpp:66-71).
		if len(record.GetValue()) == 0 {
			hasEmptyValue = true
			changed = changed || exists
			continue
		}
		if echo || !exists || !bytes.Equal(current.value, record.GetValue()) {
			changed = true
		}
	}
	for _, record := range req.GetRemoved() {
		if _, exists := s.kv[prefix+record.GetKey()]; exists {
			changed = true
			break
		}
	}
	// NGP: ../ngp.axxon/CIS/InfraServer/ConfigBackendHg.cpp:169-175 — no-op не создаёт фиксацию Hg.
	// Пустой set отсутствующего ключа отвечает updated с нулевой ревизией, но не будит watch
	// и не снимает эхо других ключей (К1-1, ConfigBackendConsul.cpp:66-71).
	if !changed {
		resp := &configpb.SharedKVCommitResponse{ErrorCode: configpb.SharedKVCommitResponse_EOK}
		if hasEmptyValue {
			for _, record := range req.GetSet() {
				if len(record.GetValue()) == 0 {
					resp.Updated = append(resp.Updated, &configpb.SharedKVRecordInfo{Key: record.GetKey(), Revision: zeroSharedKVRevision})
				}
			}
		}
		return resp, nil
	}

	if s.opts.KVEchoUntilNextWrite {
		// Новое изменение Consul будит watch: снимок получает настоящие ревизии всех ключей.
		for key, entry := range s.kv {
			if entry.echoing() {
				entry.echoUntil = time.Time{}
				s.kv[key] = entry
			}
		}
	}
	s.kvSeq++
	resp := &configpb.SharedKVCommitResponse{ErrorCode: configpb.SharedKVCommitResponse_EOK}
	var events []*eventspb.Event
	for _, record := range req.GetSet() {
		key := prefix + record.GetKey()
		current, exists := s.kv[key]
		// К1-1: пустое значение — удаление; updated возвращает 0.0.0.0.0 для отсутствующего
		// ключа и ревизию запроса при перезаписи существующего
		// (../ngp.axxon/CIS/InfraServer/ConfigBackendConsul.cpp:66-71).
		if len(record.GetValue()) == 0 {
			updated := zeroSharedKVRevision
			if exists {
				delete(s.kv, key)
				events = append(events, newSharedConfigChangedEvent(key, eventspb.SharedConfigChangedEvent_REMOVED, current.revision))
				updated = record.GetRevision()
			}
			resp.Updated = append(resp.Updated, &configpb.SharedKVRecordInfo{Key: record.GetKey(), Revision: updated})
			continue
		}
		if !echo && exists && bytes.Equal(current.value, record.GetValue()) {
			resp.Updated = append(resp.Updated, &configpb.SharedKVRecordInfo{Key: record.GetKey(), Revision: current.revision})
			continue
		}
		// UNVERIFIED: настоящую ревизию вычисляет Hg из node id; здесь 40 hex от счётчика, ключа и значения, без модели A→B→A.
		digest := sha1.Sum([]byte(strconv.FormatUint(s.kvSeq, 10) + "\x00" + key + "\x00" + string(record.GetValue())))
		revision := hex.EncodeToString(digest[:])
		entry := sharedKVEntry{revision: revision, value: bytes.Clone(record.GetValue())}
		updated := revision
		if echo && (exists || s.opts.KVCreateEchoesZero) {
			entry.echo, entry.echoUntil = record.GetRevision(), time.Now().Add(s.opts.KVEchoLag)
			if !exists {
				entry.echo = zeroSharedKVRevision
			}
			if s.opts.KVEchoUntilNextWrite {
				entry.echoUntil = time.Now().Add(time.Hour)
			}
			updated = entry.echo
		}
		s.kv[key] = entry
		action := eventspb.SharedConfigChangedEvent_CHANGED
		if !exists {
			action = eventspb.SharedConfigChangedEvent_ADDED
		} else {
			// Н-Р7: на узле записи локальное эхо существующего ключа сначала публикует ревизию
			// запроса, затем watch — новую; соседняя реплика видит только второе (sharedKVDiffEvents).
			// NGP: ../ngp.axxon/CIS/InfraServer/ConfigSnapshot.cpp:470-496, :575-630, ConfigCodec.cpp:325-343;
			// стенд — docs/dev-notes/работа/stand_m1_events.out.txt:52-56.
			events = append(events, newSharedConfigChangedEvent(key, action, record.GetRevision()))
		}
		events = append(events, newSharedConfigChangedEvent(key, action, revision))
		resp.Updated = append(resp.Updated, &configpb.SharedKVRecordInfo{Key: record.GetKey(), Revision: updated})
	}
	// NGP: ../ngp.axxon/CIS/InfraServer/ConfigSnapshot.cpp:421-423 — removed не проверяет ревизию.
	// К1-2: удалённый ключ даёт событие REMOVED, но не попадает в updated.
	for _, record := range req.GetRemoved() {
		key := prefix + record.GetKey()
		if current, exists := s.kv[key]; exists {
			delete(s.kv, key)
			events = append(events, newSharedConfigChangedEvent(key, eventspb.SharedConfigChangedEvent_REMOVED, current.revision))
		}
	}
	if s.replica.enabled.Load() {
		for _, event := range events {
			s.PublishEvent(event)
		}
	}
	return resp, nil
}

// NGP: ../ngp.axxon/BL/NativeBL/SharedKVStorageService.cpp:198-259 — prefix/items, stripped и поток порций.
func (s *Server) GetRecordsStream(req *configpb.GetRecordsStreamRequest, stream configpb.SharedKVStorageService_GetRecordsStreamServer) error {
	if s.sharedKVOffline() {
		return status.Error(codes.Unavailable, "SharedKV offline")
	}
	prefix := sharedKVPrefix(req.GetPrefix())
	type record struct {
		key      string
		revision string
		value    []byte
	}
	var records []record

	s.mu.Lock()
	if len(req.GetItems()) == 0 {
		for fullKey, entry := range s.kv {
			if strings.HasPrefix(fullKey, prefix) {
				item := record{key: strings.TrimPrefix(fullKey, prefix)}
				// NGP: ../ngp.axxon/BL/NativeBL/SharedKVStorageService.cpp:208-216 — stripped по префиксу отдаёт только имена.
				if req.GetView() != configpb.ESharedKVRecordView_ESHKV_STRIPPED {
					item.revision = entry.visible()
					item.value = entry.value
				}
				records = append(records, item)
			}
		}
		// NGP: ../ngp.axxon/CIS/InfraServer/ConfigRepo.cpp:393-401 — GetAllNames отдаёт отсортированные имена.
		sort.Slice(records, func(i, j int) bool { return records[i].key < records[j].key })
	} else {
		for _, requested := range req.GetItems() {
			entry, exists := s.kv[prefix+requested.GetKey()]
			// NGP: ../ngp.axxon/CIS/InfraServer/ConfigSnapshot.cpp:271-279 — совпавшая ревизия исключает запись из ответа.
			if exists && requested.GetRevision() == entry.visible() {
				continue
			}
			item := record{key: requested.GetKey()}
			if exists {
				item.revision = entry.visible()
				// NGP: ../ngp.axxon/BL/NativeBL/SharedKVStorageService.cpp:103-116,178-186,231 — stripped по items оставляет ревизию, но не Main.Data.
				if req.GetView() != configpb.ESharedKVRecordView_ESHKV_STRIPPED {
					item.value = entry.value
				}
			}
			records = append(records, item)
		}
	}
	s.mu.Unlock()

	for _, item := range records {
		info := &configpb.SharedKVRecordInfo{Key: item.key, Revision: item.revision}
		if len(item.value) == 0 {
			if err := stream.Send(&configpb.GetRecordsStreamResponse{Info: info}); err != nil {
				return err
			}
			continue
		}
		// NGP: ../ngp.axxon/BL/NativeBL/GrpcHelperFunctions.h:10-35 — 32 КиБ по умолчанию, chunk_size_kb в КиБ, индексы с нуля.
		chunkSize := int(req.GetChunkSizeKb() << 10)
		if chunkSize == 0 {
			chunkSize = 32 << 10
		}
		for offset, index := 0, uint64(0); offset < len(item.value); offset, index = offset+chunkSize, index+1 {
			end := min(offset+chunkSize, len(item.value))
			if err := stream.Send(&configpb.GetRecordsStreamResponse{
				Info:           info,
				TotalSizeBytes: uint64(len(item.value)),
				ChunkIndex:     index,
				ChunkData:      item.value[offset:end],
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// UNVERIFIED: HTTP-просмотр SharedKV — интерфейс тестового стенда, у NGP его нет.
func (s *Server) controlKVList(w http.ResponseWriter, r *http.Request) {
	prefix := sharedKVPrefix(r.URL.Query().Get("prefix"))
	type item struct {
		Key      string `json:"key"`
		Revision string `json:"revision"`
		Value    []byte `json:"value"`
	}
	result := struct {
		Items []item `json:"items"`
	}{Items: []item{}}
	s.mu.Lock()
	for fullKey, entry := range s.kv {
		if strings.HasPrefix(fullKey, prefix) {
			result.Items = append(result.Items, item{
				Key:      strings.TrimPrefix(fullKey, prefix),
				Revision: entry.revision,
				Value:    entry.value,
			})
		}
	}
	s.mu.Unlock()
	sort.Slice(result.Items, func(i, j int) bool { return result.Items[i].Key < result.Items[j].Key })
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		http.Error(w, "не удалось записать SharedKV", http.StatusInternalServerError)
	}
}

// UNVERIFIED: удаление SharedKV для сценариев — прямой доступ стенда без CAS и события.
func (s *Server) controlKVDelete(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil || body.Key == "" {
		http.Error(w, "нужен непустой key", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	delete(s.kv, sharedKVPrefix("configurator")+body.Key)
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

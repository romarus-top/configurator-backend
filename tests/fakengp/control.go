package fakengp

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"

	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
	"configurator-backend/tests/fakengp/data"
)

// controlBody — тело POST /control/reset.
type controlBody struct {
	Fixture            string          `json:"fixture"`
	FixturePatch       json.RawMessage `json:"fixturePatch"`
	ActAs              string          `json:"actAs"`
	NoDeviceSetup      bool            `json:"noDeviceSetup"`
	NoArchiveSetup     bool            `json:"noArchiveSetup"`
	NoCameraFullAccess bool            `json:"noCameraFullAccess"`
}

type apStreamFault struct {
	UnreachablePortion int `json:"unreachablePortion"`
	BreakAfterPortion  int `json:"breakAfterPortion"`
}

type controlState struct {
	mu         sync.Mutex
	generation uint64
	actor      string
	holdArmed  bool
	holdAfter  bool
	// holdMethod — RPC, который держит hold-change: ChangeConfig (по умолчанию) или ChangeGroups.
	holdMethod  string
	holdWaiting bool
	holdRelease chan struct{}
	// holdPeer — адрес вызывающего первого удержанного RPC (сценарий T-13 находит по нему процесс).
	holdPeer     string
	offlineNodes map[string]bool
	// nodeStates — состояние узла в EnumerateNodes после node-offline (О1-1); нет записи — по набору.
	nodeStates map[string]domainpb.NodeStateEnum_NodeState
	// nodeSeq — счётчик вызовов node-offline, nodeLast — номер последнего вызова узла:
	// отложенный конец возврата не перетирает более поздний вызов или сброс.
	nodeSeq       uint64
	nodeLast      map[string]uint64
	kvOffline     bool
	licenseLimits map[string]int
	// licenseInactive — служба лицензий не работает: IsPossibleToLaunch отвечает INACTIVE (З3-2).
	licenseInactive bool
	licenseCustom   bool
	licenseGlobal   []License
	licenseAcquired map[string][]License
	failNext        map[string]int
	failAfter       map[string]bool
	apStream        apStreamFault
	aclDelay        time.Duration
	formatDuration  time.Duration
	volumeRemount   time.Duration
	bookmarkDelay   time.Duration
	backupLostReply bool
	disks           map[diskSpaceKey]diskSpace
	exportDelay     time.Duration
	exportFail      bool
	// exportNoRecording — принудительный пустой архивный интервал; подделка истории F7 не имеет.
	exportNoRecording bool
	// warmUntil и unavailable — прогрев и частичный ответ стенда бакенда (Т10): подделка их только
	// хранит и отдаёт в GET /control/state, чтобы флаг видели все экземпляры бакенда.
	warmUntil   *time.Time
	unavailable json.RawMessage
}

// ControlHandler — HTTP-управление поддельным NGP (в 0.0 слушает 127.0.0.1:21110).
// POST /control/reset {"fixture","fixturePatch","actAs"}: one-domain → 200 {}, другое имя → 404,
// ошибка патча или тела → 400, неизвестный actAs → 404. Выданные токены сброс не затрагивает (Server.Load).
// POST /control/edit меняет камеру, POST /control/events применяет device.signal и device.lost.
// GET /control/state возвращает поколение успешных сбросов, логин actAs и состояние stand набора.
// UNVERIFIED: интерфейс управления придуман для стенда, у настоящего NGP его нет.
func (s *Server) ControlHandler() http.Handler {
	state := &s.control
	mux := http.NewServeMux()
	mux.HandleFunc("GET /control/state", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		s.mu.Lock()
		stand := StandState{}
		if s.store != nil {
			stand = s.store.Stand
		}
		s.mu.Unlock()
		state.mu.Lock()
		defer state.mu.Unlock()
		if err := json.NewEncoder(w).Encode(struct {
			Generation    uint64          `json:"generation"`
			Actor         string          `json:"actor"`
			Stand         StandState      `json:"stand"`
			Subscriptions []string        `json:"subscriptions"`
			WarmUntil     *time.Time      `json:"warmUntil,omitempty"`
			Unavailable   json.RawMessage `json:"unavailable,omitempty"`
		}{Generation: state.generation, Actor: state.actor, Stand: stand, Subscriptions: s.notifier.ids(),
			WarmUntil: state.warmUntil, Unavailable: state.unavailable}); err != nil {
			slog.Error("fakengp: не удалось записать состояние стенда", "error", err)
		}
	})
	// POST /control/act-as {"login"} — testActAs (Т13): меняет логин сессии стенда без сброса данных;
	// логина нет среди пользователей набора — 404. Выключенная учётка принимается, как в сбросе.
	mux.HandleFunc("POST /control/act-as", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Login string `json:"login"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.Login == "" {
			http.Error(w, "тело act-as", http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		known := false
		if s.store != nil {
			for _, user := range s.store.Users {
				if user.Login == body.Login {
					known = true
					break
				}
			}
		}
		s.mu.Unlock()
		if !known {
			http.Error(w, "неизвестный логин", http.StatusNotFound)
			return
		}
		state.mu.Lock()
		state.actor = body.Login
		state.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	// POST /control/warmup {"until": RFC 3339} и POST /control/partial {"unavailable": [...]} — флаги
	// стенда бакенда (Т10); проверку тела делает бакенд, подделка только хранит.
	mux.HandleFunc("POST /control/warmup", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Until time.Time `json:"until"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
			http.Error(w, "некорректное тело: "+err.Error(), http.StatusBadRequest)
			return
		}
		state.mu.Lock()
		state.warmUntil = &body.Until
		state.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /control/partial", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Unavailable json.RawMessage `json:"unavailable"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
			http.Error(w, "некорректное тело: "+err.Error(), http.StatusBadRequest)
			return
		}
		state.mu.Lock()
		state.unavailable = nil
		if s := string(body.Unavailable); s != "" && s != "null" && s != "[]" {
			state.unavailable = body.Unavailable
		}
		state.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /control/calls", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var calls any
		if r.URL.Query().Get("details") == "1" {
			s.mu.Lock()
			calls = struct {
				Counts          map[string]int `json:"counts"`
				Origins         []callOrigin   `json:"origins"`
				APStreamByLogin map[string]int `json:"apStreamByLogin"`
			}{s.copyCallsLocked(), append([]callOrigin{}, s.callOrigins...), maps.Clone(s.apStreamByLogin)}
			s.mu.Unlock()
		} else {
			calls = s.Calls()
		}
		if err := json.NewEncoder(w).Encode(calls); err != nil {
			slog.Error("fakengp: не удалось записать счётчики RPC", "error", err)
		}
	})
	mux.HandleFunc("POST /control/calls/reset", func(w http.ResponseWriter, _ *http.Request) {
		s.ResetCalls()
		w.WriteHeader(http.StatusNoContent)
	})
	s.registerJournalControls(mux)
	s.registerVisibilityControls(mux)
	// UNVERIFIED: управление временем и внешним читателем поиска — интерфейс подделки, не NGP.
	mux.HandleFunc("POST /control/discovery", s.controlDiscovery)
	mux.HandleFunc("POST /control/license", s.controlLicense)
	mux.HandleFunc("POST /control/server", s.controlServer)
	mux.HandleFunc("GET /control/discovery", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		nodes, err := s.controlDiscoveryNodes(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		if err := json.NewEncoder(w).Encode(map[string]any{"nodes": nodes}); err != nil {
			slog.Error("fakengp: не удалось записать состояние поиска", "error", err)
		}
	})
	mux.HandleFunc("GET /control/kv", s.controlKVList)
	mux.HandleFunc("POST /control/kv/delete", s.controlKVDelete)
	// UNVERIFIED: потеря SharedKV одной репликой — управление стендом для T-07.
	mux.HandleFunc("POST /control/kv/offline", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Offline bool `json:"offline"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
			http.Error(w, "некорректное тело: "+err.Error(), http.StatusBadRequest)
			return
		}
		state.mu.Lock()
		state.kvOffline = body.Offline
		state.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /control/reset", func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		var b controlBody
		if err == nil {
			err = json.Unmarshal(raw, &b)
		}
		if err != nil {
			http.Error(w, "некорректное тело: "+err.Error(), http.StatusBadRequest)
			return
		}
		if b.Fixture != "one-domain" {
			http.Error(w, "неизвестный набор", http.StatusNotFound)
			return
		}
		st, err := LoadFixtureLayers(data.OneDomain, s.opts.FixtureExtra, b.FixturePatch)
		if err != nil {
			http.Error(w, "патч набора: "+err.Error(), http.StatusBadRequest)
			return
		}
		if b.ActAs != "" {
			// Намеренно: выключенная учётка принимается для теста отказа входа; consolem выбирает enabled (api-read.js:183-189).
			known := false
			for _, user := range st.Users {
				if user.Login == b.ActAs {
					known = true
					break
				}
			}
			if !known {
				http.Error(w, "неизвестный логин", http.StatusNotFound)
				return
			}
		}
		s.setHoldChange(false)
		if err := s.Load(st); err != nil {
			http.Error(w, "загрузка набора: "+err.Error(), http.StatusInternalServerError)
			return
		}
		s.mu.Lock()
		s.opts.NoDeviceSetup = b.NoDeviceSetup
		s.opts.NoArchiveSetup = b.NoArchiveSetup
		s.opts.NoCameraFullAccess = b.NoCameraFullAccess
		clear(s.kv)
		s.kvSeq = 0
		s.seedSharedKVLocked()
		clear(s.formats)
		clear(s.volumeRemounts)
		clear(s.storageCreated)
		clear(s.exports)
		clear(s.telemetry)
		clear(s.telemetryPresets)
		clear(s.telemetryMoves)
		s.telemetrySeq = 0
		// clear у среза обнуляет элементы, но не длину: журнал сбрасываем присваиванием.
		s.textEvents = nil
		s.seedPosSamplesLocked()
		clear(s.historyIntervals)
		clear(s.historyTryLater)
		clear(s.historyReadyAt)
		clear(s.bookmarks)
		clear(s.backups)
		clear(s.volumeData)
		s.mu.Unlock()
		s.DisconnectEventChannels()
		s.SetEventDelay(0)
		s.notifier.mu.Lock()
		clear(s.notifier.cached)
		s.notifier.mu.Unlock()
		state.mu.Lock()
		state.actor = b.ActAs
		clear(state.offlineNodes)
		clear(state.nodeStates)
		clear(state.nodeLast)
		state.kvOffline = false
		clear(state.licenseLimits)
		state.licenseInactive = false
		state.licenseCustom = false
		state.licenseGlobal = nil
		state.licenseAcquired = nil
		clear(state.failNext)
		clear(state.failAfter)
		state.apStream = apStreamFault{}
		state.aclDelay = 0
		state.formatDuration = 0
		state.volumeRemount = time.Second
		state.bookmarkDelay = time.Second
		state.backupLostReply = false
		clear(state.disks)
		state.exportDelay = defaultExportDelay
		state.exportFail = false
		state.exportNoRecording = false
		state.warmUntil = nil
		state.unavailable = nil
		state.generation++
		state.mu.Unlock()
		s.notifier.clearDroppedTypes()
		s.resetDiscovery()
		s.resetLogLevels()
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte("{}")); err != nil {
			slog.Error("fakengp: не удалось записать ответ сброса", "error", err)
		}
	})
	// UNVERIFIED: чтение config_etag — интерфейс стенда для проверки соседа по пакету T-03.
	mux.HandleFunc("GET /control/camera", func(w http.ResponseWriter, r *http.Request) {
		uid := r.URL.Query().Get("uid")
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.store != nil {
			for _, camera := range s.store.Cameras {
				if camera.VideoAP == uid {
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(struct {
						UID        string `json:"uid"`
						DeviceUID  string `json:"deviceUid"`
						ConfigETag string `json:"configEtag"`
					}{UID: camera.VideoAP, DeviceUID: camera.DeviceUID, ConfigETag: camera.ConfigETag})
					return
				}
			}
		}
		http.Error(w, "камера не найдена", http.StatusNotFound)
	})
	// UNVERIFIED: привязки камеры и состояние PTZ — чтение состояния подделки для сценариев A8, у NGP такой ручки нет.
	mux.HandleFunc("GET /control/archive-contexts", s.controlArchiveContexts)
	mux.HandleFunc("GET /control/telemetry", s.controlTelemetry)
	mux.HandleFunc("POST /control/edit", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Op     string `json:"op"`
			UID    string `json:"uid"`
			Name   string `json:"name"`
			Field  string `json:"field"`
			Value  any    `json:"value"`
			Direct bool   `json:"direct"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
			http.Error(w, "некорректное тело: "+err.Error(), http.StatusBadRequest)
			return
		}
		if body.Op != "rename" && body.Op != "disable" && body.Op != "enable" && body.Op != "delete" && body.Op != "set" {
			http.Error(w, "неизвестная операция", http.StatusBadRequest)
			return
		}
		if body.Op == "rename" && body.Name == "" {
			http.Error(w, "для rename нужно name", http.StatusBadRequest)
			return
		}
		if body.Op == "set" && !body.Direct {
			http.Error(w, "для set нужно direct=true", http.StatusBadRequest)
			return
		}
		value, valueIsString := body.Value.(string)
		if body.Op == "set" && !valueIsString {
			http.Error(w, "для set нужно строковое value", http.StatusBadRequest)
			return
		}

		s.mu.Lock()
		defer s.mu.Unlock()
		if s.store == nil {
			http.Error(w, "камера не найдена", http.StatusNotFound)
			return
		}
		cameraIndex := -1
		for i := range s.store.Cameras {
			if s.store.Cameras[i].VideoAP == body.UID {
				cameraIndex = i
				break
			}
		}
		if cameraIndex < 0 {
			http.Error(w, "камера не найдена", http.StatusNotFound)
			return
		}
		var events []*eventspb.Event
		if body.Op == "set" {
			var ok bool
			events, ok = s.store.setCameraField(cameraIndex, body.Field, value)
			if !ok {
				http.Error(w, "неизвестное поле", http.StatusBadRequest)
				return
			}
		} else {
			events = s.store.editCamera(cameraIndex, body.Op, body.Name)
		}
		for _, event := range events {
			s.PublishEvent(event)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}"))
	})
	mux.HandleFunc("POST /control/events", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Type        string `json:"type"`
			DeviceID    string `json:"deviceId"`
			Online      any    `json:"online"`
			AccessPoint string `json:"accessPoint"`
			Armed       any    `json:"armed"`
			Login       string `json:"login"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
			http.Error(w, "некорректное тело: "+err.Error(), http.StatusBadRequest)
			return
		}
		if body.Type == "device.lost" {
			s.controlDeviceLost(w, body.DeviceID)
			return
		}
		if body.Type == "camera.arm" {
			armed, ok := body.Armed.(bool)
			if body.AccessPoint == "" || !ok {
				http.Error(w, "camera.arm: нужны accessPoint и логическое armed", http.StatusUnprocessableEntity)
				return
			}
			s.publishCameraArm(body.AccessPoint, armed, body.Login)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("{}"))
			return
		}
		online, ok := body.Online.(bool)
		if body.Type != "device.signal" || !ok {
			http.Error(w, "нужны type=device.signal и логическое online или type=device.lost", http.StatusUnprocessableEntity)
			return
		}

		s.mu.Lock()
		defer s.mu.Unlock()
		if s.store == nil {
			http.Error(w, "камера не найдена", http.StatusNotFound)
			return
		}
		for i := range s.store.Cameras {
			camera := &s.store.Cameras[i]
			if camera.VideoAP != body.DeviceID {
				continue
			}
			if online {
				camera.Link = "online"
			} else {
				camera.Link = "offline"
			}
			event := newObjectActivatedEvent(camera.VideoAP, camera.NodeUID, online)
			s.PublishCachedEvent(objectActivatedCacheTag(camera.VideoAP), event)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("{}"))
			return
		}
		http.Error(w, "камера не найдена", http.StatusNotFound)
	})
	// POST /control/events/break {"ms": 1…60000} — разрыв подписок на ms миллисекунд (сценарий A2).
	mux.HandleFunc("POST /control/events/break", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			MS int `json:"ms"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
			http.Error(w, "некорректное тело: "+err.Error(), http.StatusBadRequest)
			return
		}
		if body.MS < 1 || body.MS > 60000 {
			http.Error(w, "ms — от 1 до 60000", http.StatusBadRequest)
			return
		}
		s.BreakEventChannels(time.Duration(body.MS) * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}"))
	})
	// POST /control/events/delay {"delayMs": 0…60000} — задержка пакетов событий подписки (В1, ADR-024).
	// Средство сценариев гонки между экземплярами бакенда, не API NGP; POST /control/reset сбрасывает её в 0.
	mux.HandleFunc("POST /control/events/delay", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			DelayMS *int `json:"delayMs"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
			http.Error(w, "некорректное тело: "+err.Error(), http.StatusBadRequest)
			return
		}
		if body.DelayMS == nil || *body.DelayMS < 0 || *body.DelayMS > 60000 {
			http.Error(w, "delayMs — от 0 до 60000", http.StatusBadRequest)
			return
		}
		s.SetEventDelay(time.Duration(*body.DelayMS) * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}"))
	})
	// UNVERIFIED: node-offline, token-ttl и replicas — управление тестовым стендом, не API NGP.
	mux.HandleFunc("POST /control/node-offline", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Node    string `json:"node"`
			Offline bool   `json:"offline"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.Node == "" {
			http.Error(w, "нужен непустой node", http.StatusBadRequest)
			return
		}
		if _, known := s.serverUnit(body.Node); !known {
			http.Error(w, "узел не найден", http.StatusNotFound)
			return
		}
		s.setNodeOffline(body.Node, body.Offline)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /control/token-ttl", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Seconds int64 `json:"seconds"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.Seconds < 1 || body.Seconds > 86400 {
			http.Error(w, "seconds — от 1 до 86400", http.StatusBadRequest)
			return
		}
		// NGP: ../ngp.axxon/Vendor/RuntimeConfig/src/Envar.cpp:1431-1446 — срок токена настраивается на узле.
		s.mu.Lock()
		s.opts.TokenTTL = time.Duration(body.Seconds) * time.Second
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	// UNVERIFIED: снимок зон подделки — управление стендом для сценария T-13 (сравнение до и после поздней записи).
	mux.HandleFunc("GET /control/timezones", func(w http.ResponseWriter, r *http.Request) {
		resp, _ := (tzServer{s: s}).ListTimeZones(r.Context(), &tzpb.ListTimeZonesRequest{View: tzpb.ListTimeZonesRequest_VIEW_MODE_FULL})
		raw, err := protojson.Marshal(resp)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
	})
	mux.HandleFunc("POST /control/timezones/drop-next", func(w http.ResponseWriter, _ *http.Request) {
		s.DropNextTimezoneUpdate()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /control/replicas", s.controlReplicas)
	mux.HandleFunc("GET /control/security", s.controlSecurityGet)
	mux.HandleFunc("POST /control/security", s.controlSecurityPost)
	mux.HandleFunc("GET /control/macros", s.controlMacrosGet)
	mux.HandleFunc("POST /control/macros", s.controlMacrosPost)
	mux.HandleFunc("POST /control/internal/replica-snapshot", s.controlReplicaSnapshot)
	mux.HandleFunc("POST /control/internal/security/{method}", s.controlInternalSecurity)
	mux.HandleFunc("POST /control/internal/macros/{method}", s.controlInternalMacros)
	mux.HandleFunc("POST /control/internal/macro-events", s.controlInternalMacroEvents)
	mux.HandleFunc("POST /control/internal/change-timezones", s.controlInternalChangeTimezones)
	mux.HandleFunc("POST /control/internal/logic-snapshot", s.controlLogicSnapshot)
	mux.HandleFunc("POST /control/internal/change-config", s.controlInternalChangeConfig)
	mux.HandleFunc("POST /control/internal/shared-kv-commit", s.controlInternalKVCommit)
	mux.HandleFunc("POST /control/internal/membership", s.controlInternalMembership)
	mux.HandleFunc("POST /control/internal/change-groups", s.controlInternalChangeGroups)
	mux.HandleFunc("POST /control/internal/export-state", s.controlInternalExportState)
	mux.HandleFunc("POST /control/internal/export-stop", s.controlInternalExportStop)
	mux.HandleFunc("POST /control/internal/export-destroy", s.controlInternalExportDestroy)
	mux.HandleFunc("POST /control/internal/export-list", s.controlInternalExportList)
	mux.HandleFunc("POST /control/internal/export-download", s.controlInternalExportDownload)
	mux.HandleFunc("POST /control/internal/discovery", s.controlInternalDiscovery)
	mux.HandleFunc("POST /control/text-event", s.controlTextEvent)
	// UNVERIFIED: задержка, отказ и отсутствие записи — управление поддельным ExportService.
	// Само завершение за 3–4 с подтверждено docs/dev-notes/работа/stand_p21_export.out.txt:26-42;
	// отсутствие записи — :319-342; ручка нужна, потому что история F7 в этом наборе не моделируется.
	mux.HandleFunc("POST /control/export-delay", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			MS int `json:"ms"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.MS < 0 || body.MS > 600000 {
			http.Error(w, "ms — от 0 до 600000", http.StatusBadRequest)
			return
		}
		state.mu.Lock()
		state.exportDelay = time.Duration(body.MS) * time.Millisecond
		state.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /control/export-fail", func(w http.ResponseWriter, r *http.Request) {
		state.mu.Lock()
		state.exportFail = true
		state.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /control/export-no-recording", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			On bool `json:"on"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
			http.Error(w, "некорректное тело: "+err.Error(), http.StatusBadRequest)
			return
		}
		state.mu.Lock()
		state.exportNoRecording = body.On
		state.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	// UNVERIFIED: удержание ChangeConfig — интерфейс тестового стенда для сценария неизвестного исхода.
	mux.HandleFunc("POST /control/hold-change", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			On     bool   `json:"on"`
			After  bool   `json:"after"`
			Method string `json:"method"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
			http.Error(w, "некорректное тело: "+err.Error(), http.StatusBadRequest)
			return
		}
		if body.Method == "" {
			body.Method = holdChangeConfig
		}
		if body.Method != holdChangeConfig && body.Method != holdChangeGroups && body.Method != holdChangeTimeZones {
			http.Error(w, "method — ChangeConfig, ChangeGroups или ChangeTimeZones", http.StatusBadRequest)
			return
		}
		s.setHoldMode(body.On, body.After, body.Method)
		w.WriteHeader(http.StatusNoContent)
	})
	// UNVERIFIED: текущий узел подделки — управление стендом; у NGP это узел, к которому подключён
	// клиент (iss токена, ../ngp.axxon/CIS/SecurityManager/TokenManager.cpp:52-53). Пустой node —
	// узел по набору (currentNodeLocked).
	mux.HandleFunc("POST /control/current-node", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Node string `json:"node"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
			http.Error(w, "некорректное тело: "+err.Error(), http.StatusBadRequest)
			return
		}
		node := strings.TrimPrefix(body.Node, "hosts/")
		if node != "" {
			if _, known := s.serverUnit(node); !known {
				http.Error(w, "узел не найден", http.StatusNotFound)
				return
			}
		}
		s.mu.Lock()
		s.currentNode = node
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /control/hold-change", func(w http.ResponseWriter, _ *http.Request) {
		state.mu.Lock()
		waiting, peer := state.holdWaiting, state.holdPeer
		state.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Waiting bool   `json:"waiting"`
			Peer    string `json:"peer,omitempty"`
		}{Waiting: waiting, Peer: peer})
	})
	// UNVERIFIED: предел лицензии, длительность форматирования и отказ N-го вызова — управление стендом.
	mux.HandleFunc("POST /control/license-limit", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Service string         `json:"service"`
			Limit   *int           `json:"limit"`
			Limits  map[string]int `json:"limits"`
			// Inactive — служба лицензий не работает (стенд после конца демо-режима, З3-2).
			Inactive *bool `json:"inactive"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
			http.Error(w, "некорректное тело: "+err.Error(), http.StatusBadRequest)
			return
		}
		state.mu.Lock()
		if state.licenseLimits == nil {
			state.licenseLimits = map[string]int{}
		}
		for service, limit := range body.Limits {
			state.licenseLimits[service] = limit
		}
		if body.Service != "" && body.Limit != nil {
			state.licenseLimits[body.Service] = *body.Limit
		}
		if body.Inactive != nil {
			state.licenseInactive = *body.Inactive
		}
		state.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /control/format-duration", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			MS int `json:"ms"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.MS < 0 || body.MS > 60000 {
			http.Error(w, "ms — от 0 до 60000", http.StatusBadRequest)
			return
		}
		state.mu.Lock()
		state.formatDuration = time.Duration(body.MS) * time.Millisecond
		state.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	// UNVERIFIED: настраиваемые диски — интерфейс управления подделкой, не API NGP.
	mux.HandleFunc("POST /control/disks", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Node     string `json:"node"`
			Path     string `json:"path"`
			Capacity uint64 `json:"capacity"`
			Free     uint64 `json:"free"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.Node == "" || body.Path == "" || body.Free > body.Capacity {
			http.Error(w, "нужны node, path и free <= capacity", http.StatusBadRequest)
			return
		}
		state.mu.Lock()
		if state.disks == nil {
			state.disks = map[diskSpaceKey]diskSpace{}
		}
		state.disks[diskSpaceKey{node: strings.TrimPrefix(body.Node, "hosts/"), path: body.Path}] = diskSpace{capacity: body.Capacity, free: body.Free}
		state.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	// UNVERIFIED: интерфейс управления подделкой; длительность перемонтирования подтверждена стендом
	// (docs/dev-notes/работа/stand_p13b_space_volro.out.txt:243-246).
	mux.HandleFunc("POST /control/volume-remount", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			MS int `json:"ms"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.MS < 0 || body.MS > 60000 {
			http.Error(w, "ms — от 0 до 60000", http.StatusBadRequest)
			return
		}
		state.mu.Lock()
		state.volumeRemount = time.Duration(body.MS) * time.Millisecond
		state.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	// UNVERIFIED: /control/bookmark-delay — задержка видимости новых отметок; тело {"ms":100}.
	mux.HandleFunc("POST /control/bookmark-delay", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			MS int `json:"ms"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.MS < 0 || body.MS > 60000 {
			http.Error(w, "ms — от 0 до 60000", http.StatusBadRequest)
			return
		}
		state.mu.Lock()
		state.bookmarkDelay = time.Duration(body.MS) * time.Millisecond
		state.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	// UNVERIFIED: /control/history — управление интервалами и TRY_LATER источника, у NGP такой ручки нет.
	// Тело: {"source":"<StorageSource>","intervals":[[begin,end],...],"tryLater":false};
	// intervals заменяет список, если поле передано; tryLater=false снимает режим ожидания.
	mux.HandleFunc("POST /control/history", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Source    string      `json:"source"`
			Intervals *[][2]int64 `json:"intervals"`
			TryLater  bool        `json:"tryLater"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil || body.Source == "" {
			http.Error(w, "нужен непустой source и корректные intervals", http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.historyIntervals == nil {
			s.historyIntervals = map[string][]archiveHistoryInterval{}
		}
		if s.historyTryLater == nil {
			s.historyTryLater = map[string]bool{}
		}
		if body.Intervals != nil {
			intervals := make([]archiveHistoryInterval, 0, len(*body.Intervals))
			for _, interval := range *body.Intervals {
				intervals = append(intervals, archiveHistoryInterval{begin: interval[0], end: interval[1]})
			}
			s.historyIntervals[body.Source] = intervals
		}
		if body.TryLater {
			s.historyTryLater[body.Source] = true
		} else {
			delete(s.historyTryLater, body.Source)
		}
		delete(s.historyReadyAt, body.Source)
		w.WriteHeader(http.StatusNoContent)
	})
	// UNVERIFIED: /control/backup-lost-reply {"on":true} — следующий MakeBackup применяется,
	// но отвечает DEADLINE_EXCEEDED; on=false только выключает режим.
	mux.HandleFunc("POST /control/backup-lost-reply", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			On bool `json:"on"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
			http.Error(w, "некорректное тело: "+err.Error(), http.StatusBadRequest)
			return
		}
		state.mu.Lock()
		state.backupLostReply = body.On
		state.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /control/fail-next", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Method string `json:"method"`
			Call   string `json:"call"`
			RPC    string `json:"rpc"`
			N      int    `json:"n"`
			After  bool   `json:"after"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
			http.Error(w, "некорректное тело: "+err.Error(), http.StatusBadRequest)
			return
		}
		method := body.Method
		if method == "" {
			method = body.Call
		}
		if method == "" {
			method = body.RPC
		}
		if method == "" || body.N < 1 {
			http.Error(w, "нужны method и n >= 1", http.StatusBadRequest)
			return
		}
		state.mu.Lock()
		if state.failNext == nil {
			state.failNext = map[string]int{}
		}
		state.failNext[method] = body.N
		if state.failAfter == nil {
			state.failAfter = map[string]bool{}
		}
		state.failAfter[method] = body.After
		state.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}

func (s *Server) consumeFailNext(fullMethod string) error {
	state := &s.control
	state.mu.Lock()
	defer state.mu.Unlock()
	for method, remaining := range state.failNext {
		if method != fullMethod && !strings.HasSuffix(fullMethod, "/"+method) {
			continue
		}
		if state.failAfter[method] {
			continue
		}
		if remaining <= 1 {
			delete(state.failNext, method)
			return status.Error(codes.Unavailable, "injected failure")
		}
		state.failNext[method] = remaining - 1
	}
	return nil
}

func (s *Server) consumeFailAfter(fullMethod string) error {
	state := &s.control
	state.mu.Lock()
	defer state.mu.Unlock()
	for method, remaining := range state.failNext {
		if !state.failAfter[method] || (method != fullMethod && !strings.HasSuffix(fullMethod, "/"+method)) {
			continue
		}
		if remaining <= 1 {
			delete(state.failNext, method)
			delete(state.failAfter, method)
			return status.Error(codes.Unavailable, "injected failure after apply")
		}
		state.failNext[method] = remaining - 1
	}
	return nil
}

func (st *Store) editCamera(index int, op, name string) []*eventspb.Event {
	camera := &st.Cameras[index]
	switch op {
	case "rename":
		st.setCameraName(index, name)
	case "disable", "enable":
		camera.Props["enabled"] = op == "enable"
	case "delete":
		return st.deleteCamera(index)
	}

	return st.finishCameraChange(index, true)
}

// setCameraName — правка имени через управление (/control/edit rename): имя получают и канал, и
// устройство, как было до раздельных имён (Р-ПП-2).
// UNVERIFIED: что пишет клиент AxxonNext при переименовании камеры — только DeviceIpint
// (../axxonnext.ui/Src/System/ITV.System.Configuration.Controllers/Devices/Descriptors/CameraTypeDescriptor.cs:55, :301-305)
// или и канал, — на стенде не проверено.
func (st *Store) setCameraName(index int, name string) {
	camera := &st.Cameras[index]
	camera.ChannelProps["display_name"] = name
	if camera.DeviceProps != nil {
		camera.DeviceProps["display_name"] = name
	}
	st.setCameraDisplayName(index, name)
}

// deviceDisplayName — сырое имя DeviceIpint. Без записанного имени устройство называется как камера набора.
func deviceDisplayName(camera Camera) string {
	if name, ok := camera.DeviceProps["display_name"].(string); ok {
		return name
	}
	return camera.Name
}

// channelDisplayName — сырое имя VideoChannel.
func channelDisplayName(camera Camera) string {
	if name, ok := camera.ChannelProps["display_name"].(string); ok {
		return name
	}
	return camera.Name
}

// refreshDeviceCameraNames пересчитывает имена камер устройства по правилу NGP: имя канала, а при
// пустом имени канала и одном канале — имя устройства
// (../ngp.axxon/BL/NativeBL/FriendlyNameDecorator.cpp:160-170, ComponentModel.cpp:2144-2147).
func (st *Store) refreshDeviceCameraNames(deviceUID string) {
	var indexes []int
	for i := range st.Cameras {
		if st.Cameras[i].DeviceUID == deviceUID {
			indexes = append(indexes, i)
		}
	}
	for _, i := range indexes {
		camera := st.Cameras[i]
		name := channelDisplayName(camera)
		if device := deviceDisplayName(camera); name == "" && device != "" && len(indexes) == 1 {
			name = device
		}
		if name != camera.Name {
			st.setCameraDisplayName(i, name)
		}
	}
}

// setCameraDisplayName меняет имя камеры в ListCameras и в индексах набора, не трогая сырые имена.
func (st *Store) setCameraDisplayName(index int, name string) {
	camera := &st.Cameras[index]
	if _, ok := camera.DeviceProps["display_name"]; !ok && camera.DeviceProps != nil {
		// Имя устройства до правки — прежнее имя камеры набора: фиксируем его до смены camera.Name.
		camera.DeviceProps["display_name"] = camera.Name
	}
	if _, ok := camera.ChannelProps["display_name"]; !ok && camera.ChannelProps != nil {
		camera.ChannelProps["display_name"] = camera.Name
	}
	camera.Name = name
	for i := range st.Units {
		if st.Units[i].UID == camera.UID {
			st.Units[i].Name = name
		}
	}
	unit := st.byUID[camera.UID]
	unit.Name = name
	st.byUID[camera.UID] = unit
	for node, units := range st.byServer {
		for i := range units {
			if units[i].UID == camera.UID {
				units[i].Name = name
			}
		}
		st.byServer[node] = units
	}
}

// controlDeviceLost — device.lost (К2): объект deviceId пропал мимо бакенда. Детектор удаляется, как
// через ChangeConfig (removeDetector), камера — как POST /control/edit delete (deleteCamera); события
// удаления уходят всем подписчикам. Эталон — ../consolem/api/server.js:6611-6613.
func (s *Server) controlDeviceLost(w http.ResponseWriter, deviceID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var events []*eventspb.Event
	if s.store != nil {
		for i := range s.store.Detectors {
			if s.store.Detectors[i].UID == deviceID {
				events = s.store.removeDetector(i)
				break
			}
		}
		for i := 0; events == nil && i < len(s.store.Cameras); i++ {
			if s.store.Cameras[i].VideoAP == deviceID {
				events = s.store.deleteCamera(i)
			}
		}
	}
	if events == nil {
		http.Error(w, "устройство не найдено", http.StatusNotFound)
		return
	}
	for _, event := range events {
		s.PublishEvent(event)
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte("{}"))
}

func (st *Store) deleteCamera(index int) []*eventspb.Event {
	camera := st.Cameras[index]
	var detectors []Detector
	for _, detector := range st.Detectors {
		if detector.CameraRef == camera.VideoAP {
			detectors = append(detectors, detector)
		}
	}

	removedUIDs := map[string]bool{camera.UID: true}
	for _, stream := range camera.Streams {
		removedUIDs[stream.UID] = true
	}
	for _, detector := range detectors {
		removedUIDs[detector.UID] = true
	}
	st.Cameras = append(st.Cameras[:index], st.Cameras[index+1:]...)
	st.Units = filterUnits(st.Units, removedUIDs)
	for uid := range removedUIDs {
		delete(st.byUID, uid)
	}
	for node, units := range st.byServer {
		st.byServer[node] = filterUnits(units, removedUIDs)
	}
	st.Memberships = filterMemberships(st.Memberships, camera.VideoAP)
	st.Bindings = filterBindings(st.Bindings, camera.VideoAP)
	st.Detectors = filterDetectors(st.Detectors, camera.VideoAP)
	delete(st.Hidden, camera.VideoAP)

	events := []*eventspb.Event{
		newConfigChangedEvent(camera.DeviceUID, camera.NodeUID, eventspb.ConfigChangedEvent_REMOVED, camera.ConfigETag),
		newCameraChangedEvent(camera.VideoAP, eventspb.CameraChangedEvent_REMOVED),
	}
	for _, stream := range camera.Streams {
		events = append(events,
			newConfigChangedEvent(camera.DeviceUID, camera.NodeUID, eventspb.ConfigChangedEvent_REMOVED, camera.ConfigETag),
			newComponentChangedEvent(streamAccessPoint(camera, stream), eventspb.ComponentChangedEvent_REMOVED),
		)
	}
	for _, detector := range detectors {
		events = append(events,
			newConfigChangedEvent(detector.UID, detector.NodeUID, eventspb.ConfigChangedEvent_REMOVED, ""),
			newComponentChangedEvent(detectorAccessPoint(detector), eventspb.ComponentChangedEvent_REMOVED),
		)
	}
	return events
}

// nextETag — новый config_etag пакета на каждую фиксацию, в формате варианта consul (Е1-6, В-Б3):
// пять ModifyIndex частей пакета main.meta.offers.meta_offers.secrets через точку
// (../ngp.axxon/CIS/InfraServer/ConfigCodec.cpp:86-104; стенд — 31672.31672.31672.31672.31672).
// Подделка ставит во все пять позиций один счётчик ревизий: частичную правку, которая меняет только
// свои позиции, она не моделирует. Standalone-сервер хранит конфигурацию в Hg, и там etag — ревизия Hg
// (../ngp.axxon/CIS/InfraServer/ConfigManager.cpp:299-315, NGP_ENABLE_CONSUL_CONFIG_MANAGER).
// Бакенд считает etag непрозрачной строкой.
func (st *Store) nextETag(string) string {
	st.revision++
	n := strconv.FormatUint(st.revision, 10)
	return strings.Join([]string{n, n, n, n, n}, ".")
}

func filterUnits(units []Unit, removed map[string]bool) []Unit {
	result := units[:0]
	for _, unit := range units {
		if !removed[unit.UID] {
			result = append(result, unit)
		}
	}
	return result
}

func filterMemberships(items []Membership, cameraRef string) []Membership {
	result := items[:0]
	for _, item := range items {
		if item.VideoAP != cameraRef {
			result = append(result, item)
		}
	}
	return result
}

func filterBindings(items []Binding, cameraRef string) []Binding {
	result := items[:0]
	for _, item := range items {
		if item.CameraRef != cameraRef {
			result = append(result, item)
		}
	}
	return result
}

func filterDetectors(items []Detector, cameraRef string) []Detector {
	result := items[:0]
	for _, item := range items {
		if item.CameraRef != cameraRef {
			result = append(result, item)
		}
	}
	return result
}

// UNVERIFIED: /control/discovery — управление моделью времени и читателями для сценариев, не API NGP.
func (s *Server) controlDiscovery(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<10))
	if err != nil {
		http.Error(w, "некорректное тело: "+err.Error(), http.StatusBadRequest)
		return
	}
	if forwarded, _, err := s.forwardDiscovery(r.Context(), discoveryInternalRequest{Op: "config", Control: raw}); forwarded {
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err := s.applyDiscoveryControl(raw); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) applyDiscoveryControl(raw []byte) error {
	var body struct {
		LimitMS        *int `json:"limitMs"`
		ReaderLingerMS *int `json:"readerLingerMs"`
		WatchdogMS     *int `json:"watchdogMs"`
		ToolMS         *int `json:"toolMs"`
		OtherReader    *struct {
			Node string `json:"node"`
			On   bool   `json:"on"`
		} `json:"otherReader"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return fmt.Errorf("некорректное тело: %w", err)
	}
	for _, value := range []*int{body.LimitMS, body.ReaderLingerMS, body.WatchdogMS, body.ToolMS} {
		if value != nil && (*value < 0 || *value > 600000) {
			return fmt.Errorf("значения времени — от 0 до 600000 мс")
		}
	}
	if body.OtherReader != nil && body.OtherReader.Node == "" {
		return fmt.Errorf("otherReader требует node")
	}
	s.discovery.mu.Lock()
	defer s.discovery.mu.Unlock()
	if body.LimitMS != nil {
		s.discovery.settings.limit = time.Duration(*body.LimitMS) * time.Millisecond
	}
	if body.ReaderLingerMS != nil {
		s.discovery.settings.readerLinger = time.Duration(*body.ReaderLingerMS) * time.Millisecond
	}
	if body.WatchdogMS != nil {
		s.discovery.settings.watchdog = time.Duration(*body.WatchdogMS) * time.Millisecond
	}
	if body.ToolMS != nil {
		s.discovery.settings.toolDuration = time.Duration(*body.ToolMS) * time.Millisecond
	}
	if body.OtherReader != nil {
		node := body.OtherReader.Node
		s.discovery.settings.otherReaders[node] = body.OtherReader.On
		if state := s.discovery.nodeLocked(node); state.state == discoveryRunning {
			s.discovery.armWatchdogLocked(node, state, s.discovery.settings.watchdog)
		}
	}
	return nil
}

// UNVERIFIED: /control/license — замена лицензионного снимка для тестов, не API NGP.
func (s *Server) controlLicense(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Global []struct {
			Feature string `json:"feature"`
			Count   int32  `json:"count"`
		} `json:"global"`
		Nodes map[string]struct {
			Acquired []struct {
				Feature string `json:"feature"`
				Count   int32  `json:"count"`
			} `json:"acquired"`
		} `json:"nodes"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		http.Error(w, "некорректное тело: "+err.Error(), http.StatusBadRequest)
		return
	}
	state := &s.control
	state.mu.Lock()
	state.licenseCustom = true
	state.licenseGlobal = nil
	state.licenseAcquired = map[string][]License{}
	for _, constraint := range body.Global {
		state.licenseGlobal = append(state.licenseGlobal, License{Kind: constraint.Feature, Total: constraint.Count})
	}
	for node, value := range body.Nodes {
		for _, lease := range value.Acquired {
			state.licenseAcquired[node] = append(state.licenseAcquired[node], License{Kind: lease.Feature, Used: lease.Count})
		}
	}
	state.mu.Unlock()
	s.mu.Lock()
	node := s.currentNodeLocked()
	s.mu.Unlock()
	unit, _ := s.serverUnit(node)
	s.PublishEvent(newLicenseRestrictionsUpdatedEvent(node, unit.Name))
	w.WriteHeader(http.StatusNoContent)
}

// UNVERIFIED: /control/server меняет тестовую задержку применения уровня журнала, не API NGP.
func (s *Server) controlServer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LogLevelApplyMS *int `json:"logLevelApplyMs"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.LogLevelApplyMS == nil ||
		*body.LogLevelApplyMS < 0 || *body.LogLevelApplyMS > 60000 {
		http.Error(w, "нужен logLevelApplyMs от 0 до 60000", http.StatusBadRequest)
		return
	}
	s.logLevels.mu.Lock()
	s.logLevels.applyDelay = time.Duration(*body.LogLevelApplyMS) * time.Millisecond
	s.logLevels.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

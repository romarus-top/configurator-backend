// Пакет fakengp — поддельный NGP: gRPC-сервер на сгенерированных интерфейсах,
// который повторяет поведение NativeBL для бакенда конфигуратора.
package fakengp

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	archivepb "configurator-backend/gen/ngp/axxonsoft/bl/archive"
	auditpb "configurator-backend/gen/ngp/axxonsoft/bl/audit"
	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
	bookmarkspb "configurator-backend/gen/ngp/axxonsoft/bl/bookmarks"
	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	discoverypb "configurator-backend/gen/ngp/axxonsoft/bl/discovery"
	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	groupspb "configurator-backend/gen/ngp/axxonsoft/bl/groups"
	licensepb "configurator-backend/gen/ngp/axxonsoft/bl/license"
	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
	mmexport "configurator-backend/gen/ngp/axxonsoft/bl/mmexport"
	ptz "configurator-backend/gen/ngp/axxonsoft/bl/ptz"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
)

const (
	// Имя метаданных с токеном и имя токена в ответе входа.
	// NGP: ../ngp.axxon/Primitives/GrpcHelpers/src/MetaCredentials.cpp:48
	authTokenName = "auth_token"

	defaultTokenTTL = 300 * time.Second // документ 14, раздел 2.3; см. П0-2 в проверки-на-стенде.md
	defaultDomain   = "Domain1"
	// defaultDomainGUID — GUID домена корня без домена в наборе (Ч2-1).
	defaultDomainGUID = "10000000-0000-4000-8000-00000000d0e1"
	defaultNode       = "NODE1"
)

// User — учётная запись поддельного NGP. Пароль — общий Options.Password или свой из Options.Passwords.
type User struct {
	ID, Login, Name string
	Enabled         bool
	Email           string
	DateExpires     string
	LockedTill      string
	RoleIDs         []string
	WebSessions     int32
	MobileSessions  int32
}

// Options — настройки поддельного NGP.
type Options struct {
	Users    []User
	Password string
	// Passwords — свои пароли отдельных логинов; логина нет в карте — общий Password.
	Passwords map[string]string
	TokenTTL  time.Duration    // по умолчанию 300 с
	Now       func() time.Time // по умолчанию time.Now
	// TimezoneOperationLimit — предел числа операций ChangeTimeZones, 0 отключает проверку.
	TimezoneOperationLimit int
	// TokenKey — общий ключ подписи узлов одного поддельного домена. По умолчанию случайный на Server,
	// поэтому новый одиночный сервер не принимает JWT прежнего запуска.
	TokenKey []byte
	// Домен и узлы корня ListUnits; по умолчанию Domain1 и NODE1.
	// Набор one-domain подставляет Task 8.
	DomainName string
	// DomainGUID — GUID домена корня без домена в наборе: uid domains/<GUID>, display_id — GUID (Ч2-1).
	// По умолчанию — постоянный defaultDomainGUID.
	DomainGUID       string
	Nodes            []string
	Delay            time.Duration
	UnavailableNodes []string
	NoDeviceSetup    bool // все пользователи без FEATURE_ACCESS_DEVICES_SETUP
	// NoArchiveSetup — все пользователи без FEATURE_ACCESS_ARCHIVES_SETUP: хранилище, том и привязка
	// по uid и хранилище по точке доступа — not_found_objects, среди детей узла хранилище остаётся (Ч3-2).
	NoArchiveSetup bool
	// NoSettingsSetup — все пользователи без FEATURE_ACCESS_SETTINGS_SETUP: ChangeTimeZones — PERMISSION_DENIED.
	NoSettingsSetup bool
	// NoDomainManage — все пользователи без FEATURE_ACCESS_DOMAIN_MANAGING_OPS: AddNode и DropNode —
	// PERMISSION_DENIED (Д1-3, ../ngp.axxon/BL/NativeBL/DomainManager.cpp:629-635).
	NoDomainManage     bool
	NoCameraFullAccess bool          // у всех камер доступ ниже CAMERA_ACCESS_FULL
	EventHeartbeat     time.Duration // по умолчанию 5 с
	EventQueueSize     int           // по умолчанию 1024
	// EventDelay — задержка пакетов событий подписки (В1, ADR-024): пакет уходит не раньше, чем через
	// EventDelay после публикации, пульс — без задержки. Не поведение NGP, а средство сценариев гонки
	// «записал на A — проверил на B». Ноль — без задержки. Меняется POST /control/events/delay,
	// POST /control/reset сбрасывает её в 0.
	EventDelay time.Duration
	// CachedEventTTL — срок кэшируемых событий. Пока есть подписчики, подделка раз в TTL/4 + 0…TTL/8
	// шлёт RenewCachedEvent на каждый тег, как NGP (Н-Р8, ../ngp.axxon/Notification/CommonNotificationCpp/src/GenericEventSupplier.cpp:47-82).
	// Ноль — 6 мин, как NGP по умолчанию (EventSupplierServer.cpp:37-40): продление раз в 90–135 с.
	// Отрицательное — без таймера, только RenewCachedEvents.
	CachedEventTTL time.Duration
	// SubscriptionLinger — сколько subscription_id остаётся занятым после конца потока со стороны клиента:
	// повторный PullEvents с ним получает ALREADY_EXISTS. Стенд — 0–1082 мс, обычно ~25 мс (Е1-2, П-С-21,
	// docs/dev-notes/работа/stand_sca2.out.txt:13-25); это стендовый параметр, а не правило NGP: таймера в коде
	// нет, id занят, пока старый отправитель не завершён (docs/dev-notes/ngp-ответы-стенд-события.md, раздел 2).
	// По умолчанию — верхняя граница замера, чтобы ветка адаптера ALREADY_EXISTS проходилась наверняка.
	// Ноль — 1 с, отрицательное — без занятости.
	SubscriptionLinger time.Duration
	// NodeTransition — сколько узел после AddNode или DropNode не виден ни в nodes и free_nodes
	// EnumerateNodes (он в other_nodes, Д1-2), ни в корне ListUnits. Замер на стенде (Г-1, волна С2): ~3 с после AddNode, ~0,1 с после DropNode.
	// Ноль — узел виден сразу. Отсчёт идёт по time.Now, а не по Now: часы тестов бывают заморожены.
	NodeTransition time.Duration
	// VolumeFreeBytes — свободное место диска под object-том. Ноль — без ограничения. Том больше
	// него NGP не форматирует (../ngp.axxon/mmss/ObjectStorage/src/FileStorageVolumeOps.cpp:466-480),
	// а исключение AddUnit отдаёт в failed как CONFIG_ERROR_UNKNOWN «Operation failed»
	// (../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2787-2791; стенд — Р3-3, rp03_storage_path_stand.out.txt:13-19).
	VolumeFreeBytes uint64
	// NodeReturnForbidden — сколько узел после /control/node-offline {"offline":false} остаётся FORBIDDEN:
	// HOST_FORBIDDEN в начале, событие без status (HOST_STARTED) и STARTED в EnumerateNodes в конце.
	// Стенд с лицензией — ~10 с (О1-1, stand_lic_o1_cameras.out.txt:83, :237-242). Ноль — оба события сразу.
	// Отсчёт по time.Now.
	NodeReturnForbidden time.Duration
	// StorageResolveDelay — окно после создания хранилища, когда GetVolumesState отвечает
	// INVALID_ARGUMENT «Can't resolve reference» (Л-2, stand_lic_volumes.out.txt:106-110).
	// Ноль — без окна, чтобы не замедлять остальные тесты. Отсчёт по time.Now.
	StorageResolveDelay time.Duration
	// FormattingDuration — окно после FormatVolumes block-тома, когда GetVolumesState отдаёт
	// FORMATTING progress=50; затем идёт окно UNMOUNTED progress=100 (formatDuration).
	// На стенде FORMATTING виден меньше 100 мс (Т2-4, stand_t2_volumes.out.txt:13). Ноль — без окна,
	// как раньше: бакенд показывает форматирование по своей операции, а не по этому состоянию.
	FormattingDuration time.Duration
	// KVEchoLag — SharedKV как на Consul (стенд, волна С2, часть 4): перезапись существующего ключа
	// отдаёт в Updated ревизию из запроса, и столько же чтение отдаёт её, а любой Commit этого ключа
	// конфликтует; потом виден настоящий номер. Запись того же значения тоже меняет ревизию.
	// NGP: ../ngp.axxon/CIS/InfraServer/ConfigBackendConsul.cpp:152-173 (complete=false),
	// ConfigSnapshot.cpp:451-492 (ApplyLocalCommit), ConfigCodec.cpp:325-343 (MergePacket).
	// Ноль — модель Hg: настоящая ревизия сразу. Отсчёт по time.Now.
	KVEchoLag time.Duration
	// KVEchoUntilNextWrite — гонка снимка NGP: эхо держится не KVEchoLag, а до следующего успешного
	// Commit любого ключа. Commit ставит m_lastIndex до ApplyLocalCommit (ConfigBackendConsul.cpp:147-151),
	// а ApplyLocalCommit пишет эхо без проверки свежести (ConfigSnapshot.cpp:451-505); если watch успел
	// между ними, эхо остаётся до следующего изменения Consul. Стенд: 3 из 300 записей дольше 15 с,
	// запись другого ключа снимала эхо за 1–54 мс (docs/dev-notes/работа/stand_c2_echo_race.out.txt).
	KVEchoUntilNextWrite bool
	// KVCreateEchoesZero — гонка создания (Г-7, волна С2, часть 5): watch приносит новый ключ в снимок
	// раньше ApplyLocalCommit, и тот идёт по ветке «ключ уже есть» с неполным объектом и склеивает
	// версию из пустой ревизии запроса — 0.0.0.0.0 (ConfigSnapshot.cpp:480-493, ConfigCodec.cpp:325-343,
	// SplitVersion пустой строки — нули, ConfigCodec.cpp:38-41). С KVEchoLag создание отдаёт в Updated
	// и чтении 0.0.0.0.0 на окно эха, и Commit ключа в окне конфликтует.
	KVCreateEchoesZero bool
	// DetectorFactories — какие значения detector знают factory AVDetector и AppDataDetector; пусто — все
	// известные (MotionDetection, SceneDescription, CrossOneLine).
	DetectorFactories []string
	// Параметры поиска устройств. Нули — стендовые 30 с предела, 5 с задержки ухода читателя,
	// 3 с сторожа и 1 с на инструмент драйвера; /control/discovery меняет их на время прогона.
	DiscoveryLimit        time.Duration
	DiscoveryReaderLinger time.Duration
	DiscoveryWatchdog     time.Duration
	DiscoveryToolDuration time.Duration
	// LogLevelApplyDelay — отложенное применение SetLogLevel; ноль — 55 мс по стенду.
	LogLevelApplyDelay time.Duration
	// FixtureExtra — JSON Merge Patch к one-domain при старте и /control/reset; fixturePatch запроса идёт поверх.
	FixtureExtra []byte
	// Macros — макросы загруженного набора; /control/reset возвращает пакет к этому списку.
	Macros []*logicpb.MacroConfig
}

type token struct {
	userID  string
	roleIDs []string
	expires time.Time
}

type callOrigin struct {
	Method  string `json:"method"`
	Address string `json:"address"`
}

// Server — состояние поддельного NGP: учётки, пароль и выданные токены.
// Токены лежат в Server, а не в gRPC-сервере: они переживают перезагрузку набора.
type Server struct {
	authpb.UnimplementedAuthenticationServiceServer
	configpb.UnimplementedConfigurationServiceServer
	configpb.UnimplementedSharedKVStorageServiceServer
	groupspb.UnimplementedGroupManagerServer
	domainpb.UnimplementedDomainServiceServer
	domainpb.UnimplementedDomainManagerServer
	archivepb.UnimplementedArchiveServiceServer
	archivepb.UnimplementedBackupSourceServiceServer
	archivepb.UnimplementedArchiveVolumeServiceServer
	bookmarkspb.UnimplementedBookmarkServiceServer
	discoverypb.UnimplementedDiscoveryServiceServer
	licensepb.UnimplementedLicenseServiceServer
	configpb.UnimplementedFileSystemBrowserServer
	configpb.UnimplementedDevicesCatalogServer
	configpb.UnimplementedServerSettingsServer
	mmexport.UnimplementedExportServiceServer
	ptz.UnimplementedTelemetryServiceServer
	eventspb.UnimplementedEventHistoryServiceServer
	auditpb.UnimplementedAuditEventInjectorServer
	logicpb.UnimplementedLogicServiceServer

	opts     Options
	tokenKey []byte
	mu       sync.Mutex // защищает tokens, users, store и calls
	// configIdx — индекс набора для RPC конфигурации и его отпечаток (configIndex); под mu.
	configIdx   *configStoreIndex
	configIdxFP uint64
	tokens      map[string]token
	users       []User
	store       *Store // nil, пока набор не загружен
	// currentNode — узел, заданный /control/current-node; пусто — по набору. Под mu.
	currentNode string
	calls       map[string]int
	callOrigins []callOrigin
	kv          map[string]sharedKVEntry
	kvSeq       uint64
	control     controlState
	notifier    *notifier
	replica     *replicaState
	discovery   *discoveryManager
	logLevels   *logLevelManager
	// formats — срок UNMOUNTED progress=100 после создания block-тома или FormatVolumes (Л-2).
	formats map[string]time.Time
	// formatting — до какого времени block-том после FormatVolumes отдаёт FORMATTING (Options.FormattingDuration).
	formatting map[string]time.Time
	// volumeRemounts — срок UNMOUNTED block-тома после смены readonly; под mu.
	volumeRemounts map[string]time.Time
	// storageCreated — время создания хранилища для Options.StorageResolveDelay; под mu.
	storageCreated map[string]time.Time
	// historyIntervals и historyTryLater — настраиваемая история StorageSource; под mu.
	historyIntervals map[string][]archiveHistoryInterval
	historyTryLater  map[string]bool
	historyReadyAt   map[string]time.Time
	// bookmarks — созданные отметки и момент их появления в ListBookmarks; под mu.
	bookmarks map[string]bookmarkRecord
	// backups — задачи MakeBackup по task_id; под mu.
	backups map[string]*backupTask
	// volumeData — сохранённые данные томов по узлу и пути, включая отсоединённые тома; под mu.
	volumeData map[volumeDataKey]volumeData
	// nodeHiddenUntil — узлы в переходе AddNode/DropNode (Options.NodeTransition); под mu.
	nodeHiddenUntil map[string]time.Time
	// removals — объекты из ChangeConfig.removed со свойствами запроса, в порядке вызовов; под mu.
	removals []Removal
	// exports — сессии выгрузки и байты их файлов только в памяти узла; под mu.
	exports map[string]*exportSession
	// telemetry — текущая PTZ-сессия каждой точки; telemetryPresets — состояние пресетов камер; под mu.
	telemetry        map[string]*telemetrySession
	telemetrySeq     int32
	telemetryMoves   map[string]telemetryMove
	telemetryPresets map[string]map[int32]*ptz.Preset
	// textEvents — журнал текстовых событий POS; под mu.
	textEvents []*eventspb.TextEvent
	// journal — история ReadEvents и ручки неполноты; под mu.
	journal journalState
	// textSamples — источники, у которых в журнале пока только пример чека; под mu.
	textSamples map[string]bool
	// security — модель SecurityService и объектные ACL по узлам; под mu.
	security        *securityState
	armStates       map[string]cameraArmState
	apStreamByLogin map[string]int
	apStreamByToken map[[32]byte]int
	// macros — общий пакет AXXONSMARTIP/NvrLogic.0; macroRevision нужен только событию; под mu.
	macros            map[string]*logicpb.MacroConfig
	macroSeed         map[string]*logicpb.MacroConfig
	macroRevision     uint64
	macroReplicated   uint64
	macroTriggers     map[string]time.Time
	macroLaunchWindow time.Duration
	macroLaunches     []macroLaunch
	timezones         timezonesState
}

// Removal — объект из ChangeConfigRequest.removed: uid, тип и булевы свойства запроса
// (например remove_file и erase_volume_data хранилища и тома,
// ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:76, :81).
type Removal struct {
	UID   string
	Type  string
	Props map[string]bool
}

// New создаёт поддельный NGP. Пустой Options.Password — ошибка программиста: паника,
// чтобы пустой пароль не открывал вход.
func New(opts Options) *Server {
	if opts.Password == "" {
		panic("fakengp: пустой Options.Password")
	}
	if opts.TokenTTL == 0 {
		opts.TokenTTL = defaultTokenTTL
	}
	systemClock := opts.Now == nil
	if systemClock {
		opts.Now = time.Now
	}
	if opts.DomainName == "" {
		opts.DomainName = defaultDomain
	}
	if opts.DomainGUID == "" {
		opts.DomainGUID = defaultDomainGUID
	}
	if len(opts.Nodes) == 0 {
		opts.Nodes = []string{defaultNode}
	}
	tokenKey := append([]byte(nil), opts.TokenKey...)
	if len(tokenKey) == 0 {
		tokenKey = make([]byte, 32)
		if _, err := rand.Read(tokenKey); err != nil {
			panic(err)
		}
	}
	server := &Server{
		opts:             opts,
		tokenKey:         tokenKey,
		tokens:           map[string]token{},
		users:            append([]User(nil), opts.Users...),
		calls:            map[string]int{},
		journal:          journalState{auditDelay: defaultJournalAuditDelay},
		kv:               map[string]sharedKVEntry{},
		notifier:         newNotifier(opts.EventHeartbeat, opts.EventQueueSize, opts.SubscriptionLinger, opts.CachedEventTTL, opts.EventDelay),
		replica:          newReplicaState(),
		discovery:        newDiscoveryManager(opts),
		logLevels:        newLogLevelManager(opts.LogLevelApplyDelay),
		control:          controlState{volumeRemount: time.Second, exportDelay: defaultExportDelay, bookmarkDelay: time.Second},
		exports:          map[string]*exportSession{},
		telemetry:        map[string]*telemetrySession{},
		telemetryPresets: map[string]map[int32]*ptz.Preset{},
		macros:           map[string]*logicpb.MacroConfig{},
		macroSeed:        map[string]*logicpb.MacroConfig{},
		macroTriggers:    map[string]time.Time{},
		timezones:        timezonesState{systemClock: systemClock},
	}
	for _, macro := range opts.Macros {
		server.macroSeed[macro.GetGuid()] = cloneMacro(macro)
	}
	server.notifier.server = server
	server.apStreamByLogin = make(map[string]int)
	server.apStreamByToken = make(map[[32]byte]int)
	server.resetMacrosLocked()
	server.resetSecurityLocked(nil)
	return server
}

// Calls возвращает копию счётчиков вызовов по полному имени метода.
func (s *Server) Calls() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.copyCallsLocked()
}

func (s *Server) copyCallsLocked() map[string]int {
	calls := make(map[string]int, len(s.calls))
	for method, count := range s.calls {
		calls[method] = count
	}
	return calls
}

// APStreamCallsByLogin возвращает вызовы ListUnitsByAccessPointsStream для логина.
func (s *Server) APStreamCallsByLogin(login string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.apStreamByLogin[login]
}

// APStreamCallsByToken возвращает вызовы ListUnitsByAccessPointsStream с указанным токеном.
func (s *Server) APStreamCallsByToken(token string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.apStreamByToken[sha256.Sum256([]byte(token))]
}

// Removals возвращает копию журнала удалений ChangeConfig.
func (s *Server) Removals() []Removal {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Removal(nil), s.removals...)
}

// ResetCalls обнуляет счётчики вызовов.
func (s *Server) ResetCalls() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.calls)
	clear(s.apStreamByLogin)
	clear(s.apStreamByToken)
	s.callOrigins = nil
}

// Load заменяет данные набором атомарно. Выданные токены не сбрасываются.
// Load(nil) возвращает ошибку и данные не меняет.
func (s *Server) Load(st *Store) error {
	if st == nil {
		return errors.New("fakengp: набор не задан (nil)")
	}
	s.mu.Lock()
	s.store = st
	s.armStates = make(map[string]cameraArmState)
	s.journal = journalState{records: append([]journalRecord(nil), st.journal...), auditDelay: defaultJournalAuditDelay}
	s.resetSecurityLocked(st)
	s.seedPosSamplesLocked()
	st.seedConfigETags()
	s.seedSharedKVLocked()
	s.resetMacrosLocked()
	s.resetTimezonesLocked()
	s.mu.Unlock()
	if s.replica.enabled.Load() {
		s.scheduleLogicReplicaSync()
	}
	return nil
}

// seedSharedKVLocked кладёт записи stand.sharedKV набора поверх SharedKV. Ревизия зависит только от
// ключа и значения: две подделки run2.sh с одним наложением дают одинаковые ревизии. Сброс сначала
// чистит SharedKV, затем вызывает засев снова.
func (s *Server) seedSharedKVLocked() {
	if s.store == nil {
		return
	}
	for _, seed := range s.store.Stand.SharedKV {
		key := sharedKVPrefix(seed.Prefix) + seed.Key
		digest := sha256.Sum256([]byte("seed\x00" + key + "\x00" + string(seed.Value)))
		s.kv[key] = sharedKVEntry{revision: hex.EncodeToString(digest[:]), value: bytes.Clone(seed.Value)}
	}
}

// seedConfigETags выдаёт ревизию пакетам устройств и хранилищ набора, у которых её нет: NGP отдаёт
// config_etag любого пакета (../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:98),
// а без него не проверить пропуск совпавшего etag (план «Большой домен», БД-4).
func (st *Store) seedConfigETags() {
	byDevice := map[string]string{}
	for i := range st.Cameras {
		camera := &st.Cameras[i]
		if camera.ConfigETag != "" {
			byDevice[camera.DeviceUID] = camera.ConfigETag
		}
	}
	for i := range st.Cameras {
		camera := &st.Cameras[i]
		if camera.ConfigETag != "" {
			continue
		}
		etag, ok := byDevice[camera.DeviceUID]
		if !ok {
			etag = st.nextETag(camera.DeviceUID)
			byDevice[camera.DeviceUID] = etag
		}
		camera.ConfigETag = etag
	}
	for i := range st.Storages {
		if st.Storages[i].ConfigETag == "" {
			st.Storages[i].ConfigETag = st.nextETag(st.Storages[i].UID)
		}
	}
}

// Timezone — пояс загруженного набора; пусто, пока набор не загружен.
func (s *Server) Timezone() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store == nil {
		return ""
	}
	return s.store.Timezone
}

// GRPCServer регистрирует сервисы поддельного NGP и проверку токена.
func (s *Server) GRPCServer(extra ...grpc.ServerOption) *grpc.Server {
	opts := append([]grpc.ServerOption{
		grpc.ChainUnaryInterceptor(s.unaryAuth),
		grpc.ChainStreamInterceptor(s.streamAuth),
	}, extra...)
	gs := grpc.NewServer(opts...)
	authpb.RegisterAuthenticationServiceServer(gs, s)
	configpb.RegisterConfigurationServiceServer(gs, s)
	configpb.RegisterSharedKVStorageServiceServer(gs, s)
	groupspb.RegisterGroupManagerServer(gs, s)
	domainpb.RegisterDomainServiceServer(gs, s)
	domainpb.RegisterDomainManagerServer(gs, s)
	archivepb.RegisterArchiveServiceServer(gs, s)
	archivepb.RegisterBackupSourceServiceServer(gs, s)
	archivepb.RegisterArchiveVolumeServiceServer(gs, s)
	bookmarkspb.RegisterBookmarkServiceServer(gs, s)
	discoverypb.RegisterDiscoveryServiceServer(gs, s)
	licensepb.RegisterLicenseServiceServer(gs, s)
	configpb.RegisterFileSystemBrowserServer(gs, s)
	configpb.RegisterDevicesCatalogServer(gs, s)
	configpb.RegisterServerSettingsServer(gs, s)
	domainpb.RegisterNgpNodeServiceServer(gs, nodeService{server: s})
	mmexport.RegisterExportServiceServer(gs, s)
	ptz.RegisterTelemetryServiceServer(gs, s)
	eventspb.RegisterEventHistoryServiceServer(gs, s)
	auditpb.RegisterAuditEventInjectorServer(gs, s)
	eventspb.RegisterDomainNotifierServer(gs, s.notifier)
	securitypb.RegisterSecurityServiceServer(gs, securityServer{s: s})
	logicpb.RegisterLogicServiceServer(gs, logicServer{s: s})
	tzpb.RegisterTimeZoneManagerServer(gs, tzServer{s: s})
	return gs
}

// ServeBufconn поднимает сервер в памяти (без сети) для тестов.
func ServeBufconn(s *Server) (dial func(context.Context, string) (net.Conn, error), stop func()) {
	lis := bufconn.Listen(1 << 20)
	gs := s.GRPCServer()
	go gs.Serve(lis)
	return func(context.Context, string) (net.Conn, error) { return lis.Dial() }, gs.Stop
}

// Методы, которым токен не нужен. В 0.0 реализован только AuthenticateEx2.
// NGP: ../ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:15-25
var nonAuthenticated = map[string]bool{
	"/axxonsoft.bl.auth.AuthenticationService/Authenticate":               true,
	"/axxonsoft.bl.auth.AuthenticationService/Authenticate2":              true,
	"/axxonsoft.bl.auth.AuthenticationService/AuthenticateEx":             true,
	"/axxonsoft.bl.auth.AuthenticationService/AuthenticateEx2":            true,
	"/axxonsoft.bl.auth.AuthenticationService/AuthenticateBySecondFactor": true,
	"/axxonsoft.bl.auth.AuthenticationService/AuthenticateWithPublicKey":  true,
	"/axxonsoft.bl.domain.DomainManager/ProclaimDomain":                   true,
	"/axxonsoft.bl.events.NodeNotifier/Ping":                              true,
	"/grpc.health.v1.Health/Check":                                        true,
	"/grpc.health.v1.Health/Watch":                                        true,
}

func (s *Server) unaryAuth(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
	if err := s.check(ctx, info.FullMethod); err != nil {
		return nil, err
	}
	s.recordCall(ctx, info.FullMethod)
	if err := s.consumeFailNext(info.FullMethod); err != nil {
		return nil, err
	}
	if err := s.delay(ctx); err != nil {
		return nil, err
	}
	return h(ctx, req)
}

func (s *Server) streamAuth(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, h grpc.StreamHandler) error {
	if err := s.check(ss.Context(), info.FullMethod); err != nil {
		return err
	}
	s.recordCall(ss.Context(), info.FullMethod)
	if err := s.consumeFailNext(info.FullMethod); err != nil {
		return err
	}
	if err := s.delay(ss.Context()); err != nil {
		return err
	}
	return h(srv, ss)
}

func (s *Server) recordCall(ctx context.Context, method string) {
	origin := requestOriginAddress(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls[method]++
	if method == configpb.ConfigurationService_ListUnitsByAccessPointsStream_FullMethodName {
		md, _ := metadata.FromIncomingContext(ctx)
		if values := md.Get(authTokenName); len(values) == 1 {
			if caller, ok := s.tokenLocked(values[0]); ok {
				login := s.security.Users[caller.userID].GetLogin()
				s.apStreamByLogin[login]++
				s.apStreamByToken[sha256.Sum256([]byte(values[0]))]++
			}
		}
	}
	if origin != "" {
		s.callOrigins = append(s.callOrigins, callOrigin{Method: method, Address: origin})
	}
}

func (s *Server) delay(ctx context.Context) error {
	if s.opts.Delay <= 0 {
		return nil
	}
	timer := time.NewTimer(s.opts.Delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return status.FromContextError(ctx.Err()).Err()
	}
}

// check проверяет токен вызова.
func (s *Server) check(ctx context.Context, method string) error {
	if nonAuthenticated[method] {
		return nil
	}
	// Ровно одно значение auth_token; иначе считается, что токена нет.
	// NGP: ../ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:32-40, :120
	var value string
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if vs := md.Get(authTokenName); len(vs) == 1 {
			value = vs[0]
		}
	}
	if value == "" {
		// NGP: ../ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:134-138
		return status.Error(codes.Unauthenticated, "missing auth token")
	}
	s.mu.Lock()
	t, ok := s.tokenLocked(value)
	s.mu.Unlock()
	if !ok {
		// NGP: ../ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:152-156
		return status.Error(codes.Unauthenticated, "invalid auth token")
	}
	if s.opts.Now().After(t.expires) {
		// NGP: ../ngp.axxon/BL/NativeBL/AuthMetadataProcessor.cpp:159-170
		return status.Error(codes.Unauthenticated, "expired auth token")
	}
	return nil
}

// newTokenValue — JWT с издателем узла, владельцем, сроком и случайным jti.
// NGP: ../ngp.axxon/CIS/SecurityManager/TokenManager.cpp:40-58 — iss приходит из TokenManager узла.
// Стенд: docs/dev-notes/работа/stand_p13b_iss_grpmove.out.txt:386-395 — продление на другом узле меняет iss.
// Подпись HMAC фиктивная: общий ключ домена нужен только для признания токена соседним узлом подделки.
func newTokenValue(key []byte, issuer, userID string, expires time.Time) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		panic(err)
	}
	payload, err := json.Marshal(struct {
		Issuer    string `json:"iss"`
		Subject   string `json:"sub"`
		ExpiresAt int64  `json:"exp"`
		ID        string `json:"jti"`
	}{Issuer: issuer, Subject: userID, ExpiresAt: expires.Unix(), ID: base64.RawURLEncoding.EncodeToString(random)})
	if err != nil {
		panic(err)
	}
	signed := header + "." + base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(signed))
	return signed + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func parseTokenValue(key []byte, value string) (token, bool) {
	parts := strings.Split(value, ".")
	if len(parts) != 3 {
		return token{}, false
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return token{}, false
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(parts[0] + "." + parts[1]))
	if !hmac.Equal(signature, mac.Sum(nil)) {
		return token{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return token{}, false
	}
	var claims struct {
		Issuer    string `json:"iss"`
		Subject   string `json:"sub"`
		ExpiresAt int64  `json:"exp"`
		ID        string `json:"jti"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Issuer == "" || claims.Subject == "" || claims.ExpiresAt == 0 || claims.ID == "" {
		return token{}, false
	}
	return token{userID: claims.Subject, expires: time.Unix(claims.ExpiresAt, 0)}, true
}

// currentNodeLocked — имя узла, который обслуживает вызов. Вызывается под s.mu.
// UNVERIFIED: у процесса подделки нет отдельного NgpNodeName; с загруженным набором текущим считается
// первый выделенный сервер, без набора — явный Options.Nodes[0].
func (s *Server) currentNodeLocked() string {
	if s.currentNode != "" {
		return s.currentNode
	}
	if s.store != nil {
		for _, unit := range s.store.Units {
			if unit.Kind == "server" && unit.Props["allocated"] == true {
				return unit.UID
			}
		}
	}
	return s.opts.Nodes[0]
}

// tokenLocked принимает локально выданный токен или JWT другого узла подделки с известным владельцем.
func (s *Server) tokenLocked(value string) (token, bool) {
	if current, ok := s.tokens[value]; ok {
		return current, true
	}
	current, ok := parseTokenValue(s.tokenKey, value)
	if !ok {
		return token{}, false
	}
	for _, user := range s.users {
		if user.ID == current.userID {
			current.roleIDs = s.security.roleIDs(user.ID)
			return current, true
		}
	}
	return token{}, false
}

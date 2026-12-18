// Команда configurator запускает HTTP-бакенд конфигуратора.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"configurator-backend/api"
	"configurator-backend/internal/access"
	"configurator-backend/internal/archfetch"
	"configurator-backend/internal/archview"
	"configurator-backend/internal/caps"
	"configurator-backend/internal/config"
	"configurator-backend/internal/discovery"
	"configurator-backend/internal/exports"
	"configurator-backend/internal/extid"
	"configurator-backend/internal/httpapi"
	"configurator-backend/internal/index"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/live"
	"configurator-backend/internal/netutil"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
	"configurator-backend/internal/ptz"
	"configurator-backend/internal/rulecomp"
	"configurator-backend/internal/rules"
	"configurator-backend/internal/schedexec"
	"configurator-backend/internal/schedule"
	"configurator-backend/internal/schedules"
	"configurator-backend/internal/serverdisks"
	"configurator-backend/internal/serverinfo"
	"configurator-backend/internal/sse"
	"configurator-backend/internal/standreset"
	"configurator-backend/internal/unitver"
	"configurator-backend/internal/visibility"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:18081", "адрес и порт HTTP-сервера")
	accessLease := flag.Duration("access-lease", 30*time.Second, "срок захвата версии applyAccess")
	rulesLease := flag.Duration("rules-lease", 30*time.Second, "срок захвата записи правила")
	flag.Parse()

	log := slog.New(slog.NewJSONHandler(os.Stderr, nil)).With("service", "configurator")

	cfg, err := config.Load(os.Getenv, *listen)
	if err != nil {
		log.Error("не удалось прочитать настройки", "error", err)
		os.Exit(1)
	}

	table, err := caps.Load(api.OpenAPI)
	if err != nil {
		log.Error("не удалось разобрать контракт", "error", err)
		os.Exit(1)
	}
	deps, err := newDeps(table, cfg)
	if err != nil {
		log.Error("не удалось прочитать reference", "error", err)
		os.Exit(1)
	}
	applyTestSupport(&deps, cfg)
	// Описания видов постоянны для сборки: ETag одинаков у всех экземпляров (ADR-006).
	log.Info("описания видов загружены", "etag", deps.Kinds.ETag(), "kinds", deps.Kinds.Len())
	// Состояние стенда З-2: у поддельного NGP — его управление (TestResetURL), у реального NGP —
	// запись SharedKV (CONFIGURATOR_TEST_STAND=ngp, план С-стенд, 3.2); её создаёт вход ниже.
	var stand standBackend
	var signaler httpapi.Signaler
	if cfg.TestResetURL != "" {
		fake := standreset.HTTP{URL: cfg.TestResetURL}
		stand, signaler = fake, fake
	}
	standEnabled := cfg.TestSupport && (cfg.TestResetURL != "" || cfg.TestStand == "ngp")
	if cfg.TestSupport {
		log.Warn("включены служебные операции /test/*", "listen", cfg.Listen)
	}
	logNullOriginRefused(log, cfg)
	// afterStandReset — что экземпляр делает со своим живым индексом при смене поколения стенда.
	var afterStandReset func(generation uint64)
	rulesPollNow := make(chan struct{}, 1)
	var runner *oprun.Runner
	var observer *oprun.Observer
	var exportService *exports.Service
	var discoveryService *discovery.Service
	var schedExec *schedexec.Executor
	// schedEvents открывает системную подписку на события NGP для исполнителя расписаний (ПП-1).
	var schedEvents func(ctx context.Context) (<-chan ngp.Event, error)
	if cfg.DevLogin.Enabled {
		// Заглушка З-1: пароль в журнал не пишется.
		log.Warn("включён разработческий вход З-1", "user", cfg.DevLogin.User, "listen", cfg.Listen)
		if cfg.TestSupport && cfg.TestResetURL != "" {
			cfg.NGP.NodeDialer = ngp.NewTestTargetDialer(cfg.NGP)
		}
		conn, err := ngp.Dial(cfg.NGP)
		if err != nil {
			log.Error("не удалось подключиться к NGP", "error", err)
			os.Exit(1)
		}
		defer conn.Close()
		deps.Conn = conn
		deps.PTZ = ptz.New(conn, conn, nil)
		defer deps.PTZ.Close()
		exportService = exports.New(conn, conn)
		deps.Exports = exportService
		deps.ArchiveView = archview.New(conn)
		deps.ArchiveFetch = archfetch.New(conn, conn)
		deps.Sessions = httpapi.NewDevLogin(conn, cfg.DevLogin.User, cfg.DevLogin.Password, time.Now)
		system := httpapi.NewSystemLogin(conn, cfg.System.User, cfg.System.Password, time.Now)
		deps.Access = access.New(conn, conn, httpapi.SystemDo(system))
		deps.Access.Lease = *accessLease
		deps.Rules = rules.New(conn, conn, httpapi.SystemDo(system))
		deps.Rules.Lease = *rulesLease
		deps.Rules.Authorizer = rules.NGPAuthor{NGP: conn}
		deps.Schedules = schedules.New(conn, httpapi.SystemDo(system))
		deps.Schedules.Log = log
		deps.Schedules.RuleExists = deps.Rules.Exists
		deps.Schedules.OnScheduleDeleted = deps.Rules.ReplaceSchedule
		deps.Schedules.OnModesRemoved = deps.Rules.RemoveModes
		deps.Schedules.ScheduleUsed = func(ctx context.Context, id string) (bool, error) {
			items, err := deps.Rules.List(ctx, ngp.Session{}, nil)
			if err != nil {
				return false, err
			}
			for _, item := range items {
				for _, condition := range schedule.RuleFromContent(item).Conditions {
					if condition.Kind == "time" && condition.ScheduleID == id {
						return true, nil
					}
				}
			}
			return false, nil
		}
		deps.Rules.ActiveMode = func(ctx context.Context, now time.Time) (*schedule.ObjectMode, error) {
			if deps.Schedules.Location != nil {
				if loc, err := deps.Schedules.Location(ctx); err == nil && loc != nil {
					now = now.In(loc)
				}
			}
			if schedExec != nil {
				// Режим — по входам, которые ведущий уже записал в зоны NGP: до применения
				// RuleStatus.state: off не отдают (../consolem/api/BACKEND.md:567, ответ на 104551Z).
				return schedExec.ActiveMode(ctx, now)
			}
			_, mode, err := deps.Schedules.ActiveMode(ctx, now)
			return mode, err
		}
		deps.Rules.OnRuleDeleted = deps.Schedules.OnRuleDeleted
		deps.System = system
		// С-Н5 доводки 0.11.1: пароль пользователей набора и их логины для actAs (пароль задаёт вход actAs).
		actAs := httpapi.ActAsPasswords{Default: cfg.DevLogin.ActAsPassword, ByLogin: cfg.DevLogin.ActAsPasswords}
		if cfg.TestStand == "ngp" {
			log.Warn("служебные операции на реальном NGP: состояние стенда в SharedKV", "key", "configurator/"+standreset.StateKey)
			objects := &standreset.Objects{Store: conn, DesiredPath: cfg.TestStandDesired, Log: log}
			accessReset, err := standAccess(cfg, conn, log)
			if err != nil {
				log.Error("сброс прав стенда не настроен", "error", err)
				os.Exit(1)
			}
			actAs.Fixture = fixtureUserPassword(cfg)
			if actAs.FixtureLogins, err = standreset.FixtureLogins(accessReset.Fixture, accessReset.StandUsers, accessReset.Protected); err != nil {
				log.Error("логины пользователей набора не прочитаны", "error", err)
				os.Exit(1)
			}
			kv := &standreset.KV{Store: conn, Objects: objects, Access: accessReset, Logins: conn, Do: httpapi.SystemDo(system), Aliases: extid.SetAliases}
			stand = kv
			deps.Tests.Resetter = kv
		}
		if cfg.TestSupport {
			// Сброс правил набора (X22): после сброса стенда или подделки, системной учёткой.
			// Индекс и состояние стенда берутся при вызове: они настраиваются ниже.
			fixture, err := os.ReadFile(cfg.TestStandRules)
			if err != nil {
				log.Error("набор правил стенда не прочитан", "path", cfg.TestStandRules, "error", err)
				os.Exit(1)
			}
			scheduleFixture := fixture
			if cfg.TestStandFixture != cfg.TestStandRules {
				scheduleFixture, err = os.ReadFile(cfg.TestStandFixture)
				if err != nil {
					log.Error("набор расписаний стенда не прочитан", "path", cfg.TestStandFixture, "error", err)
					os.Exit(1)
				}
			}
			if kv, ok := stand.(*standreset.KV); ok {
				// ПС-1 приёмки 3.3: kinds в fixturePatch стенд сверяет с видами того же набора.
				kv.RulesFixture = fixture
				kv.SchedulesFixture = scheduleFixture
			} else {
				deps.Tests.Schedules = &standreset.Schedules{Store: conn, Fixture: scheduleFixture, Do: httpapi.SystemDo(system)}
			}
			deps.Tests.Rules = &standreset.Rules{
				Store: conn, Fixture: fixture, Do: httpapi.SystemDo(system),
				Index: func(ctx context.Context) (rulecomp.Index, error) {
					return httpapi.RulesResetIndex(deps.IndexSource, system, stand)(ctx)
				},
			}
		}
		deps.Schedules.Location = httpapi.ScheduleLocation(conn, stand)
		if standEnabled {
			deps.Sessions = httpapi.NewStandDevLogin(conn, cfg.DevLogin.User, cfg.DevLogin.Password, actAs, time.Now, stand)
		}
		records := oprec.New()
		vopts := versionOptions(cfg)
		vopts.OpLookup = records
		versions := unitver.New(vopts)
		cache := index.NewCache(time.Now)
		cache.SetBuildBudget(cfg.IndexBuildBudget)
		defer cache.Close()
		// План «Большой домен», 3.5: один индекс на поколение стенда строит системный аккаунт,
		// видимость пользователя — фильтр на чтении (ФВ-1, ADR-036). Флаг К-32 — откат без пересборки.
		var (
			vis             httpapi.Visibility
			visObserve      func(ngp.Event)
			visAudit        func()
			visForget       func()
			visCtx, visStop = context.WithCancel(context.Background())
		)
		defer visStop()
		if cfg.VisibilityAll {
			log.Warn("видимость: заглушка К-32 «все видят всё» (CONFIGURATOR_VISIBILITY_ALL=1); NGP не отсекает недоступное пользователю")
			vis = httpapi.AllVisible{}
		} else {
			store := visibility.New(visCtx, conn, conn, system, visibility.IndexFunc(cache.Latest), cfg.VisibilitySets)
			vis, visObserve, visAudit, visForget = store, store.Observe, store.Audit, store.Forget
			log.Info("видимость: фильтр по правам NGP", "sets", cfg.VisibilitySets)
		}
		deps.Hub = httpapi.NewVisibleHub(deps.Stream, deps.Sessions, vis)
		instance := sse.RandomClientID()[:8]
		deps.Access.Instance = instance
		deps.Access.Publisher = deps.Hub
		deps.Rules.Instance = instance
		deps.Rules.Publisher = deps.Hub
		deps.Schedules.Publisher = deps.Hub
		schedExec = schedexec.New(instance, conn, conn, httpapi.SystemDo(system), schedOptions(cfg))
		schedExec.Log = log
		schedExec.Location = deps.Schedules.Location
		deps.Schedules.WaitApplied = schedExec.WaitApplied
		deps.Rules.WaitApplied = schedExec.WaitApplied
		// ПП-1 приёмки 3.4: ведущий будится событием SharedKV о записи другого экземпляра,
		// а не только опросом Poll — иначе путь запроса ждал appliedAt дольше 5 с.
		schedEvents = func(ctx context.Context) (<-chan ngp.Event, error) {
			var session ngp.Session
			if err := system.Do(ctx, func(_ context.Context, s ngp.Session) error {
				session = s
				return nil
			}); err != nil {
				return nil, err
			}
			return conn.Subscribe(ctx, ngp.SubscribeOptions{ID: ngp.SubscriptionID(instance, "schedexec"), Session: session})
		}
		discoveryOptions := discovery.Options{
			Instance: instance, Publisher: deps.Hub, Do: httpapi.ExportSessionDo(deps.Sessions), Log: log,
		}
		if cfg.TestSupport && cfg.TestResetURL != "" {
			// На подделке DELETE должен уложиться в 5 с чередователя; на NGP остаются 9/10 с ADR-029.
			discoveryOptions.StopWait = 250 * time.Millisecond
			discoveryOptions.StopTimeout = 4 * time.Second
		}
		discoveryService = discovery.New(conn, conn, discoveryOptions)
		defer discoveryService.Close()
		deps.Discovery = discoveryService
		exportService.Instance = instance
		exportService.Log = log
		exportService.Publisher = deps.Hub
		exportService.Do = httpapi.ExportSessionDo(deps.Sessions)
		serverInfo := serverinfo.New(conn)
		serverInfo.IPScanMax = cfg.IPScanMax
		liveIndex := live.New(live.Options{
			Instance: instance, Source: conn, Store: cache, Publisher: deps.Hub,
			Build: httpapi.BuildIndex(serverInfo, versions), Log: log, Versions: versions, KV: conn,
			Refresh: httpapi.RefreshCameras(conn, versions), RebuildTimeout: cfg.IndexBuildBudget,
			Observe: visObserve, OnAudit: visAudit,
		})
		defer liveIndex.Close()
		deps.IndexSource = httpapi.NewSystemIndexSource(cache, serverInfo, versions, liveIndex,
			httpapi.SystemIndexOptions{
				System: system, Visibility: vis,
				// План «Большой домен», 3.6: индекс строится при старте, до готовности чтения — 503.
				Startup: httpapi.StartupOptions{Enabled: true, Log: log},
			})
		// ADR-024: при промахе индекса путь записи ждёт события до cfg.MissWait, если недавно была запись.
		miss := &httpapi.MissWaiter{Wait: cfg.MissWait, Records: records, KV: conn}
		disks := serverdisks.NewCache(conn)
		deps.Writer = &httpapi.UnitWriter{NGP: conn, Versions: versions, Instance: instance, Operations: records, Miss: miss, Disks: disks}
		stepper := httpapi.NewOperationStepper(cfg.TestOpResolve)
		stepper.ServerInfo = serverInfo
		stepper.Disks = disks
		stepper.Source = deps.IndexSource
		stepper.Sessions = deps.Sessions
		stepper.Records = records
		stepper.Publisher = deps.Hub
		if deps.Rules != nil {
			stepper.Gone = deps.Rules.Gone // каскад удаления в правила у шага delete любой операции (Р8)
		}
		local := oprun.NewLocalOperations()
		runner = &oprun.Runner{
			Instance: instance, Sessions: deps.Sessions, KV: conn, Conn: conn,
			Records: records, Stepper: stepper, Publisher: oprun.NewLocalPublisher(deps.Hub, local),
			OnDone: stepper.Forget, Options: operationOptions(cfg),
		}
		deps.Operations = &httpapi.OperationService{
			Records: records, Runner: runner, KV: conn, Source: deps.IndexSource,
			Catalog: deps.Kinds, Stepper: stepper, Miss: miss, ServerInfo: serverInfo, Discovery: discoveryService,
			Rules: deps.Rules, Rights: conn,
		}
		observer = &oprun.Observer{Sessions: deps.Sessions, KV: conn, Records: records, Publisher: deps.Hub, Local: local}
		go warmIndex(log, deps.IndexSource, deps.Sessions)
		// В-Б2: без прав настройки устройств и архивов у системной учётки индекс неполон молча —
		// предупреждение в журнал, старт не прерывается.
		go httpapi.CheckSystemRights(context.Background(), log, system, conn)
		go httpapi.EnsureServiceRole(context.Background(), log, system, conn)
		afterStandReset = func(generation uint64) {
			liveIndex.Retire(generation)
			if visForget != nil {
				visForget() // наборы ролей прошлого поколения описывают другие данные и права (ФВ-7)
			}
			exportService.ForgetLinkKey()
			discoveryService.Reset()
			if schedExec != nil {
				schedExec.Notify()
			}
			select {
			case rulesPollNow <- struct{}{}:
			default:
			}
			// Подписка нового поколения открывается с индексом: без прогрева экземпляр, к которому
			// не идут запросы (только поток SSE), не получал бы событий до первого чтения.
			go warmIndex(log, deps.IndexSource, deps.Sessions)
		}
	}
	if deps.Hub == nil {
		deps.Hub = httpapi.NewHub(deps.Stream, deps.Sessions)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if runner != nil && observer != nil {
		go pollOperations(ctx, runner, observer)
	}
	if exportService != nil {
		go pollExports(ctx, exportService)
	}
	if discoveryService != nil {
		go pollDiscovery(ctx, discoveryService)
	}
	if deps.Access != nil {
		go pollAccess(ctx, deps.Access)
	}
	if deps.Rules != nil {
		go pollRules(ctx, deps.Rules, rulesPollNow)
	}

	if deps.Schedules != nil {
		go deps.Schedules.WatchMode(ctx)
	}
	if schedExec != nil {
		go schedExec.Run(ctx)
		if schedEvents != nil {
			go schedExec.Watch(ctx, schedEvents)
		}
	}

	deps.Tests.Elsewhere = deps.Hub.MarkElsewhere
	if exportService != nil {
		deps.Tests.Exports = exportService
	}
	if standEnabled {
		watch := standWatch(log, stand, deps.Hub, afterStandReset)
		deps.Tests.Events = signaler
		deps.Tests.AfterReset = watch.Check
		// Т10: прогрев и частичный ответ — в состоянии стенда, общем для экземпляров.
		deps.Tests.Flags = stand
		go watch.Run(ctx, standWatchInterval)
	}

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           httpapi.WithStandState(httpapi.New(deps), stand, standEnabled),
		ReadHeaderTimeout: 5 * time.Second,
		// WriteTimeout не задан: иначе поток SSE рвётся.
	}

	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		log.Error("не удалось занять адрес", "addr", cfg.Listen, "error", err)
		os.Exit(1)
	}
	log.Info("слушаю", "addr", cfg.Listen)
	if err := serve(ctx, srv, ln, 5*time.Second); err != nil {
		log.Error("сервер остановился с ошибкой", "error", err)
		os.Exit(1)
	}
	log.Info("сервер остановлен")
}

// standAccess — сброс прав и пользователей стенда к набору (план 3.2, X17). Защищены учётки
// desired.json (В-138), системный аккаунт и учётка З-1: без них бакенд теряет доступ к стенду.
func standAccess(cfg config.Config, conn *ngp.Conn, log *slog.Logger) (*standreset.Access, error) {
	fixture, err := os.ReadFile(cfg.TestStandFixture)
	if err != nil {
		return nil, fmt.Errorf("набор прав стенда: %w", err)
	}
	if _, err := standreset.ParseFixtureAccess(fixture); err != nil {
		return nil, fmt.Errorf("набор прав стенда %s: %w", cfg.TestStandFixture, err)
	}
	users, err := standreset.ReadStandUsers(cfg.TestStandDesired)
	if err != nil {
		return nil, err
	}
	return &standreset.Access{
		Store:      &standreset.NGPAccess{Store: conn, Log: log},
		Fixture:    fixture,
		StandUsers: users,
		Protected:  []string{cfg.System.User, cfg.DevLogin.User},
	}, nil
}

// fixtureUserPassword — пароль пользователей набора на стенде (С-Н5 доводки 0.11.1): выводится из пароля
// системной учётки — оба экземпляра знают его без общей записи, а в журнал и окружение он не попадает.
func fixtureUserPassword(cfg config.Config) string {
	secret := cfg.System.Password
	if secret == "" {
		secret = cfg.DevLogin.Password
	}
	return standreset.FixtureUserPassword(secret)
}

// standBackend — состояние, сброс и флаги стенда: standreset.HTTP или standreset.KV.
type standBackend interface {
	httpapi.StandStateReader
	httpapi.Resetter
	httpapi.StandFlags
}

// standWatchInterval — как часто экземпляр сверяет поколение стенда, если /test/reset пришёл
// на другой экземпляр.
const standWatchInterval = 500 * time.Millisecond

// standWatch шлёт потокам экземпляра test.reset на смену поколения стенда; reset переводит живой
// индекс на новое поколение (план 0.3, раздел 3.7).
func standWatch(log *slog.Logger, stand httpapi.StandStateReader, hub *sse.Hub, reset func(uint64)) *httpapi.StandWatch {
	return &httpapi.StandWatch{Stand: stand, OnChange: func(generation uint64) {
		log.Info("стенд сброшен: test.reset в потоки", "generation", generation)
		if reset != nil {
			reset(generation)
		}
		hub.PublishAll(sse.Message{"type": "test.reset", "payload": map[string]any{}})
	}}
}

func warmIndex(log *slog.Logger, source httpapi.IndexSource, sessions httpapi.Sessions) {
	if err := httpapi.WarmIndex(context.Background(), source, sessions); err != nil {
		log.Warn("прогрев индекса не удался", "error", err)
	}
}

// serve обслуживает ln, пока ctx не отменён, затем останавливает сервер.
// Контекст запросов порождён от ctx: Shutdown сам его не отменяет, а потоки SSE
// ждут именно его, поэтому при остановке они завершаются сразу.
func serve(ctx context.Context, srv *http.Server, ln net.Listener, grace time.Duration) error {
	srv.BaseContext = func(net.Listener) context.Context { return ctx }
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), grace)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

func newDeps(table *caps.Table, cfg config.Config) (httpapi.Deps, error) {
	watchMax, err := caps.WatchMax()
	if err != nil {
		return httpapi.Deps{}, err
	}
	return httpapi.Deps{
		Caps:             table,
		Kinds:            kinds.Default(),
		LocalOriginsOnly: cfg.DevLogin.Enabled,
		LoopbackHostOnly: cfg.DevLogin.Enabled || cfg.TestSupport,
		TrustedProxies:   cfg.TrustedProxies,
		Stream: sse.Options{
			Keepalive: 15 * time.Second, NewClientID: sse.RandomClientID, WatchMax: watchMax,
		},
	}, nil
}

func versionOptions(cfg config.Config) unitver.Options {
	return unitver.Options{Lease: cfg.TestLease, Skew: cfg.TestSkew}
}

func operationOptions(cfg config.Config) oprun.Options {
	return oprun.Options{Lease: cfg.TestOpLease, Skew: cfg.TestOpSkew, Resolve: cfg.TestOpResolve}
}

func schedOptions(cfg config.Config) schedexec.Options {
	t := cfg.TestSched
	return schedexec.Options{Lease: t.Lease, Skew: t.Skew, Poll: t.Poll, Hold: t.Hold, Reconcile: t.Reconcile}
}

func pollOperations(ctx context.Context, runner *oprun.Runner, observer *oprun.Observer) {
	interval := runner.Options.Poll
	if interval <= 0 {
		interval = 2 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := runner.Poll(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("опрос исполнителя операций не удался", "error", err)
		}
		if err := observer.Poll(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("опрос событий операций не удался", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// nullOriginAllowed — отражать ли Origin: null при ключе служебных операций (К-4, вариант в).
// Origin: null присылает и страница с диска, и sandbox-iframe любого сайта, а З-1 входит в NGP
// за любого вызывающего. Поэтому null разрешён только с поддельным NGP на loopback (или без NGP);
// с настоящим NGP страница тестов открывается с HTTP-адреса на loopback (tests/acceptance/run.py, С-К4).
func nullOriginAllowed(cfg config.Config) bool {
	return cfg.NGP.Addr == "" || netutil.IsLoopbackAddr(cfg.NGP.Addr)
}

// logNullOriginRefused пишет при старте, что Origin: null не принимается: страница тестов с диска
// к такому экземпляру не подключится.
func logNullOriginRefused(log *slog.Logger, cfg config.Config) {
	if cfg.TestSupport && !nullOriginAllowed(cfg) {
		log.Info("Origin: null не принимается: NGP не на loopback, страницу тестов открывать с HTTP-адреса на loopback",
			"ngp_addr", cfg.NGP.Addr)
	}
}

// applyTestSupport включает служебные операции /test/* и отражение Origin: null
// по ключу CONFIGURATOR_TEST_SUPPORT=1 (null — только при nullOriginAllowed). Resetter
// создаётся, только если задан CONFIGURATOR_TEST_RESET_URL.
func applyTestSupport(d *httpapi.Deps, cfg config.Config) {
	if !cfg.TestSupport {
		return
	}
	d.AllowNullOrigin = nullOriginAllowed(cfg)
	d.Tests.Enabled = true
	if cfg.TestResetURL != "" {
		d.Tests.Resetter = standreset.HTTP{URL: cfg.TestResetURL}
	}
}

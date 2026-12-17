// Пакет config собирает настройки бакенда из флагов и переменных окружения.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"configurator-backend/internal/netutil"

	"configurator-backend/internal/ngp"
)

// Config — настройки процесса. Следующие задачи добавляют сюда поля.
type Config struct {
	// Listen — адрес и порт HTTP-сервера, например 127.0.0.1:18081.
	Listen string
	// NGP — подключение к NGP; задаётся CONFIGURATOR_NGP_*.
	NGP ngp.Config
	// DevLogin — разработческая заглушка входа З-1.
	DevLogin DevLogin
	// System — системный аккаунт NGP общего индекса (план «Большой домен», 3.5).
	System SystemAccount
	// VisibilityAll — CONFIGURATOR_VISIBILITY_ALL=1: откат на заглушку К-32 «все видят всё» вместо
	// фильтра видимости по правам NGP (решение 8 плана ФВ-1). Без флага работает фильтр.
	VisibilityAll bool
	// VisibilitySets — CONFIGURATOR_VISIBILITY_SETS: сколько наборов ролей фильтр держит в памяти
	// (решение 7 плана ФВ-1); по умолчанию 64.
	VisibilitySets int
	// IndexBuildBudget — CONFIGURATOR_INDEX_BUILD_BUDGET: срок одного построения общего индекса
	// (план «Большой домен», 3.6); 0 — index.DefaultBuildBudget (10 мин).
	IndexBuildBudget time.Duration
	// MissWait — CONFIGURATOR_MISS_WAIT: сколько путь записи ждёт объекты запроса в индексе после
	// недавней записи на другом экземпляре (ADR-024); по умолчанию 1 с, «0» выключает, не больше 10 с.
	MissWait time.Duration
	// IPScanMax — CONFIGURATOR_IP_SCAN_MAX: предел адресов команды probe сервера; по умолчанию 1024.
	IPScanMax int
	// TrustedProxies — CONFIGURATOR_TRUSTED_PROXIES: адреса и сети (CIDR) через запятую, от которых
	// бакенд берёт адрес клиента из X-Forwarded-For / X-Real-IP для x-ngp-request-origin-address.
	// Пусто — адрес сокета (план 4, G1).
	TrustedProxies []netip.Prefix
	// TestSupport — CONFIGURATOR_TEST_SUPPORT=1: служебные операции /test/*; только на loopback.
	TestSupport bool
	// TestResetURL — CONFIGURATOR_TEST_RESET_URL: адрес управления поддельным NGP для /test/reset.
	TestResetURL string
	// TestStand — CONFIGURATOR_TEST_STAND: «ngp» — служебные операции на реальном NGP, состояние
	// стенда в SharedKV (план С-стенд, 3.1); пусто — поддельный NGP по TestResetURL.
	TestStand string
	// TestStandDesired — CONFIGURATOR_TEST_STAND_DESIRED: файл желаемого состояния объектов NGP.
	TestStandDesired string
	// TestStandFixture — CONFIGURATOR_TEST_STAND_FIXTURE: набор, роли и пользователи которого
	// сброс стенда пишет в NGP (план 3.2, X17).
	TestStandFixture string
	// TestStandRules — CONFIGURATOR_TEST_STAND_RULES: набор, правила которого (rules, ruleVersions)
	// и справочник сброс пишет в SharedKV (X22). На стенде — набор генератора scripts/stand-fixture.py:
	// цели его правил — объекты стенда (ПС-2 приёмки 3.3). Пусто — TestStandFixture.
	TestStandRules string
	// TestLease и TestSkew — короткие сроки захвата для сценариев; читаются только при TestSupport.
	TestLease time.Duration
	TestSkew  time.Duration
	// TestOpLease, TestOpSkew и TestOpResolve — сроки аренды и Q групповых операций; только при TestSupport.
	TestOpLease   time.Duration
	TestOpSkew    time.Duration
	TestOpResolve time.Duration
	// TestSched — сроки исполнителя расписаний для сценария T-13 (план 3.4); только при TestSupport.
	TestSched SchedTiming
}

// DevLogin — настройки заглушки З-1 (docs/dev-notes/заглушки.md).
type DevLogin struct {
	// Enabled — CONFIGURATOR_DEV_LOGIN=1; по умолчанию выключена.
	Enabled bool
	// User и Password — учётка NGP из CONFIGURATOR_DEV_NGP_USER и CONFIGURATOR_DEV_NGP_PASSWORD.
	User, Password string
	// ActAsPassword — CONFIGURATOR_TEST_ACTAS_PASSWORD: пароль учётки actAs на стенде, если он
	// не совпадает с Password (В-82). Пусто — actAs входит с Password (В-82).
	ActAsPassword string
	// ActAsPasswords — свой пароль логина actAs на стенде (Б-3, решение владельца 2026-11-30):
	// пары CONFIGURATOR_TEST_ACTAS_USER/_PASSWORD и CONFIGURATOR_STAND_NARROW_NGP_USER/_PASSWORD
	// из deploy/stand.env. Логин без пары входит с ActAsPassword.
	ActAsPasswords map[string]string
	// AllowRemote — CONFIGURATOR_DEV_LOGIN_ALLOW_REMOTE=1: разрешить З-1 на адресе не loopback.
	AllowRemote bool
}

// SystemAccount — учётка NGP, от имени которой бакенд строит общий индекс и держит подписку.
// CONFIGURATOR_SYSTEM_NGP_USER и CONFIGURATOR_SYSTEM_NGP_PASSWORD; без них — учётка З-1.
// В-Б2: роль учётки обязана иметь FEATURE_ACCESS_DEVICES_SETUP и FEATURE_ACCESS_ARCHIVES_SETUP
// (deploy/README.md); при старте их проверяет httpapi.CheckSystemRights.
type SystemAccount struct {
	User, Password string
}

// Load читает настройки. getenv — источник переменных окружения (os.Getenv в
// боевом запуске), listen — значение флага --listen.
func Load(getenv func(string) string, listen string) (Config, error) {
	cfg := Config{
		Listen: listen,
		NGP: ngp.Config{
			Addr:        getenv("CONFIGURATOR_NGP_ADDR"),
			CAFile:      getenv("CONFIGURATOR_NGP_CA_FILE"),
			ServerName:  getenv("CONFIGURATOR_NGP_SERVER_NAME"),
			CallTimeout: ngp.DefaultCallTimeout,
			// Узел NGP бакенда (Г-10). Без CONFIGURATOR_NGP_NODE — имя сертификата: на стенде
			// сертификат узла выписан на имя узла (scripts/stand-nodes.py). В продукте не проверено.
			Node: getenv("CONFIGURATOR_NGP_NODE"),
		},
		DevLogin: DevLogin{
			Enabled:        getenv("CONFIGURATOR_DEV_LOGIN") == "1",
			User:           getenv("CONFIGURATOR_DEV_NGP_USER"),
			Password:       getenv("CONFIGURATOR_DEV_NGP_PASSWORD"),
			ActAsPassword:  getenv("CONFIGURATOR_TEST_ACTAS_PASSWORD"),
			AllowRemote:    getenv("CONFIGURATOR_DEV_LOGIN_ALLOW_REMOTE") == "1",
			ActAsPasswords: actAsPasswords(getenv),
		},
		System: SystemAccount{
			User:     getenv("CONFIGURATOR_SYSTEM_NGP_USER"),
			Password: getenv("CONFIGURATOR_SYSTEM_NGP_PASSWORD"),
		},
		VisibilityAll:    getenv("CONFIGURATOR_VISIBILITY_ALL") == "1",
		VisibilitySets:   64,
		IPScanMax:        1024,
		TestSupport:      getenv("CONFIGURATOR_TEST_SUPPORT") == "1",
		TestResetURL:     getenv("CONFIGURATOR_TEST_RESET_URL"),
		TestStand:        getenv("CONFIGURATOR_TEST_STAND"),
		TestStandDesired: "tests/stand/desired.json",
		TestStandFixture: "tests/fakengp/data/one-domain.json",
	}
	if raw := getenv("CONFIGURATOR_VISIBILITY_SETS"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value <= 0 {
			return Config{}, fmt.Errorf("CONFIGURATOR_VISIBILITY_SETS: нужно положительное целое, получено %q", raw)
		}
		cfg.VisibilitySets = value
	}
	if raw := getenv("CONFIGURATOR_IP_SCAN_MAX"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value <= 0 {
			return Config{}, fmt.Errorf("CONFIGURATOR_IP_SCAN_MAX: нужно положительное целое, получено %q", raw)
		}
		cfg.IPScanMax = value
	}
	for _, raw := range strings.Split(getenv("CONFIGURATOR_TRUSTED_PROXIES"), ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(raw)
		if err != nil {
			addr, addrErr := netip.ParseAddr(raw)
			if addrErr != nil {
				return Config{}, fmt.Errorf("CONFIGURATOR_TRUSTED_PROXIES: %q — не адрес и не сеть", raw)
			}
			prefix = netip.PrefixFrom(addr.Unmap(), addr.Unmap().BitLen())
		}
		cfg.TrustedProxies = append(cfg.TrustedProxies, prefix.Masked())
	}
	if cfg.NGP.Node == "" {
		cfg.NGP.Node = cfg.NGP.ServerName
	}
	if path := getenv("CONFIGURATOR_TEST_STAND_DESIRED"); path != "" {
		cfg.TestStandDesired = path
	}
	if path := getenv("CONFIGURATOR_TEST_STAND_FIXTURE"); path != "" {
		cfg.TestStandFixture = path
	}
	cfg.TestStandRules = cfg.TestStandFixture
	if path := getenv("CONFIGURATOR_TEST_STAND_RULES"); path != "" {
		cfg.TestStandRules = path
	}
	missWait, err := missWait(getenv("CONFIGURATOR_MISS_WAIT"))
	if err != nil {
		return Config{}, err
	}
	cfg.MissWait = missWait
	if raw := getenv("CONFIGURATOR_INDEX_BUILD_BUDGET"); raw != "" {
		var err error
		if cfg.IndexBuildBudget, err = testDuration(getenv, "CONFIGURATOR_INDEX_BUILD_BUDGET"); err != nil {
			return Config{}, err
		}
	}
	if cfg.TestSupport {
		var err error
		if cfg.TestLease, err = testDuration(getenv, "CONFIGURATOR_TEST_LEASE"); err != nil {
			return Config{}, err
		}
		if cfg.TestSkew, err = testDuration(getenv, "CONFIGURATOR_TEST_SKEW"); err != nil {
			return Config{}, err
		}
		if cfg.TestOpLease, err = testDuration(getenv, "CONFIGURATOR_TEST_OP_LEASE"); err != nil {
			return Config{}, err
		}
		if cfg.TestOpSkew, err = testDuration(getenv, "CONFIGURATOR_TEST_OP_SKEW"); err != nil {
			return Config{}, err
		}
		if cfg.TestOpResolve, err = testDuration(getenv, "CONFIGURATOR_TEST_OP_RESOLVE"); err != nil {
			return Config{}, err
		}
		for key, field := range map[string]*time.Duration{
			"CONFIGURATOR_TEST_SCHED_LEASE":     &cfg.TestSched.Lease,
			"CONFIGURATOR_TEST_SCHED_SKEW":      &cfg.TestSched.Skew,
			"CONFIGURATOR_TEST_SCHED_POLL":      &cfg.TestSched.Poll,
			"CONFIGURATOR_TEST_SCHED_HOLD":      &cfg.TestSched.Hold,
			"CONFIGURATOR_TEST_SCHED_RECONCILE": &cfg.TestSched.Reconcile,
		} {
			if *field, err = testDuration(getenv, key); err != nil {
				return Config{}, err
			}
		}
	}
	switch {
	case cfg.TestStand == "":
	case cfg.TestStand != "ngp":
		return Config{}, fmt.Errorf("CONFIGURATOR_TEST_STAND: известен только режим ngp, получено %q", cfg.TestStand)
	case !cfg.TestSupport:
		return Config{}, errors.New("CONFIGURATOR_TEST_STAND=ngp требует CONFIGURATOR_TEST_SUPPORT=1")
	case cfg.TestResetURL != "":
		return Config{}, errors.New("CONFIGURATOR_TEST_STAND=ngp и CONFIGURATOR_TEST_RESET_URL взаимоисключающие")
	case !cfg.DevLogin.Enabled:
		return Config{}, errors.New("CONFIGURATOR_TEST_STAND=ngp требует разработческого входа CONFIGURATOR_DEV_LOGIN=1")
	}
	if cfg.TestSupport && !netutil.IsLoopbackAddr(listen) {
		return Config{}, errors.New("служебные операции /test/* на адресе не loopback запрещены")
	}
	if d := cfg.DevLogin; d.Enabled {
		if d.User == "" || d.Password == "" {
			return Config{}, errors.New("CONFIGURATOR_DEV_LOGIN=1 требует CONFIGURATOR_DEV_NGP_USER и CONFIGURATOR_DEV_NGP_PASSWORD")
		}
		if !d.AllowRemote && !netutil.IsLoopbackAddr(listen) {
			return Config{}, errors.New("разработческий вход З-1 на адресе не loopback запрещён; нужен CONFIGURATOR_DEV_LOGIN_ALLOW_REMOTE=1")
		}
		if (cfg.System.User == "") != (cfg.System.Password == "") {
			return Config{}, errors.New("CONFIGURATOR_SYSTEM_NGP_USER и CONFIGURATOR_SYSTEM_NGP_PASSWORD задаются вместе")
		}
		if cfg.System.User == "" {
			cfg.System = SystemAccount{User: d.User, Password: d.Password}
		}
	}
	return cfg, nil
}

// missWait разбирает CONFIGURATOR_MISS_WAIT: пусто — 1 с; 0 — не ждать; дольше 10 с — ошибка:
// ожидание держит запрос записи, а событие, которое не дошло за 10 с, уже не ждут.
func missWait(raw string) (time.Duration, error) {
	if raw == "" {
		return time.Second, nil
	}
	if raw == "0" {
		return 0, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < 0 || d > 10*time.Second {
		return 0, fmt.Errorf("CONFIGURATOR_MISS_WAIT: нужен срок от 0 до 10s, получено %q", raw)
	}
	return d, nil
}

// testDuration читает положительный срок; пусто — 0.
// SchedTiming — сроки исполнителя расписаний (L, S, опрос, Q, R; ADR-032); нули — значения по умолчанию.
type SchedTiming struct {
	Lease, Skew, Poll, Hold, Reconcile time.Duration
}

func testDuration(getenv func(string) string, key string) (time.Duration, error) {
	raw := getenv(key)
	if raw == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s: нужен положительный срок, получено %q", key, raw)
	}
	return d, nil
}

// actAsPasswords собирает пароли логинов actAs стенда из пар логин/пароль окружения (Б-3).
func actAsPasswords(getenv func(string) string) map[string]string {
	var out map[string]string
	for _, pair := range [][2]string{
		{"CONFIGURATOR_TEST_ACTAS_USER", "CONFIGURATOR_TEST_ACTAS_PASSWORD"},
		{"CONFIGURATOR_STAND_NARROW_NGP_USER", "CONFIGURATOR_STAND_NARROW_NGP_PASSWORD"},
	} {
		login, password := getenv(pair[0]), getenv(pair[1])
		if login == "" || password == "" {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[login] = password
	}
	return out
}

package config

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestLoadKeepsListen(t *testing.T) {
	cfg, err := Load(func(string) string { return "" }, "127.0.0.1:18081")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if cfg.Listen != "127.0.0.1:18081" {
		t.Errorf("Listen = %q, ожидали 127.0.0.1:18081", cfg.Listen)
	}
}

func TestLoadReadsNGP(t *testing.T) {
	env := map[string]string{
		"CONFIGURATOR_NGP_ADDR":        "127.0.0.1:21109",
		"CONFIGURATOR_NGP_CA_FILE":     "/tmp/ca.pem",
		"CONFIGURATOR_NGP_SERVER_NAME": "localhost",
	}
	cfg, err := Load(func(k string) string { return env[k] }, "127.0.0.1:18081")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.NGP.Addr != "127.0.0.1:21109" || cfg.NGP.CAFile != "/tmp/ca.pem" || cfg.NGP.ServerName != "localhost" {
		t.Errorf("NGP = %+v", cfg.NGP)
	}
	if cfg.NGP.CallTimeout != 3*time.Second {
		t.Errorf("CallTimeout = %v, ожидали 3s", cfg.NGP.CallTimeout)
	}
}

func devEnv(extra map[string]string) func(string) string {
	env := map[string]string{
		"CONFIGURATOR_DEV_LOGIN":        "1",
		"CONFIGURATOR_VISIBILITY_ALL":   "1",
		"CONFIGURATOR_DEV_NGP_USER":     "root",
		"CONFIGURATOR_DEV_NGP_PASSWORD": "secret-pass",
	}
	for k, v := range extra {
		env[k] = v
	}
	return func(k string) string { return env[k] }
}

func TestDevLoginOffByDefault(t *testing.T) {
	cfg, err := Load(func(string) string { return "" }, "0.0.0.0:18081")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DevLogin.Enabled {
		t.Error("З-1 включена без CONFIGURATOR_DEV_LOGIN=1")
	}
}

func TestDevLoginReadsEnv(t *testing.T) {
	cfg, err := Load(devEnv(nil), "127.0.0.1:18081")
	if err != nil {
		t.Fatal(err)
	}
	d := cfg.DevLogin
	if !d.Enabled || d.User != "root" || d.Password != "secret-pass" || d.AllowRemote || d.ActAsPassword != "" {
		t.Errorf("DevLogin = %+v", d)
	}
}

func TestDevLoginActAsPassword(t *testing.T) {
	cfg, err := Load(devEnv(map[string]string{"CONFIGURATOR_TEST_ACTAS_PASSWORD": "actas-pass"}), "127.0.0.1:18081")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DevLogin.ActAsPassword != "actas-pass" {
		t.Errorf("ActAsPassword = %q", cfg.DevLogin.ActAsPassword)
	}
}

// Б-3: пароль на каждый логин стенда — пары CONFIGURATOR_TEST_ACTAS_* и CONFIGURATOR_STAND_NARROW_NGP_*.
func TestDevLoginActAsPasswordsByLogin(t *testing.T) {
	cfg, err := Load(devEnv(map[string]string{
		"CONFIGURATOR_TEST_ACTAS_USER": "root2", "CONFIGURATOR_TEST_ACTAS_PASSWORD": "root2-pass",
		"CONFIGURATOR_STAND_NARROW_NGP_USER": "u1", "CONFIGURATOR_STAND_NARROW_NGP_PASSWORD": "u1-pass",
	}), "127.0.0.1:18081")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"root2": "root2-pass", "u1": "u1-pass"}
	if got := cfg.DevLogin.ActAsPasswords; !reflect.DeepEqual(got, want) {
		t.Errorf("ActAsPasswords = %v, ожидали %v", got, want)
	}
}

func TestDevLoginRemoteRefused(t *testing.T) {
	for _, listen := range []string{"0.0.0.0:18081", ":18081", "192.168.1.5:18081"} {
		if _, err := Load(devEnv(nil), listen); err == nil {
			t.Errorf("--listen %s: ожидали ошибку", listen)
		}
	}
	for _, listen := range []string{"127.0.0.1:18081", "localhost:18081", "[::1]:18081"} {
		if _, err := Load(devEnv(nil), listen); err != nil {
			t.Errorf("--listen %s: %v", listen, err)
		}
	}
	cfg, err := Load(devEnv(map[string]string{"CONFIGURATOR_DEV_LOGIN_ALLOW_REMOTE": "1"}), "0.0.0.0:18081")
	if err != nil {
		t.Fatalf("с ALLOW_REMOTE=1: %v", err)
	}
	if !cfg.DevLogin.AllowRemote {
		t.Error("AllowRemote не прочитан")
	}
}

func TestDevLoginRemoteAllowedWhenDisabled(t *testing.T) {
	if _, err := Load(func(string) string { return "" }, "0.0.0.0:18081"); err != nil {
		t.Fatal(err)
	}
}

func TestDevLoginNeedsCredentials(t *testing.T) {
	for _, miss := range []string{"CONFIGURATOR_DEV_NGP_USER", "CONFIGURATOR_DEV_NGP_PASSWORD"} {
		_, err := Load(devEnv(map[string]string{miss: ""}), "127.0.0.1:18081")
		if err == nil {
			t.Errorf("без %s ожидали ошибку", miss)
		}
	}
}

func TestDevLoginErrorsDoNotLeakPassword(t *testing.T) {
	_, err := Load(devEnv(nil), "0.0.0.0:18081")
	if err == nil || strings.Contains(err.Error(), "secret-pass") {
		t.Errorf("err = %v", err)
	}
}

func TestTestSupportRemoteRefused(t *testing.T) {
	env := func(k string) string {
		return map[string]string{"CONFIGURATOR_TEST_SUPPORT": "1"}[k]
	}
	if _, err := Load(env, "0.0.0.0:18081"); err == nil {
		t.Fatal("ожидали отказ на адресе не loopback")
	}
	if _, err := Load(env, ":18081"); err == nil {
		t.Fatal("ожидали отказ на пустом хосте")
	}
}

func TestTestSupportReadsEnv(t *testing.T) {
	env := map[string]string{"CONFIGURATOR_TEST_SUPPORT": "1", "CONFIGURATOR_TEST_RESET_URL": "http://127.0.0.1:21110"}
	cfg, err := Load(func(k string) string { return env[k] }, "127.0.0.1:18081")
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.TestSupport || cfg.TestResetURL != "http://127.0.0.1:21110" {
		t.Fatalf("%+v", cfg)
	}
	cfg, err = Load(func(string) string { return "" }, "0.0.0.0:18081")
	if err != nil || cfg.TestSupport {
		t.Fatalf("по умолчанию выключено: %+v %v", cfg, err)
	}
}

func TestVersionTimingOnlyWithTestSupport(t *testing.T) {
	env := map[string]string{
		"CONFIGURATOR_TEST_SUPPORT": "1",
		"CONFIGURATOR_TEST_LEASE":   "5s",
		"CONFIGURATOR_TEST_SKEW":    "100ms",
	}
	cfg, err := Load(func(k string) string { return env[k] }, "127.0.0.1:18081")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TestLease != 5*time.Second || cfg.TestSkew != 100*time.Millisecond {
		t.Fatalf("сроки стенда = %v, %v", cfg.TestLease, cfg.TestSkew)
	}

	env["CONFIGURATOR_TEST_SUPPORT"] = ""
	cfg, err = Load(func(k string) string { return env[k] }, "127.0.0.1:18081")
	if err != nil || cfg.TestLease != 0 || cfg.TestSkew != 0 {
		t.Fatalf("сроки без ключа стенда = %v, %v, err=%v", cfg.TestLease, cfg.TestSkew, err)
	}
}

func TestOperationTimingOnlyWithTestSupport(t *testing.T) {
	env := map[string]string{
		"CONFIGURATOR_TEST_SUPPORT":    "1",
		"CONFIGURATOR_TEST_OP_LEASE":   "4s",
		"CONFIGURATOR_TEST_OP_SKEW":    "200ms",
		"CONFIGURATOR_TEST_OP_RESOLVE": "2s",
	}
	cfg, err := Load(func(k string) string { return env[k] }, "127.0.0.1:18081")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TestOpLease != 4*time.Second || cfg.TestOpSkew != 200*time.Millisecond || cfg.TestOpResolve != 2*time.Second {
		t.Fatalf("сроки операций = %v, %v, %v", cfg.TestOpLease, cfg.TestOpSkew, cfg.TestOpResolve)
	}
	env["CONFIGURATOR_TEST_SUPPORT"] = ""
	cfg, err = Load(func(k string) string { return env[k] }, "127.0.0.1:18081")
	if err != nil || cfg.TestOpLease != 0 || cfg.TestOpSkew != 0 || cfg.TestOpResolve != 0 {
		t.Fatalf("сроки без ключа = %v, %v, %v, err=%v", cfg.TestOpLease, cfg.TestOpSkew, cfg.TestOpResolve, err)
	}
}

// T-13 (план 3.4, раздел 4.3): сроки исполнителя расписаний для сценариев — только при TestSupport.
func TestScheduleExecutorTimingOnlyWithTestSupport(t *testing.T) {
	env := map[string]string{
		"CONFIGURATOR_TEST_SUPPORT":         "1",
		"CONFIGURATOR_TEST_SCHED_LEASE":     "4s",
		"CONFIGURATOR_TEST_SCHED_SKEW":      "1s",
		"CONFIGURATOR_TEST_SCHED_POLL":      "500ms",
		"CONFIGURATOR_TEST_SCHED_HOLD":      "10s",
		"CONFIGURATOR_TEST_SCHED_RECONCILE": "5s",
	}
	cfg, err := Load(func(k string) string { return env[k] }, "127.0.0.1:18081")
	if err != nil {
		t.Fatal(err)
	}
	want := SchedTiming{Lease: 4 * time.Second, Skew: time.Second, Poll: 500 * time.Millisecond, Hold: 10 * time.Second, Reconcile: 5 * time.Second}
	if cfg.TestSched != want {
		t.Fatalf("сроки исполнителя = %+v, want %+v", cfg.TestSched, want)
	}
	env["CONFIGURATOR_TEST_SCHED_HOLD"] = "soon"
	if _, err := Load(func(k string) string { return env[k] }, "127.0.0.1:18081"); err == nil {
		t.Fatal("CONFIGURATOR_TEST_SCHED_HOLD=soon принят")
	}
	env["CONFIGURATOR_TEST_SUPPORT"] = ""
	cfg, err = Load(func(k string) string { return env[k] }, "127.0.0.1:18081")
	if err != nil || cfg.TestSched != (SchedTiming{}) {
		t.Fatalf("сроки без ключа стенда = %+v, err=%v", cfg.TestSched, err)
	}
}

func TestVersionTimingRejectsInvalidValues(t *testing.T) {
	for _, value := range []string{"", "0s", "-1s", "soon"} {
		env := map[string]string{"CONFIGURATOR_TEST_SUPPORT": "1", "CONFIGURATOR_TEST_LEASE": value}
		_, err := Load(func(k string) string { return env[k] }, "127.0.0.1:18081")
		if value == "" {
			if err != nil {
				t.Fatalf("пустой срок: %v", err)
			}
			continue
		}
		if err == nil {
			t.Errorf("CONFIGURATOR_TEST_LEASE=%q принят", value)
		}
	}
}

// ФВ-7 (решение 8 плана ФВ-1): без флага — настоящий фильтр, флаг К-32 — откат на «все видят всё».
func TestVisibilityFilterByDefault(t *testing.T) {
	cfg, err := Load(devEnv(map[string]string{"CONFIGURATOR_VISIBILITY_ALL": ""}), "127.0.0.1:18081")
	if err != nil || cfg.VisibilityAll || cfg.VisibilitySets != 64 {
		t.Fatalf("без флага: VisibilityAll=%v, VisibilitySets=%d, %v; ожидали фильтр и предел 64", cfg.VisibilityAll, cfg.VisibilitySets, err)
	}
	cfg, err = Load(devEnv(nil), "127.0.0.1:18081")
	if err != nil || !cfg.VisibilityAll {
		t.Fatalf("с флагом: VisibilityAll=%v, %v", cfg.VisibilityAll, err)
	}
	cfg, err = Load(devEnv(map[string]string{"CONFIGURATOR_VISIBILITY_SETS": "3"}), "127.0.0.1:18081")
	if err != nil || cfg.VisibilitySets != 3 {
		t.Fatalf("CONFIGURATOR_VISIBILITY_SETS=3: %d, %v", cfg.VisibilitySets, err)
	}
	for _, raw := range []string{"0", "-1", "x"} {
		if _, err := Load(devEnv(map[string]string{"CONFIGURATOR_VISIBILITY_SETS": raw}), "127.0.0.1:18081"); err == nil {
			t.Errorf("CONFIGURATOR_VISIBILITY_SETS=%q принят", raw)
		}
	}
}

// БД-6: системный аккаунт — своя учётка или, без неё, учётка З-1; логин и пароль только вместе.
func TestSystemAccount(t *testing.T) {
	cfg, err := Load(devEnv(nil), "127.0.0.1:18081")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.System != (SystemAccount{User: "root", Password: "secret-pass"}) {
		t.Errorf("без своей учётки System = %+v, ожидали учётку З-1", cfg.System.User)
	}
	cfg, err = Load(devEnv(map[string]string{
		"CONFIGURATOR_SYSTEM_NGP_USER": "svc", "CONFIGURATOR_SYSTEM_NGP_PASSWORD": "svc-pass",
	}), "127.0.0.1:18081")
	if err != nil || cfg.System.User != "svc" || cfg.System.Password != "svc-pass" {
		t.Errorf("своя учётка: %q, %v", cfg.System.User, err)
	}
	if _, err := Load(devEnv(map[string]string{"CONFIGURATOR_SYSTEM_NGP_USER": "svc"}), "127.0.0.1:18081"); err == nil {
		t.Error("логин без пароля принят")
	}
}

// БД-7: срок построения общего индекса задаёт CONFIGURATOR_INDEX_BUILD_BUDGET.
func TestIndexBuildBudget(t *testing.T) {
	cfg, err := Load(func(k string) string {
		if k == "CONFIGURATOR_INDEX_BUILD_BUDGET" {
			return "5m"
		}
		return ""
	}, "127.0.0.1:18081")
	if err != nil || cfg.IndexBuildBudget != 5*time.Minute {
		t.Fatalf("IndexBuildBudget = %v, %v", cfg.IndexBuildBudget, err)
	}
	if _, err := Load(func(k string) string {
		if k == "CONFIGURATOR_INDEX_BUILD_BUDGET" {
			return "много"
		}
		return ""
	}, "127.0.0.1:18081"); err == nil {
		t.Fatal("неверный срок принят")
	}
}

// С-СОСТ: CONFIGURATOR_TEST_STAND=ngp — режим стенда на реальном NGP (план С-стенд, 3.1).
func TestTestStandMode(t *testing.T) {
	stand := map[string]string{"CONFIGURATOR_TEST_SUPPORT": "1", "CONFIGURATOR_TEST_STAND": "ngp"}
	cfg, err := Load(devEnv(stand), "127.0.0.1:18081")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TestStand != "ngp" {
		t.Fatalf("TestStand = %q", cfg.TestStand)
	}
	if cfg.TestStandDesired != "tests/stand/desired.json" {
		t.Fatalf("TestStandDesired по умолчанию = %q", cfg.TestStandDesired)
	}
	stand["CONFIGURATOR_TEST_STAND_DESIRED"] = "/tmp/stand-desired.json"
	cfg, err = Load(devEnv(stand), "127.0.0.1:18081")
	if err != nil || cfg.TestStandDesired != "/tmp/stand-desired.json" {
		t.Fatalf("TestStandDesired = %q, err=%v", cfg.TestStandDesired, err)
	}
	delete(stand, "CONFIGURATOR_TEST_STAND_DESIRED")
	refused := map[string]map[string]string{
		"неизвестный режим":      {"CONFIGURATOR_TEST_SUPPORT": "1", "CONFIGURATOR_TEST_STAND": "fake"},
		"без служебных операций": {"CONFIGURATOR_TEST_STAND": "ngp"},
		"вместе с адресом поддельного NGP": {"CONFIGURATOR_TEST_SUPPORT": "1", "CONFIGURATOR_TEST_STAND": "ngp",
			"CONFIGURATOR_TEST_RESET_URL": "http://127.0.0.1:21110"},
	}
	for name, env := range refused {
		if _, err := Load(devEnv(env), "127.0.0.1:18081"); err == nil {
			t.Errorf("%s: ожидали ошибку", name)
		}
	}
	if _, err := Load(func(k string) string { return stand[k] }, "127.0.0.1:18081"); err == nil {
		t.Error("без разработческего входа: ожидали ошибку")
	}
}

// Г-10: узел NGP бакенда — CONFIGURATOR_NGP_NODE, без него — имя сертификата CONFIGURATOR_NGP_SERVER_NAME.
func TestNGPNode(t *testing.T) {
	env := map[string]string{"CONFIGURATOR_NGP_SERVER_NAME": "Node1"}
	cfg, err := Load(devEnv(env), "127.0.0.1:18081")
	if err != nil || cfg.NGP.Node != "Node1" {
		t.Fatalf("Node по умолчанию = %q, err=%v", cfg.NGP.Node, err)
	}
	env["CONFIGURATOR_NGP_NODE"] = "Node2"
	cfg, err = Load(devEnv(env), "127.0.0.1:18081")
	if err != nil || cfg.NGP.Node != "Node2" {
		t.Fatalf("Node = %q, err=%v", cfg.NGP.Node, err)
	}
}

// ADR-024: ожидание индекса при промахе — CONFIGURATOR_MISS_WAIT; по умолчанию 1 с, «0» выключает.
func TestMissWait(t *testing.T) {
	load := func(raw string) (Config, error) {
		return Load(func(k string) string {
			if k == "CONFIGURATOR_MISS_WAIT" {
				return raw
			}
			return ""
		}, "127.0.0.1:18081")
	}
	for raw, want := range map[string]time.Duration{"": time.Second, "0": 0, "250ms": 250 * time.Millisecond} {
		cfg, err := load(raw)
		if err != nil || cfg.MissWait != want {
			t.Fatalf("CONFIGURATOR_MISS_WAIT=%q: %v, %v; want %v", raw, cfg.MissWait, err, want)
		}
	}
	for _, raw := range []string{"-1s", "много", "11s"} {
		if _, err := load(raw); err == nil {
			t.Fatalf("CONFIGURATOR_MISS_WAIT=%q принят", raw)
		}
	}
}

// ПС-2 приёмки 3.3: правила стенда — из набора стенда, права — из своего набора.
func TestStandRulesFixtureDefaultsToStandFixture(t *testing.T) {
	cfg, err := Load(func(string) string { return "" }, "127.0.0.1:18081")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TestStandRules != cfg.TestStandFixture {
		t.Fatalf("TestStandRules = %q, want %q", cfg.TestStandRules, cfg.TestStandFixture)
	}
	env := map[string]string{"CONFIGURATOR_TEST_STAND_RULES": ".run/stand-c/api/fixtures/one-domain.json"}
	cfg, err = Load(func(k string) string { return env[k] }, "127.0.0.1:18081")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TestStandRules != ".run/stand-c/api/fixtures/one-domain.json" || cfg.TestStandFixture != "tests/fakengp/data/one-domain.json" {
		t.Fatalf("TestStandRules = %q, TestStandFixture = %q", cfg.TestStandRules, cfg.TestStandFixture)
	}
}

// TestTrustedProxies: CONFIGURATOR_TRUSTED_PROXIES — сети и адреса через запятую (G1).
func TestTrustedProxies(t *testing.T) {
	cfg, err := Load(func(k string) string {
		if k == "CONFIGURATOR_TRUSTED_PROXIES" {
			return "127.0.0.1, 10.0.0.0/8,::1"
		}
		return ""
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprint(cfg.TrustedProxies)
	if got != "[127.0.0.1/32 10.0.0.0/8 ::1/128]" {
		t.Fatalf("TrustedProxies = %s", got)
	}
	if _, err := Load(func(k string) string {
		if k == "CONFIGURATOR_TRUSTED_PROXIES" {
			return "proxy.local"
		}
		return ""
	}, ""); err == nil || !strings.Contains(err.Error(), "CONFIGURATOR_TRUSTED_PROXIES") {
		t.Fatalf("ошибка для имени вместо адреса: %v", err)
	}
	if cfg, _ := Load(func(string) string { return "" }, ""); len(cfg.TrustedProxies) != 0 {
		t.Fatalf("по умолчанию доверенных прокси нет: %v", cfg.TrustedProxies)
	}
}

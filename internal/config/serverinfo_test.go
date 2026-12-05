package config

import "testing"

func TestIPScanMax(t *testing.T) {
	cfg, err := Load(func(string) string { return "" }, "127.0.0.1:18081")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.IPScanMax; got != 1024 {
		t.Fatalf("IPScanMax по умолчанию = %d, ожидали 1024", got)
	}
	cfg, err = Load(func(key string) string {
		if key == "CONFIGURATOR_IP_SCAN_MAX" {
			return "2"
		}
		return ""
	}, "127.0.0.1:18081")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.IPScanMax; got != 2 {
		t.Fatalf("IPScanMax = %d, ожидали 2", got)
	}
	for _, raw := range []string{"0", "-1", "many"} {
		_, err := Load(func(key string) string {
			if key == "CONFIGURATOR_IP_SCAN_MAX" {
				return raw
			}
			return ""
		}, "127.0.0.1:18081")
		if err == nil {
			t.Errorf("CONFIGURATOR_IP_SCAN_MAX=%q принят", raw)
		}
	}
}

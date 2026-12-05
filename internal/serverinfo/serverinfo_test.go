package serverinfo

import (
	"context"
	"errors"
	"testing"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
)

type platformFake struct {
	fail  bool
	calls int
}

func (f *platformFake) HostPlatformInfo(context.Context, string) (ngp.HostPlatformInfo, error) {
	f.calls++
	if f.fail {
		return ngp.HostPlatformInfo{}, errors.New("узел недоступен")
	}
	return ngp.HostPlatformInfo{
		ServerVersion: "5.8.0.129-e10b8d3028", ComputerName: "host-a",
		AdditionalInfo: map[string]string{"addon__IPDriverPack": "3.94.571", "addon__DetectorPack": "3.17.2.2"},
	}, nil
}

func (f *platformFake) LogLevels(context.Context, []string) (map[string]string, []string, error) {
	if f.fail {
		return nil, nil, errors.New("узел недоступен")
	}
	return map[string]string{"Node1": "LOG_LEVEL_WARNING"}, nil, nil
}

func (f *platformFake) SetLogLevel(context.Context, []string, string) ([]string, error) {
	return nil, errors.New("не используется")
}

func (f *platformFake) SelfInfoAt(context.Context, ngp.NodeDialer, string) (ngp.SelfInfo, error) {
	return ngp.SelfInfo{}, errors.New("не используется")
}

func (f *platformFake) EnumerateNodes(context.Context) ([]ngp.NodeInfo, error) {
	return nil, errors.New("не используется")
}

func TestNodePropertiesKeepLastSuccess(t *testing.T) {
	fake := &platformFake{}
	service := &Service{NGP: fake}
	node := index.Node{UID: "hosts/Node1", ID: "Node1", State: "STARTED"}
	first := service.NodeProperties(t.Context(), []index.Node{node})[0]
	if first["version"] != "5.8.0.129-e10b8d3028" || first["hostname"] != "host-a" || first["logLevel"] != "WARN" {
		t.Fatalf("первое чтение: %#v", first)
	}
	fake.fail = true
	node.State = "STOPPED"
	second := service.NodeProperties(t.Context(), []index.Node{node})[0]
	for _, name := range []string{"version", "clientVersion", "driversPackVersion", "detectorPackVersion", "hostname", "logLevel"} {
		if second[name] != first[name] {
			t.Errorf("%s после отказа = %#v, ожидали %#v", name, second[name], first[name])
		}
	}
	if second["state"] != "stopped" || second["stateText"] != "Остановлен" {
		t.Fatalf("состояние после отказа: %#v", second)
	}
}

func TestConsoleLogLevel(t *testing.T) {
	for input, want := range map[string]string{
		"LOG_LEVEL_ERR": "ERROR", "ERR": "ERROR",
		"LOG_LEVEL_WARNING": "WARN", "WARNING": "WARN",
		"LOG_LEVEL_INFO": "INFO", "LOG_LEVEL_DEBUG": "DEBUG", "LOG_LEVEL_TRACE": "TRACE",
	} {
		if got := consoleLogLevel(input); got != want {
			t.Errorf("%s → %s, ожидали %s", input, got, want)
		}
	}
}

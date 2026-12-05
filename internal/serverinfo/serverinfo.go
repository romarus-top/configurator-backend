// Пакет serverinfo читает свойства узлов NGP и выполняет команды сервера.
package serverinfo

import (
	"context"
	"sync"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
)

const platformParallel = 16

// NGP — вызовы адаптера, нужные свойствам сервера.
type NGP interface {
	HostPlatformInfo(ctx context.Context, node string) (ngp.HostPlatformInfo, error)
	LogLevels(ctx context.Context, nodes []string) (map[string]string, []string, error)
	SetLogLevel(ctx context.Context, nodes []string, level string) ([]string, error)
	SelfInfoAt(ctx context.Context, dialer ngp.NodeDialer, addr string) (ngp.SelfInfo, error)
	EnumerateNodes(ctx context.Context) ([]ngp.NodeInfo, error)
}

// Service кэширует последние успешно прочитанные свойства платформы и журнала узла.
// Встраивание соединения сохраняет SnapshotSource: Load вызывает NodeProperties на сборке индекса.
type Service struct {
	*ngp.Conn
	NGP       NGP
	IPScanMax int

	mu    sync.Mutex
	cache map[string]map[string]any
}

func New(conn *ngp.Conn) *Service {
	return &Service{Conn: conn, NGP: conn, cache: map[string]map[string]any{}}
}

func (s *Service) source() NGP {
	if s.NGP != nil {
		return s.NGP
	}
	return s.Conn
}

// Props возвращает свойства сервера по его внешнему uid.
func (s *Service) Props(ctx context.Context, serverUID string) map[string]any {
	nodes, err := s.source().EnumerateNodes(ctx)
	if err != nil {
		return map[string]any{}
	}
	for _, node := range nodes {
		if serverUID != node.UID && serverUID != node.Name && serverUID != externalUID(node) {
			continue
		}
		converted := []index.Node{{UID: node.UID, ID: node.Name, Name: node.DisplayName, Allocated: node.Allocated, State: node.State}}
		props := s.NodeProperties(ctx, converted)[0]
		props["state"], props["stateText"] = index.ServerState(node.State)
		return props
	}
	return map[string]any{}
}

// NodeProperties пополняет узлы при сборке индекса. Ошибка узла не срывает снимок:
// остаются последние успешно прочитанные значения или пустые строки до первого успеха.
func (s *Service) NodeProperties(ctx context.Context, nodes []index.Node) []map[string]any {
	names := make([]string, len(nodes))
	for i, node := range nodes {
		names[i] = nodeName(node)
	}
	levels := map[string]string{}
	if len(names) > 0 {
		if read, _, err := s.source().LogLevels(ctx, names); err == nil {
			levels = read
		}
	}

	platform := make([]ngp.HostPlatformInfo, len(nodes))
	answered := make([]bool, len(nodes))
	slots := make(chan struct{}, platformParallel)
	var wg sync.WaitGroup
	for i := range nodes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			info, err := s.source().HostPlatformInfo(ctx, names[i])
			if err == nil {
				platform[i], answered[i] = info, true
			}
		}()
	}
	wg.Wait()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache == nil {
		s.cache = map[string]map[string]any{}
	}
	out := make([]map[string]any, len(nodes))
	for i, node := range nodes {
		name := names[i]
		cached := s.cache[name]
		props := map[string]any{
			"version": "", "clientVersion": "", "driversPackVersion": "",
			"detectorPackVersion": "", "hostname": "", "logLevel": "",
		}
		for key, value := range cached {
			props[key] = value
		}
		if answered[i] {
			props["version"] = platform[i].ServerVersion
			props["clientVersion"] = platform[i].ServerVersion
			props["driversPackVersion"] = platform[i].AdditionalInfo["addon__IPDriverPack"]
			props["detectorPackVersion"] = platform[i].AdditionalInfo["addon__DetectorPack"]
			props["hostname"] = platform[i].ComputerName
		}
		if level, ok := levels[name]; ok {
			props["logLevel"] = consoleLogLevel(level)
		}
		s.cache[name] = props
		props["state"], props["stateText"] = index.ServerState(node.State)
		out[i] = props
	}
	return out
}

func nodeName(node index.Node) string {
	if node.ID != "" {
		return node.ID
	}
	return node.Name
}

func externalUID(node ngp.NodeInfo) string {
	if extid.FromNGP(node.Name) == node.Name {
		return node.Name
	}
	return extid.FromNGP(node.UID)
}

func consoleLogLevel(level string) string {
	switch level {
	case "LOG_LEVEL_ERR", "ERR":
		return "ERROR"
	case "LOG_LEVEL_WARNING", "WARNING":
		return "WARN"
	case "LOG_LEVEL_INFO", "INFO":
		return "INFO"
	case "LOG_LEVEL_DEBUG", "DEBUG":
		return "DEBUG"
	case "LOG_LEVEL_TRACE", "TRACE":
		return "TRACE"
	default:
		return ""
	}
}

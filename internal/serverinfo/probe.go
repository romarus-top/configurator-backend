package serverinfo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

const probeParallel = 64

// Target — один адрес команды probe сервера.
type Target struct {
	IP   string `json:"ip"`
	Port int    `json:"port"`
}

// ProbeItem — результат адреса; порядок совпадает с запросом.
type ProbeItem struct {
	IP       string  `json:"ip"`
	Port     int     `json:"port"`
	Status   string  `json:"status"`
	ServerID *string `json:"serverId"`
	DomainID *string `json:"domainId"`
}

type ProbeResult struct {
	Items []ProbeItem `json:"items"`
}

// ParseTargets проверяет params.targets и предел адресов.
func ParseTargets(params map[string]any, max int) ([]Target, error) {
	if max <= 0 {
		max = 1024
	}
	raw, ok := params["targets"]
	if !ok {
		return nil, targetsProblem("Нужен непустой список targets")
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, targetsProblem("Список targets не прочитан")
	}
	var targets []Target
	if err := json.Unmarshal(data, &targets); err != nil {
		return nil, targetsProblem("Каждый адрес требует строку ip и целый port")
	}
	if len(targets) == 0 {
		return nil, targetsProblem("Нужен непустой список targets")
	}
	if len(targets) > max {
		return nil, problem.New(http.StatusUnprocessableEntity, "IP_RANGE_TOO_LARGE", fmt.Sprintf("Адресов больше %d", max))
	}
	for _, target := range targets {
		if net.ParseIP(target.IP) == nil || target.Port < 1 || target.Port > 65535 {
			return nil, targetsProblem("Неверный ip или port")
		}
	}
	return targets, nil
}

func targetsProblem(message string) *problem.Problem {
	p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, message)
	p.Field = "/params/targets"
	return p
}

// Probe проверяет адреса прямыми GetSelfInfo. Unauthenticated от живого NativeBL означает found:
// свободный узел не принимает токен домена (docs/dev-notes/стенд-3.1-пробы.md:75-88).
func (s *Service) Probe(ctx context.Context, targets []Target) (ProbeResult, error) {
	max := s.IPScanMax
	if max <= 0 {
		max = 1024
	}
	if len(targets) == 0 {
		return ProbeResult{}, targetsProblem("Нужен непустой список targets")
	}
	if len(targets) > max {
		return ProbeResult{}, problem.New(http.StatusUnprocessableEntity, "IP_RANGE_TOO_LARGE", fmt.Sprintf("Адресов больше %d", max))
	}
	nodes, err := s.source().EnumerateNodes(ctx)
	if err != nil {
		return ProbeResult{}, err
	}
	domainID, err := s.currentDomain(ctx)
	if err != nil {
		return ProbeResult{}, err
	}
	allocated := map[string]ngp.NodeInfo{}
	free := map[string]ngp.NodeInfo{}
	for _, node := range nodes {
		if node.Allocated {
			allocated[node.Name] = node
		} else {
			for _, endpoint := range node.GRPCEndpoints {
				free[endpoint] = node
			}
		}
	}

	result := ProbeResult{Items: make([]ProbeItem, len(targets))}
	slots := make(chan struct{}, probeParallel)
	var wg sync.WaitGroup
	for i, target := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			item := ProbeItem{IP: target.IP, Port: target.Port, Status: "dead"}
			endpoint := net.JoinHostPort(target.IP, fmt.Sprintf("%d", target.Port))
			info, probeErr := s.source().SelfInfoAt(ctx, nil, endpoint)
			freeNode, knownFree := free[endpoint]
			switch {
			case probeErr == nil && info.Domain != "" && allocated[info.NodeName].Name != "":
				node := allocated[info.NodeName]
				uid := externalUID(node)
				item.Status, item.ServerID, item.DomainID = "in-domain", &uid, &domainID
			case probeErr == nil && info.Domain == "":
				item.Status = "found"
				if knownFree {
					uid := externalUID(freeNode)
					item.ServerID = &uid
				}
			case isUnauthenticated(probeErr):
				item.Status = "found"
				if knownFree {
					uid := externalUID(freeNode)
					item.ServerID = &uid
				}
			}
			result.Items[i] = item
		}()
	}
	wg.Wait()
	return result, nil
}

func isUnauthenticated(err error) bool {
	var p *problem.Problem
	return errors.As(err, &p) && p.Status == http.StatusUnauthorized
}

func (s *Service) currentDomain(ctx context.Context) (string, error) {
	source, ok := s.source().(interface {
		ListUnitsStream(context.Context, []string, int32) ([]ngp.Unit, []string, []string, error)
	})
	if !ok {
		return "", errors.New("serverinfo: источник не читает домен")
	}
	roots, _, _, err := source.ListUnitsStream(ctx, []string{"root"}, 0)
	if err != nil {
		return "", err
	}
	for _, root := range roots {
		for _, child := range root.Children {
			if child.Type == "Domain" {
				return extid.FromNGP(child.UID), nil
			}
		}
	}
	return "", errors.New("serverinfo: домен не найден")
}

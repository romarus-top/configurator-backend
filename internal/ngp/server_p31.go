package ngp

import (
	"context"
	"errors"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
)

// HostPlatformInfo — версии и имя компьютера узла.
type HostPlatformInfo struct {
	ServerVersion  string
	ComputerName   string
	AdditionalInfo map[string]string
}

func (c *Conn) HostPlatformInfo(ctx context.Context, node string) (HostPlatformInfo, error) {
	if err := ctx.Err(); err != nil {
		return HostPlatformInfo{}, ToProblem(err)
	}
	resp, err := domainpb.NewDomainServiceClient(c.cc).GetHostPlatformInfo(ctx, &domainpb.GetHostPlatformInfoRequest{NodeName: node})
	if err != nil {
		return HostPlatformInfo{}, ToProblem(err)
	}
	return HostPlatformInfo{
		ServerVersion: resp.GetServerVersion(), ComputerName: resp.GetComputerName(),
		AdditionalInfo: resp.GetAdditionalInfo(),
	}, nil
}

// LogLevels возвращает коды LogLevel NGP по узлам и список failed_nodes.
func (c *Conn) LogLevels(ctx context.Context, nodes []string) (map[string]string, []string, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, ToProblem(err)
	}
	resp, err := configpb.NewServerSettingsClient(c.cc).GetLogLevel(ctx, &configpb.GetLogLevelRequest{Nodes: nodes})
	if err != nil {
		return nil, nil, ToProblem(err)
	}
	levels := make(map[string]string, len(resp.GetNodeLogLevel()))
	for node, level := range resp.GetNodeLogLevel() {
		levels[node] = level.String()
	}
	return levels, resp.GetFailedNodes(), nil
}

// SetLogLevel ставит уровень по коду NGP, например LOG_LEVEL_DEBUG, и возвращает failed_nodes.
func (c *Conn) SetLogLevel(ctx context.Context, nodes []string, level string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, ToProblem(err)
	}
	value, ok := configpb.LogLevel_value[level]
	if !ok {
		return nil, errors.New("ngp: неизвестный уровень журнала")
	}
	resp, err := configpb.NewServerSettingsClient(c.cc).SetLogLevel(ctx, &configpb.SetLogLevelRequest{
		Nodes: nodes, LogLevel: configpb.LogLevel(value),
	})
	if err != nil {
		return nil, ToProblem(err)
	}
	return resp.GetFailedNodes(), nil
}

// SetDomainDisplayName меняет display_name домена общим ChangeConfig.changed.
func (c *Conn) SetDomainDisplayName(ctx context.Context, name string) (ChangeResult, error) {
	if err := ctx.Err(); err != nil {
		return ChangeResult{}, ToProblem(err)
	}
	units, _, _, err := c.ListUnitsStream(ctx, []string{"root"}, 0)
	if err != nil {
		return ChangeResult{}, err
	}
	for _, root := range units {
		for _, child := range root.Children {
			if child.Type == "Domain" {
				return c.ChangeConfig(ctx, nil, []UnitChange{{
					UID: child.UID, Type: "Domain", Props: map[string]any{"display_name": name},
				}}, nil)
			}
		}
	}
	return ChangeResult{}, errors.New("ngp: домен не найден в корне")
}

package ngp

import (
	"context"
	"errors"
	"fmt"
	"io"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"github.com/romarus-top/configurator-backend/internal/problem"
)

// ErrNotSent — вызов не дошёл до ChangeConfig: NGP ничего не создал, и исход шага известен.
// Ошибку самого ChangeConfig так не помечаем: запрос мог дойти до NGP.
var ErrNotSent = errors.New("ngp: ChangeConfig не отправлен")

type notSentError struct{ err error }

func (e notSentError) Error() string   { return e.err.Error() }
func (e notSentError) Unwrap() []error { return []error{ErrNotSent, e.err} }

// AddDevice читает factory узла и создаёт DeviceIpint с модельными детьми одним ChangeConfig.
func (c *Conn) AddDevice(ctx context.Context, node string, props map[string]any) (string, AddResult, error) {
	return c.addCreatedUnit(ctx, node, "Node", "DeviceIpint", props)
}

// AddStorage читает factory узла и создаёт MultimediaStorage.
func (c *Conn) AddStorage(ctx context.Context, node string, props map[string]any) (string, AddResult, error) {
	return c.addCreatedUnit(ctx, node, "Node", "MultimediaStorage", props)
}

// AddVolume читает factory хранилища и создаёт ArchiveVolume отдельным ChangeConfig.
// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1000-1013 — хранилище должно уже существовать.
func (c *Conn) AddVolume(ctx context.Context, storageUID string, props map[string]any) (string, AddResult, error) {
	return c.addCreatedUnit(ctx, storageUID, "MultimediaStorage", "ArchiveVolume", props)
}

func (c *Conn) addCreatedUnit(ctx context.Context, parentUID, parentType, unitType string, props map[string]any) (string, AddResult, error) {
	if err := ctx.Err(); err != nil {
		return "", AddResult{}, notSentError{ToProblem(err)}
	}
	if parentType == "Node" {
		resolved, err := c.resolveNodeUID(ctx, parentUID)
		if err != nil {
			return "", AddResult{}, notSentError{err}
		}
		parentUID = resolved
	}
	if err := c.readCreationFactory(ctx, parentUID, unitType); err != nil {
		return "", AddResult{}, notSentError{err}
	}
	result, err := c.ChangeConfig(ctx, []UnitAdd{{
		ParentUID: parentUID, ParentType: parentType, Type: unitType, Props: props,
	}}, nil, nil)
	if err != nil {
		return "", AddResult{}, err
	}
	created := AddResult{Failed: result.Failed}
	if len(result.Added) > 0 {
		created.UID = result.Added[0].UID
	}
	return created.UID, created, nil
}

func (c *Conn) readCreationFactory(ctx context.Context, parentUID, unitType string) error {
	// NGP: ../ngp.axxon/BL/NativeBL/NodesConfigurator.cpp:263-273 — factory DeviceIpint и MultimediaStorage
	// возвращается узлом; чтение только потоковым RPC по В-41.
	stream, err := c.config.ListUnitsStream(ctx, &configpb.ListUnitsStreamRequest{
		UnitUids: []string{parentUID}, DisplayMode: int32(configpb.EUnitDisplayMode_VM_WITH_FACTORY),
	})
	if err != nil {
		return ToProblem(err)
	}
	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return ToProblem(err)
		}
		for _, unit := range resp.GetUnits() {
			for _, factory := range unit.GetFactory() {
				if factory.GetType() == unitType {
					return nil
				}
			}
		}
	}
	return problem.New(422, problem.CodeNotSupported, fmt.Sprintf("NGP не отдал factory %s для %s", unitType, parentUID))
}

func (c *Conn) resolveNodeUID(ctx context.Context, node string) (string, error) {
	nodes, err := c.EnumerateNodes(ctx)
	if err != nil {
		return "", err
	}
	for _, candidate := range nodes {
		if candidate.UID == node || candidate.Name == node {
			return candidate.UID, nil
		}
	}
	return node, nil
}

// Remove удаляет корневые объекты через ChangeConfig и сохраняет failed как есть.
func (c *Conn) Remove(ctx context.Context, uids []UnitRemove) (ChangeResult, error) {
	if err := ctx.Err(); err != nil {
		return ChangeResult{}, ToProblem(err)
	}
	return c.ChangeConfig(ctx, nil, nil, uids)
}

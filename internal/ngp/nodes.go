package ngp

import (
	"context"

	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
)

// NodeInfo — узел из EnumerateNodes и его состояние процесса.
type NodeInfo struct {
	UID         string
	Name        string
	DisplayName string
	State       string
	Allocated   bool
}

// FreeNode — узел NGP, не входящий в домен.
type FreeNode struct {
	Name        string
	DisplayName string
	State       string
}

// EnumerateNodes возвращает узлы домена и свободные узлы с состоянием Node.state.
func (c *Conn) EnumerateNodes(ctx context.Context) ([]NodeInfo, error) {
	client := domainpb.NewDomainManagerClient(c.cc)
	resp, err := client.EnumerateNodes(ctx, &domainpb.EnumerateNodesRequest{})
	if err != nil {
		return nil, ToProblem(err)
	}
	nodes := make([]NodeInfo, 0, len(resp.GetNodes())+len(resp.GetFreeNodes()))
	for _, node := range resp.GetNodes() {
		nodes = append(nodes, convertNodeInfo(node, true))
	}
	for _, node := range resp.GetFreeNodes() {
		nodes = append(nodes, convertNodeInfo(node, false))
	}
	return nodes, nil
}

func convertNodeInfo(node *domainpb.Node, allocated bool) NodeInfo {
	return NodeInfo{
		UID:         "hosts/" + node.GetName(),
		Name:        node.GetName(),
		DisplayName: node.GetDisplayName(),
		State:       node.GetState().String(),
		Allocated:   allocated,
	}
}

// FreeNodes возвращает известные NGP узлы без домена.
// NGP: ../ngp.axxon/BL/NativeBL/DomainManager.cpp:104-127 — узлы с пустым DomainName попадают в free_nodes.
func (c *Conn) FreeNodes(ctx context.Context) ([]FreeNode, error) {
	infos, err := c.EnumerateNodes(ctx)
	if err != nil {
		return nil, err
	}
	nodes := make([]FreeNode, 0, len(infos))
	for _, node := range infos {
		if !node.Allocated {
			nodes = append(nodes, FreeNode{Name: node.Name, DisplayName: node.DisplayName, State: node.State})
		}
	}
	return nodes, nil
}

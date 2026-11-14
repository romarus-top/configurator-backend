package ngp

import (
	"context"

	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
)

// FreeNode — узел NGP, не входящий в домен.
type FreeNode struct {
	Name        string
	DisplayName string
}

// FreeNodes возвращает известные NGP узлы без домена.
// NGP: ../ngp.axxon/BL/NativeBL/DomainManager.cpp:104-127 — узлы с пустым DomainName попадают в free_nodes.
func (c *Conn) FreeNodes(ctx context.Context) ([]FreeNode, error) {
	client := domainpb.NewDomainManagerClient(c.cc)
	resp, err := client.EnumerateNodes(ctx, &domainpb.EnumerateNodesRequest{})
	if err != nil {
		return nil, ToProblem(err)
	}
	nodes := make([]FreeNode, 0, len(resp.GetFreeNodes()))
	for _, node := range resp.GetFreeNodes() {
		nodes = append(nodes, FreeNode{Name: node.GetName(), DisplayName: node.GetDisplayName()})
	}
	return nodes, nil
}

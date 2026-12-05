package ngp

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"configurator-backend/internal/problem"

	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
)

// NodeInfo — узел из EnumerateNodes и его состояние процесса.
type NodeInfo struct {
	UID           string
	Name          string
	DisplayName   string
	State         string
	GRPCEndpoints []string
	Allocated     bool
}

// FreeNode — узел NGP, не входящий в домен.
type FreeNode struct {
	Name          string
	DisplayName   string
	State         string
	GRPCEndpoints []string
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
		UID:           "hosts/" + node.GetName(),
		Name:          node.GetName(),
		DisplayName:   node.GetDisplayName(),
		State:         node.GetState().String(),
		GRPCEndpoints: append([]string(nil), node.GetGrpcEndpoints()...),
		Allocated:     allocated,
	}
}

// AddNode принимает свободный узел в домен и возвращает статус ответа NGP.
func (c *Conn) AddNode(ctx context.Context, node string, endpoints []string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", ToProblem(err)
	}
	req := &domainpb.AddNodeRequest{NodeName: node}
	if len(endpoints) > 0 {
		req.Option = &domainpb.AddNodeRequest_CorbaInterface{CorbaInterface: &domainpb.AddNodeRequest_CorbaInterfaceOption{
			Endpoints: append([]string(nil), endpoints...),
		}}
	}
	client := domainpb.NewDomainManagerClient(c.cc)
	resp, err := client.AddNode(ctx, req)
	if err != nil {
		// Д1-3, В-В3: INVALID_ARGUMENT — точный отказ NGP по адресам узла: «Unknown endpoints» или
		// «real node name differs from the requested» (../ngp.axxon/BL/NativeBL/DomainManager.cpp:255-259, :296-304).
		if st, ok := status.FromError(err); ok && st.Code() == codes.InvalidArgument {
			p := problem.New(422, problem.CodeValidationFailed, "NGP не принял адреса узла: "+st.Message())
			p.Field = "/endpoints"
			return "", p
		}
		return "", ToProblem(err)
	}
	return resp.GetStatus().String(), nil
}

// DropNode исключает узел из домена и возвращает статус ответа NGP.
func (c *Conn) DropNode(ctx context.Context, node string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", ToProblem(err)
	}
	client := domainpb.NewDomainManagerClient(c.cc)
	resp, err := client.DropNode(ctx, &domainpb.DropNodeRequest{NodeName: node})
	if err != nil {
		return "", ToProblem(err)
	}
	return resp.GetStatus().String(), nil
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
			nodes = append(nodes, FreeNode{Name: node.Name, DisplayName: node.DisplayName, State: node.State, GRPCEndpoints: append([]string(nil), node.GRPCEndpoints...)})
		}
	}
	return nodes, nil
}

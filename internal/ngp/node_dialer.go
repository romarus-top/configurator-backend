package ngp

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	"configurator-backend/internal/problem"
)

// NodeDialer открывает прямое соединение с узлом по адресу NativeBL.
type NodeDialer interface {
	DialNode(ctx context.Context, endpoint string) (*Conn, error)
}

// NodeDialerFunc превращает функцию в NodeDialer; удобно для тестового транспорта.
type NodeDialerFunc func(ctx context.Context, endpoint string) (*Conn, error)

func (f NodeDialerFunc) DialNode(ctx context.Context, endpoint string) (*Conn, error) {
	return f(ctx, endpoint)
}

// tlsNodeDialer использует корень и таймаут основной конфигурации, но общее имя TLS api.ngp.
// Стенд: docs/dev-notes/работа/stand_p31_self.out.txt:11-14 — api.ngp есть в сертификате каждого узла.
type tlsNodeDialer struct{ cfg Config }

func (d tlsNodeDialer) DialNode(_ context.Context, endpoint string) (*Conn, error) {
	cfg := d.cfg
	cfg.Addr = endpoint
	cfg.ServerName = "api.ngp"
	cfg.NodeDialer = nil
	return Dial(cfg)
}

type cachingNodeDialer struct {
	base   NodeDialer
	mu     sync.Mutex
	byAddr map[string]*Conn
}

func newCachingNodeDialer(base NodeDialer) NodeDialer {
	return &cachingNodeDialer{base: base, byAddr: map[string]*Conn{}}
}

func (d *cachingNodeDialer) DialNode(ctx context.Context, endpoint string) (*Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, ToProblem(err)
	}
	if endpoint == "" {
		return nil, errors.New("ngp: пустой адрес узла")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if conn := d.byAddr[endpoint]; conn != nil {
		return conn, nil
	}
	conn, err := d.base.DialNode(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	d.byAddr[endpoint] = conn
	return conn, nil
}

func (c *Conn) connForNode(ctx context.Context, node string) (*Conn, error) {
	if node == "" || (c.node != "" && c.node == node) {
		return c, nil
	}
	nodes, err := c.EnumerateNodes(ctx)
	if err != nil {
		return nil, err
	}
	for _, info := range nodes {
		if info.Name == node && len(info.GRPCEndpoints) > 0 {
			return c.dialer.DialNode(ctx, info.GRPCEndpoints[0])
		}
	}
	return nil, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "у узла NGP нет grpc_endpoints для прямого соединения")
}

// SelfInfo — сведения прямого ответа NgpNodeService.GetSelfInfo.
type SelfInfo struct {
	NodeName          string
	NodeDisplayName   string
	Domain            string
	DomainDisplayName string
	NativeBLEndpoints string
}

// SelfInfoAt опрашивает адрес напрямую с пределом 1,5 с. nil dialer — набор номера основной
// конфигурации без кэша: адрес вводит пользователь, и соединение закрывается после ответа,
// чтобы проверки чужих и мёртвых адресов не копили соединения.
func (c *Conn) SelfInfoAt(ctx context.Context, dialer NodeDialer, addr string) (SelfInfo, error) {
	owned := dialer == nil
	if owned {
		dialer = c.probe
	}
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	conn, err := dialer.DialNode(ctx, addr)
	if err != nil {
		return SelfInfo{}, ToProblem(err)
	}
	if owned {
		defer conn.Close()
	}
	resp, err := domainpb.NewNgpNodeServiceClient(conn.cc).GetSelfInfo(ctx, &domainpb.GetSelfInfoRequest{})
	if err != nil {
		return SelfInfo{}, ToProblem(err)
	}
	return SelfInfo{
		NodeName: resp.GetStatus().GetNodeName(), NodeDisplayName: resp.GetNodeDisplayName(),
		Domain: resp.GetStatus().GetDomain(), DomainDisplayName: resp.GetDomainDisplayName(),
		NativeBLEndpoints: resp.GetStatus().GetNativeBlEndpoints(),
	}, nil
}

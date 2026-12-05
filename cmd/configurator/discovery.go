package main

import (
	"context"
	"log/slog"
	"time"

	"google.golang.org/grpc"

	"configurator-backend/internal/discovery"
	"configurator-backend/internal/ngp"
)

func pollDiscovery(ctx context.Context, service *discovery.Service) {
	for {
		if err := service.Poll(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("опрос документов поиска не удался", "error", err)
		}
		timer := time.NewTimer(service.PollInterval())
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// fakeNodeDialer — тестовый транспорт поддельного NGP: сеть узлов набора не существует,
// поэтому вызов идёт на единственный слушатель, а цель передаётся метаданными.
type fakeNodeDialer struct{ cfg ngp.Config }

type fakeNodeCredentials struct{ target string }

func (c fakeNodeCredentials) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"x-fakengp-target": c.target}, nil
}
func (fakeNodeCredentials) RequireTransportSecurity() bool { return true }

func (d fakeNodeDialer) DialNode(_ context.Context, endpoint string) (*ngp.Conn, error) {
	cfg := d.cfg
	cfg.NodeDialer = nil
	return ngp.Dial(cfg, grpc.WithPerRPCCredentials(fakeNodeCredentials{target: endpoint}))
}

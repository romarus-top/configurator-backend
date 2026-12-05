package main

import (
	"context"
	"log/slog"
	"time"

	"configurator-backend/internal/discovery"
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

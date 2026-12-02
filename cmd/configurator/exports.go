package main

import (
	"context"
	"log/slog"
	"time"

	"configurator-backend/internal/exports"
)

func pollExports(ctx context.Context, service *exports.Service) {
	for {
		if err := service.Poll(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("опрос выгрузок не удался", "error", err)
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

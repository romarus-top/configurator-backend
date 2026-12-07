package main

import (
	"context"
	"log/slog"
	"time"

	"configurator-backend/internal/access"
)

func pollAccess(ctx context.Context, service *access.Service) {
	for {
		if err := service.Poll(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("опрос версии прав не удался", "error", err)
		}
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

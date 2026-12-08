package main

import (
	"context"
	"log/slog"
	"time"

	"configurator-backend/internal/rules"
)

func pollRules(ctx context.Context, service *rules.Service) {
	for {
		if err := service.Poll(ctx, nil); err != nil && ctx.Err() == nil {
			slog.Warn("опрос записей правил не удался", "error", err)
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

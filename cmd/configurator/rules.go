package main

import (
	"context"
	"log/slog"
	"time"

	"configurator-backend/internal/rules"
)

const rulesPollInterval = time.Second

func pollRules(ctx context.Context, service *rules.Service, trigger <-chan struct{}) {
	pollRulesLoop(ctx, func(ctx context.Context) error {
		return service.Poll(ctx, nil)
	}, rulesPollInterval, trigger)
}

func pollRulesLoop(ctx context.Context, poll func(context.Context) error, interval time.Duration, trigger <-chan struct{}) {
	for {
		if err := poll(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("опрос записей правил не удался", "error", err)
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-trigger:
			timer.Stop()
		case <-timer.C:
		}
	}
}

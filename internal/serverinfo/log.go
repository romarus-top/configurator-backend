package serverinfo

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

const (
	logControlTimeout = 2 * time.Second
	logControlPoll    = 50 * time.Millisecond
)

var ngpLogLevels = map[string]string{
	"TRACE": "LOG_LEVEL_TRACE", "DEBUG": "LOG_LEVEL_DEBUG", "INFO": "LOG_LEVEL_INFO",
	"WARN": "LOG_LEVEL_WARNING", "ERROR": "LOG_LEVEL_ERR",
}

// SetLogLevel меняет текущий уровень узла и ждёт подтверждения контрольным GetLogLevel.
// Стенд: docs/dev-notes/стенд-3.1-пробы.md:90-95 — SetLogLevel ставит команду, новый уровень виден через 54–59 мс.
func (s *Service) SetLogLevel(ctx context.Context, serverUID, level string) error {
	ngpLevel, ok := ngpLogLevels[level]
	if !ok {
		p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "Неизвестный уровень журнала")
		p.Field = "/params/level"
		return p
	}
	node, err := s.server(ctx, serverUID)
	if err != nil {
		return err
	}
	failed, err := s.source().SetLogLevel(ctx, []string{node.Name}, ngpLevel)
	if err != nil {
		return err
	}
	if slices.Contains(failed, node.Name) {
		return problem.New(http.StatusConflict, problem.CodeDeviceOffline, "Сервер не принял уровень журнала")
	}

	ctx, cancel := context.WithTimeout(ctx, logControlTimeout)
	defer cancel()
	for {
		levels, _, readErr := s.source().LogLevels(ctx, []string{node.Name})
		if readErr == nil && consoleLogLevel(levels[node.Name]) == level {
			s.mu.Lock()
			if s.cache[node.Name] != nil {
				s.cache[node.Name]["logLevel"] = level
			}
			s.mu.Unlock()
			return nil
		}
		if readErr != nil && ctx.Err() == nil {
			var p *problem.Problem
			if errors.As(readErr, &p) && p.Status == http.StatusUnauthorized || errors.Is(readErr, context.Canceled) {
				return readErr
			}
		}
		timer := time.NewTimer(logControlPoll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "NGP не подтвердил уровень журнала за 2 с")
		case <-timer.C:
		}
	}
}

func (s *Service) server(ctx context.Context, serverUID string) (ngp.NodeInfo, error) {
	nodes, err := s.source().EnumerateNodes(ctx)
	if err != nil {
		return ngp.NodeInfo{}, err
	}
	for _, node := range nodes {
		if serverUID == node.UID || serverUID == node.Name || serverUID == externalUID(node) {
			return node, nil
		}
	}
	return ngp.NodeInfo{}, problem.New(http.StatusNotFound, problem.CodeNotFound, "Сервер не найден")
}

package fakengp

import (
	"context"
	"sync"
	"time"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
)

const defaultLogLevelApplyDelay = 55 * time.Millisecond

type logLevelChange struct {
	level      configpb.LogLevel
	generation uint64
}

type logLevelManager struct {
	mu         sync.Mutex
	applyDelay time.Duration
	levels     map[string]configpb.LogLevel
	pending    map[string]logLevelChange
}

func newLogLevelManager(delay time.Duration) *logLevelManager {
	if delay == 0 {
		delay = defaultLogLevelApplyDelay
	}
	return &logLevelManager{applyDelay: delay, levels: map[string]configpb.LogLevel{}, pending: map[string]logLevelChange{}}
}

func (m *logLevelManager) level(node string) configpb.LogLevel {
	m.mu.Lock()
	defer m.mu.Unlock()
	if level, ok := m.levels[node]; ok {
		return level
	}
	// Стенд: docs/dev-notes/работа/stand_p31_srv.out.txt:67 — стартовый уровень INFO.
	return configpb.LogLevel_LOG_LEVEL_INFO
}

// NGP: ../ngp.axxon/BL/NativeBL/ServerSettings.cpp:117-140 — SetLogLevel ставит команду;
// стенд stand_p31_srv.out.txt:68-71 — новый уровень виден примерно через 55 мс, не сразу.
func (m *logLevelManager) set(node string, level configpb.LogLevel) {
	m.mu.Lock()
	change := m.pending[node]
	change.level = level
	change.generation++
	m.pending[node] = change
	delay := m.applyDelay
	m.mu.Unlock()
	time.AfterFunc(delay, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if current := m.pending[node]; current.generation == change.generation {
			m.levels[node] = level
			delete(m.pending, node)
		}
	})
}

func (m *logLevelManager) resetNode(node string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.levels, node)
	if change := m.pending[node]; change.generation > 0 {
		change.generation++
		m.pending[node] = change
	}
}

func (m *logLevelManager) reset(delay time.Duration) {
	if delay == 0 {
		delay = defaultLogLevelApplyDelay
	}
	m.mu.Lock()
	m.applyDelay = delay
	clear(m.levels)
	clear(m.pending)
	m.mu.Unlock()
}

func (s *Server) resetLogLevels() {
	s.mu.Lock()
	delay := s.opts.LogLevelApplyDelay
	s.mu.Unlock()
	s.logLevels.reset(delay)
}

func (s *Server) serverSettingsNodes(nodes []string) ([]string, []string) {
	if len(nodes) == 0 {
		s.mu.Lock()
		nodes = []string{s.currentNodeLocked()}
		s.mu.Unlock()
	}
	var known []string
	var failed []string
	for _, node := range nodes {
		unit, exists := s.serverUnit(node)
		if !exists || s.nodeUnavailable(node) || s.nodeState(unit) != domainpb.NodeStateEnum_STARTED {
			failed = append(failed, node)
		} else {
			known = append(known, node)
		}
	}
	return known, failed
}

// NGP: ../ngp.axxon/BL/NativeBL/ServerSettings.cpp:93-115 — неизвестный узел в failed_nodes,
// ошибка всего RPC не создаётся.
func (s *Server) GetLogLevel(_ context.Context, req *configpb.GetLogLevelRequest) (*configpb.GetLogLevelResponse, error) {
	nodes, failed := s.serverSettingsNodes(req.GetNodes())
	resp := &configpb.GetLogLevelResponse{NodeLogLevel: map[string]configpb.LogLevel{}, FailedNodes: failed}
	for _, node := range nodes {
		resp.NodeLogLevel[node] = s.logLevels.level(node)
	}
	return resp, nil
}

// NGP: ../ngp.axxon/BL/NativeBL/ServerSettings.cpp:117-140.
func (s *Server) SetLogLevel(_ context.Context, req *configpb.SetLogLevelRequest) (*configpb.SetLogLevelResponse, error) {
	nodes, failed := s.serverSettingsNodes(req.GetNodes())
	for _, node := range nodes {
		s.logLevels.set(node, req.GetLogLevel())
	}
	return &configpb.SetLogLevelResponse{FailedNodes: failed}, nil
}

func (s *Server) DropLogs(_ context.Context, req *configpb.DropLogsRequest) (*configpb.DropLogsResponse, error) {
	_, failed := s.serverSettingsNodes(req.GetNodes())
	return &configpb.DropLogsResponse{FailedNodes: failed}, nil
}

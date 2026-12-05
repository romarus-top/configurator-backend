package fakengp

import (
	"context"
	"sort"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	discoverypb "configurator-backend/gen/ngp/axxonsoft/bl/discovery"
)

const (
	defaultDiscoveryLimit        = 30 * time.Second
	defaultDiscoveryReaderLinger = 5 * time.Second
	defaultDiscoveryWatchdog     = 3 * time.Second
	defaultDiscoveryToolDuration = time.Second
	discoveryIdlePacket          = 5 * time.Second
)

type discoveryRunState uint8

const (
	discoveryNeverRan discoveryRunState = iota
	discoveryRunning
	discoveryCompleted
	discoveryInterrupted
)

type discoverySettings struct {
	limit        time.Duration
	readerLinger time.Duration
	watchdog     time.Duration
	toolDuration time.Duration
	otherReaders map[string]bool
}

type discoveryTool struct {
	devices []*discoverypb.DeviceDescription
}

type discoveryNodeState struct {
	state      discoveryRunState
	generation uint64
	started    time.Time
	finishedAt int64
	promille   int32
	devices    []*discoverypb.DeviceDescription
	tools      []discoveryTool
	toolsDone  int
	readers    int
	changed    chan struct{}
	watchdog   *time.Timer
	limitTimer *time.Timer
	toolTimers []*time.Timer
}

type discoveryManager struct {
	mu       sync.Mutex
	settings discoverySettings
	nodes    map[string]*discoveryNodeState
	// afterSnapshot — крючок тестов гонки (hooks_internal_test.go); в работе nil.
	afterSnapshot func(node string)
}

func newDiscoveryManager(opts Options) *discoveryManager {
	return &discoveryManager{settings: discoverySettingsFromOptions(opts), nodes: map[string]*discoveryNodeState{}}
}

func discoverySettingsFromOptions(opts Options) discoverySettings {
	settings := discoverySettings{
		limit: opts.DiscoveryLimit, readerLinger: opts.DiscoveryReaderLinger,
		watchdog: opts.DiscoveryWatchdog, toolDuration: opts.DiscoveryToolDuration,
		otherReaders: map[string]bool{},
	}
	if settings.limit == 0 {
		settings.limit = defaultDiscoveryLimit
	}
	if settings.readerLinger == 0 {
		settings.readerLinger = defaultDiscoveryReaderLinger
	}
	if settings.watchdog == 0 {
		settings.watchdog = defaultDiscoveryWatchdog
	}
	if settings.toolDuration == 0 {
		settings.toolDuration = defaultDiscoveryToolDuration
	}
	return settings
}

func (m *discoveryManager) nodeLocked(node string) *discoveryNodeState {
	state := m.nodes[node]
	if state == nil {
		state = &discoveryNodeState{state: discoveryNeverRan, changed: make(chan struct{})}
		m.nodes[node] = state
	}
	return state
}

func (m *discoveryManager) signalLocked(state *discoveryNodeState) {
	close(state.changed)
	state.changed = make(chan struct{})
}

func (m *discoveryManager) stopTimersLocked(state *discoveryNodeState) {
	if state.watchdog != nil {
		state.watchdog.Stop()
	}
	if state.limitTimer != nil {
		state.limitTimer.Stop()
	}
	for _, timer := range state.toolTimers {
		timer.Stop()
	}
	state.watchdog, state.limitTimer, state.toolTimers = nil, nil, nil
}

// NGP: ../ngp.axxon/mmss/DeviceIpint_3/CDiscovery.cpp:671-700 — повторный запуск при RUNNING
// разделяет текущий поиск, а новый запуск после конечного состояния очищает кэш и promille.
func (s *Server) startDiscovery(node string, tools []discoveryTool) {
	m := s.discovery
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.nodeLocked(node)
	if state.state == discoveryRunning {
		return
	}
	m.stopTimersLocked(state)
	state.generation++
	generation := state.generation
	state.state = discoveryRunning
	state.started = time.Now()
	state.finishedAt = 0
	state.promille = 0
	state.devices = nil
	state.tools = tools
	state.toolsDone = 0
	m.signalLocked(state)
	state.toolTimers = make([]*time.Timer, len(tools))
	for i := range tools {
		toolIndex := i
		delay := m.settings.toolDuration * time.Duration(i+1)
		state.toolTimers[i] = time.AfterFunc(delay, func() {
			m.finishTool(node, generation, toolIndex)
		})
	}
	// NGP: ../ngp.axxon/mmss/DeviceIpint_3/CDiscovery.cpp:807-827 — предел останавливает поисковые инструменты;
	// их обычное завершение без m_stopping даёт COMPLETED (:582-604).
	state.limitTimer = time.AfterFunc(m.settings.limit, func() { m.finishLimit(node, generation) })
	m.armWatchdogLocked(node, state, m.settings.watchdog)
}

func (m *discoveryManager) finishTool(node string, generation uint64, toolIndex int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.nodeLocked(node)
	if state.generation != generation || state.state != discoveryRunning || toolIndex < state.toolsDone || toolIndex >= len(state.tools) {
		return
	}
	// Инструменты подделки кончаются в порядке запуска, по одному на вендора находок узла.
	for state.toolsDone <= toolIndex {
		state.devices = append(state.devices, state.tools[state.toolsDone].devices...)
		state.toolsDone++
	}
	// NGP: ../ngp.axxon/mmss/DeviceIpint_3/CDiscovery.cpp:402-406 — promille = 1000*завершено/всего.
	state.promille = int32(1000 * state.toolsDone / len(state.tools))
	if state.toolsDone == len(state.tools) {
		state.state = discoveryCompleted
		state.finishedAt = time.Now().UnixMilli()
		m.stopTimersLocked(state)
	}
	m.signalLocked(state)
}

func (m *discoveryManager) finishLimit(node string, generation uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.nodeLocked(node)
	if state.generation != generation || state.state != discoveryRunning {
		return
	}
	// Предел останавливает оставшиеся инструменты, но не создаёт их находки задним числом.
	state.toolsDone = len(state.tools)
	if len(state.tools) > 0 {
		state.promille = 1000
	}
	state.state = discoveryCompleted
	state.finishedAt = time.Now().UnixMilli()
	m.stopTimersLocked(state)
	m.signalLocked(state)
}

// NGP: ../ngp.axxon/mmss/DeviceIpint_3/CDiscovery.cpp:768-787 — отсутствие опросов
// вызывает StopDiscovery; :582-604 — остановка даёт INTERRUPTED и сохраняет уже найденное.
func (m *discoveryManager) armWatchdogLocked(node string, state *discoveryNodeState, delay time.Duration) {
	if state.watchdog != nil {
		state.watchdog.Stop()
	}
	generation := state.generation
	state.watchdog = time.AfterFunc(delay, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		current := m.nodeLocked(node)
		if current.generation != generation || current.state != discoveryRunning {
			return
		}
		if m.settings.otherReaders[node] {
			m.armWatchdogLocked(node, current, m.settings.watchdog)
			return
		}
		current.state = discoveryInterrupted
		current.finishedAt = time.Now().UnixMilli()
		m.stopTimersLocked(current)
		m.signalLocked(current)
	})
}

func (m *discoveryManager) open(node string) {
	m.mu.Lock()
	m.nodeLocked(node).readers++
	m.mu.Unlock()
}

func (m *discoveryManager) close(node string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.nodeLocked(node)
	if state.readers > 0 {
		state.readers--
	}
	if state.state == discoveryRunning {
		// Стенд: docs/dev-notes/работа/stand_p31_disc_ngplog.out.txt:22 — после отмены прямой поток
		// продолжает опросы ещё ~5 с; затем отдельно истекает сторож 3 с (стенд-3.1-пробы.md:58-64).
		m.armWatchdogLocked(node, state, m.settings.readerLinger+m.settings.watchdog)
	}
}

func (m *discoveryManager) snapshot(node string, touch bool) *discoverypb.GetDiscoveryProgressResponse {
	packet, _, _ := m.streamSnapshot(node, touch)
	return packet
}

// streamSnapshot отдаёт снимок вместе с внутренним состоянием и каналом изменений, взятыми под той же
// блокировкой. NGP решает о конце потока по отправленному снимку (DiscoveryService.cpp:304-326),
// поэтому последний пакет потока — всегда COMPLETED или INTERRUPTED (П0-2 приёмки 3.1).
func (m *discoveryManager) streamSnapshot(node string, touch bool) (*discoverypb.GetDiscoveryProgressResponse, discoveryRunState, chan struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.nodeLocked(node)
	if touch && state.state == discoveryRunning {
		// NGP: ../ngp.axxon/mmss/DeviceIpint_3/CDiscovery.cpp:705-719 — каждый опрос перезапускает сторож.
		m.armWatchdogLocked(node, state, m.settings.watchdog)
	}
	externalState := discoverypb.EProgressState_PROGRESS_STATE_INTERRUPTED
	switch state.state {
	case discoveryRunning:
		externalState = discoverypb.EProgressState_PROGRESS_STATE_RUNNING
	case discoveryCompleted:
		externalState = discoverypb.EProgressState_PROGRESS_STATE_COMPLETED
	case discoveryNeverRan:
		// NGP: ../ngp.axxon/BL/NativeBL/DiscoveryService.cpp:31-41 — EP_NEVER_RAN наружу INTERRUPTED.
		externalState = discoverypb.EProgressState_PROGRESS_STATE_INTERRUPTED
	}
	return &discoverypb.GetDiscoveryProgressResponse{
		State: externalState, Promille: state.promille, FinishedTime: state.finishedAt,
		DeviceDescription: append([]*discoverypb.DeviceDescription(nil), state.devices...),
	}, state.state, state.changed
}

func discoveryTerminal(state discoveryRunState) bool {
	return state == discoveryCompleted || state == discoveryInterrupted
}

func (m *discoveryManager) reset(node string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if node != "" {
		state := m.nodeLocked(node)
		m.stopTimersLocked(state)
		state.generation++
		state.state = discoveryNeverRan
		state.promille = 0
		state.finishedAt = 0
		state.devices = nil
		state.tools = nil
		state.toolsDone = 0
		m.signalLocked(state)
		return
	}
	for name, state := range m.nodes {
		m.stopTimersLocked(state)
		state.generation++
		state.state = discoveryNeverRan
		state.promille = 0
		state.finishedAt = 0
		state.devices = nil
		state.tools = nil
		state.toolsDone = 0
		m.signalLocked(state)
		delete(m.nodes, name)
	}
}

func (s *Server) discoveryNodeName(node string) string {
	if node != "" {
		return node
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.currentNodeLocked()
}

// NGP: ../ngp.axxon/BL/NativeBL/DiscoveryService.cpp:252-264 — вызов относится к указанному узлу.
func (s *Server) DiscoverNode(ctx context.Context, req *discoverypb.DiscoveryRequest) (*emptypb.Empty, error) {
	node := s.discoveryNodeName(req.GetNode())
	if s.nodeUnavailable(node) || !s.knownDiscoveryNode(node) {
		return nil, status.Error(codes.Unavailable, "Node hasn't been started or crashed")
	}
	if err := s.discoverNode(ctx, node); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// NGP: ../ngp.axxon/BL/NativeBL/DiscoveryService.cpp:266-331 — снимок и находки общие на узел;
// поток заканчивается только у настоящих COMPLETED/INTERRUPTED, но не у внутреннего NEVER_RAN.
func (s *Server) GetNodeDiscoveryProgress(req *discoverypb.DiscoveryRequest, stream discoverypb.DiscoveryService_GetNodeDiscoveryProgressServer) error {
	node := s.discoveryNodeName(req.GetNode())
	if s.nodeUnavailable(node) || !s.knownDiscoveryNode(node) {
		return status.Error(codes.Unavailable, "Node hasn't been started or crashed")
	}
	if forwarded, _, err := s.forwardDiscovery(stream.Context(), discoveryInternalRequest{Op: "probe", Node: node}); forwarded {
		if err != nil {
			return err
		}
		return s.replicaDiscoveryProgress(node, stream)
	}
	s.discovery.open(node)
	closed := false
	closeReader := func() {
		if !closed {
			s.discovery.close(node)
			closed = true
		}
	}
	defer closeReader()
	for {
		packet, internalState, changed := s.discovery.streamSnapshot(node, true)
		s.discovery.afterSnapshotHook(node)
		if err := stream.Send(packet); err != nil {
			return err
		}
		if discoveryTerminal(internalState) {
			return nil
		}
		wait := discoveryIdlePacket
		if internalState == discoveryRunning {
			// NGP опрашивает состояние при RUNNING раз в секунду (DiscoveryService.cpp:291-331).
			// При сокращённом тестовом стороже подделка сокращает и опрос, чтобы сохранить отношение величин.
			wait = time.Second
			s.discovery.mu.Lock()
			if watchdog := s.discovery.settings.watchdog; watchdog > 0 && watchdog/2 < wait {
				wait = watchdog / 2
			}
			s.discovery.mu.Unlock()
		}
		select {
		case <-changed:
		case <-time.After(wait):
		case <-stream.Context().Done():
			return stream.Context().Err()
		}
	}
}

func (m *discoveryManager) afterSnapshotHook(node string) {
	m.mu.Lock()
	hook := m.afterSnapshot
	m.mu.Unlock()
	if hook != nil {
		hook(node)
	}
}

func (s *Server) knownDiscoveryNode(node string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store == nil {
		for _, known := range s.opts.Nodes {
			if node == known {
				return true
			}
		}
		return false
	}
	for _, unit := range s.store.Units {
		if unit.Kind == "server" && unit.UID == node && unit.Props["allocated"] == true {
			return true
		}
	}
	return false
}

// discoveryTools группирует находки по вендору: DeviceManager запускает поисковый инструмент
// каждого драйвера (../ngp.axxon/ITV/DeviceManager/DeviceManager.cpp:365-425), а подделка сопоставляет
// вендора с драйвером. UNVERIFIED: порядок завершения и длительность инструментов — управление тестом, П-С-91.
func (s *Server) discoveryTools(node string) []discoveryTool {
	devices := s.discoveryNetwork(node)
	byVendor := map[string][]*discoverypb.DeviceDescription{}
	var vendors []string
	for _, device := range devices {
		vendor := device.GetVendor()
		if _, exists := byVendor[vendor]; !exists {
			vendors = append(vendors, vendor)
		}
		byVendor[vendor] = append(byVendor[vendor], device)
	}
	tools := make([]discoveryTool, 0, len(vendors))
	for _, vendor := range vendors {
		tools = append(tools, discoveryTool{devices: byVendor[vendor]})
	}
	if len(tools) == 0 {
		// Инструменты драйверов работают и на пустой сети: узел без находок кончает поиск COMPLETED
		// через один инструмент, а не висит RUNNING до предела (сценарий A11, поиск по всем узлам).
		tools = append(tools, discoveryTool{})
	}
	return tools
}

func (s *Server) discoveryNetwork(node string) []*discoverypb.DeviceDescription {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store == nil {
		return nil
	}
	_, domainUID := s.domainNames(s.store)
	domainUID = trimDomainPrefix(domainUID)
	var result []*discoverypb.DeviceDescription
	for _, found := range s.store.Network {
		if len(found.DomainIDs) > 0 && !containsString(found.DomainIDs, domainUID) {
			continue
		}
		if len(found.ServerIDs) > 0 && !containsString(found.ServerIDs, node) {
			continue
		}
		categories := []discoverypb.EDeviceCategory{}
		if found.Support != "bad" {
			// NGP: ../ngp.axxon/BL/NativeBL/DeviceCategoryHelper.cpp:48-60 — IP_DEVICE сопровождает
			// ACFA_DEVICE и TEXT_EVENT_DEVICE; :117-121 DiscoveryService — UNSUPPORTED без категорий.
			categories = append(categories, discoverypb.EDeviceCategory_IP_DEVICE)
			switch found.Category {
			case "acfa":
				categories = append(categories, discoverypb.EDeviceCategory_ACFA_DEVICE)
			case "textEvent":
				categories = append(categories, discoverypb.EDeviceCategory_TEXT_EVENT_DEVICE)
			}
		}
		result = append(result, &discoverypb.DeviceDescription{
			IpAddress: found.IP, IpPort: found.Port, MacAddress: found.MAC,
			Vendor: found.Vendor, Model: found.Model, FirmwareVersion: found.Firmware,
			Driver: found.Driver, SupportMode: found.supportMode(), Categories: categories,
		})
	}
	return result
}

// NGP: ../ngp.axxon/BL/NativeBL/DiscoveryService.cpp:111-138 — поддержка находки
// FULL_SUPPORT/PARTIAL_SUPPORT/UNSUPPORTED; набор consolem задаёт её как ok/manual/bad.
func (d NetworkDevice) supportMode() discoverypb.ESupportMode {
	switch d.Support {
	case "ok":
		return discoverypb.ESupportMode_FULL_SUPPORT
	case "manual":
		return discoverypb.ESupportMode_PARTIAL_SUPPORT
	default:
		return discoverypb.ESupportMode_UNSUPPORTED
	}
}

func trimDomainPrefix(uid string) string {
	if len(uid) > 8 && uid[:8] == "domains/" {
		return uid[8:]
	}
	return uid
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func (s *Server) resetDiscovery() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _, _ = s.forwardDiscovery(ctx, discoveryInternalRequest{Op: "reset"})
	s.mu.Lock()
	opts := s.opts
	s.mu.Unlock()
	s.discovery.mu.Lock()
	s.discovery.settings = discoverySettingsFromOptions(opts)
	s.discovery.mu.Unlock()
	s.discovery.reset("")
}

func (s *Server) resetDiscoveryNode(node string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _, _ = s.forwardDiscovery(ctx, discoveryInternalRequest{Op: "reset", Node: node})
	s.discovery.reset(node)
}

func (s *Server) discoveryControlState() map[string]discoveryControlNodeState {
	s.mu.Lock()
	var nodes []string
	if s.store != nil {
		for _, unit := range s.store.Units {
			if unit.Kind == "server" && unit.Props["allocated"] == true {
				nodes = append(nodes, unit.UID)
			}
		}
	} else {
		nodes = append(nodes, s.opts.Nodes...)
	}
	s.mu.Unlock()
	sort.Strings(nodes)
	s.discovery.mu.Lock()
	extra := make([]string, 0, len(s.discovery.nodes))
	for node := range s.discovery.nodes {
		extra = append(extra, node)
	}
	s.discovery.mu.Unlock()
	result := make(map[string]discoveryControlNodeState, len(nodes)+len(extra))
	for _, node := range append(nodes, extra...) {
		result[node] = s.discoveryControlNode(node)
	}
	return result
}

type discoveryControlNodeState struct {
	State    string `json:"state"`
	Promille int32  `json:"promille"`
	Devices  int    `json:"devices"`
	Readers  int    `json:"readers"`
}

func (s *Server) discoveryControlNode(node string) discoveryControlNodeState {
	packet := s.discovery.snapshot(node, false)
	s.discovery.mu.Lock()
	readers := s.discovery.nodeLocked(node).readers
	s.discovery.mu.Unlock()
	return discoveryControlNodeState{
		State: packet.GetState().String()[len("PROGRESS_STATE_"):], Promille: packet.GetPromille(),
		Devices: len(packet.GetDeviceDescription()), Readers: readers,
	}
}

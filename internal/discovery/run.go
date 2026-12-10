package discovery

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"configurator-backend/internal/ngp"
)

var errResumeReaders = errors.New("discovery: поиск продолжается, читатели открываются заново")

type ownerState struct {
	doc        document
	seen       map[string]bool
	modelTypes map[string]string
	takeover   bool
	readyOnce  sync.Once
}

type nodePacket struct {
	node     string
	progress ngp.Progress
	closed   bool
}

func (s *Service) runOwner(ctx context.Context, domain Domain, doc document, takeover bool, ready chan struct{}) error {
	state := &ownerState{doc: doc, seen: map[string]bool{}, modelTypes: map[string]string{}, takeover: takeover}
	for _, candidate := range doc.Candidates {
		state.seen[candidate.ID] = true
	}
	discover := !takeover
	for {
		err := s.readStreams(ctx, domain, state, discover, ready)
		if errors.Is(err, errResumeReaders) {
			s.opts.Log.Info("ход поиска: читатели открываются заново", "domain", domain.UID, "gen", state.gen())
			discover = false
			continue
		}
		return err
	}
}

func (s *Service) readStreams(ctx context.Context, domain Domain, state *ownerState, discover bool, ready chan struct{}) error {
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var readers sync.WaitGroup
	packets := make(chan nodePacket, len(state.doc.Nodes)*2+1)
	markReady := func() { state.readyOnce.Do(func() { close(ready) }) }
	defer markReady()
	if len(state.doc.Nodes) == 0 {
		return s.finishOwner(ctx, domain, state, "done")
	}
	remainingFirst := len(state.doc.Nodes)
	firstSeen := make(map[string]bool, len(state.doc.Nodes))
	for _, node := range state.doc.Nodes {
		readers.Add(1)
		go func(node string) {
			defer readers.Done()
			s.readNode(streamCtx, node, discover, packets)
		}(node.Node)
	}
	ticker := time.NewTicker(s.opts.ControlInterval)
	defer ticker.Stop()
	dirty := false
	lastWrite := time.Time{}
	for {
		select {
		case <-ctx.Done():
			readers.Wait()
			s.opts.Log.Info("ход поиска: чтение остановлено отменой", "domain", domain.UID, "gen", state.gen(), "candidates", len(state.doc.Candidates))
			return nil
		case packet := <-packets:
			readyNow := false
			if remainingFirst > 0 && !firstSeen[packet.node] {
				firstSeen[packet.node] = true
				remainingFirst--
				readyNow = remainingFirst == 0
			}
			if packet.closed {
				if nodeFinished(state.doc, packet.node) || streamCtx.Err() != nil {
					if readyNow {
						markReady()
					}
					continue
				}
				// Поток кончился без COMPLETED/INTERRUPTED: узел — с ошибкой и в итог не попадает (ADR-029).
				// Если это был последний читаемый узел, документ закрывается сейчас, а не по SearchTimeout (П0-2).
				s.setNodeError(state, packet.node, "closed")
				dirty = true
				if allNodesFinished(state.doc.Nodes) {
					cancel()
					readers.Wait()
					return s.finishOwner(ctx, domain, state, "done")
				}
				if readyNow {
					markReady()
				}
				continue
			}
			changed := s.applyPacket(ctx, state, packet.node, packet.progress)
			dirty = dirty || changed
			if state.doc.State == "searching" && packet.progress.State == "INTERRUPTED" && state.tookOver() {
				cancel()
				readers.Wait()
				return s.finishOwner(ctx, domain, state, "stopped")
			}
			if allNodesFinished(state.doc.Nodes) {
				cancel()
				readers.Wait()
				return s.finishOwner(ctx, domain, state, "done")
			}
			if dirty && (lastWrite.IsZero() || s.now().Sub(lastWrite) >= s.opts.WriteInterval) {
				if err := s.saveOwned(ctx, domain, state, ""); err != nil {
					return err
				}
				lastWrite = s.now()
				dirty = false
			}
			if readyNow {
				markReady()
			}
		case now := <-ticker.C:
			current, found, err := s.readRecord(ctx, domain)
			if err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
			if !found || !sameOwner(current, state.doc, s.opts.Instance) {
				cancel()
				readers.Wait()
				s.opts.Log.Info("ход поиска: аренда потеряна", "domain", domain.UID, "gen", state.gen(), "found", found, "lease", leaseString(current.Lease))
				return errLeaseLost
			}
			if current.StopRequested != nil {
				cancel()
				readers.Wait()
				return s.confirmStop(ctx, domain, state, *current.StopRequested)
			}
			timedOut := false
			for i := range state.doc.Nodes {
				node := &state.doc.Nodes[i]
				if nodeFinished(state.doc, node.Node) || state.doc.StartedAt == nil {
					continue
				}
				if now.Sub(*state.doc.StartedAt) >= s.opts.SearchTimeout {
					node.State = "ERROR"
					node.Error = "timeout"
					timedOut = true
				}
			}
			if timedOut {
				dirty = true
				if allNodesFinished(state.doc.Nodes) {
					cancel()
					readers.Wait()
					return s.finishOwner(ctx, domain, state, "done")
				}
			}
			renew := current.Lease != nil && !now.Before(current.Lease.Until.Add(-s.opts.RenewInterval))
			if dirty || renew {
				if err := s.saveOwned(ctx, domain, state, ""); err != nil {
					return err
				}
				lastWrite = now
				dirty = false
			}
		}
	}
}

func (s *Service) readNode(ctx context.Context, node string, discover bool, output chan<- nodePacket) {
	if discover {
		// Ошибка DiscoverNode ещё не итог: первый пакет RUNNING подтверждает запуск (ADR-029).
		if err := s.ngp.DiscoverNode(ctx, node); err != nil {
			s.opts.Log.Info("ход поиска: DiscoverNode с ошибкой", "node", node, "error", err)
		}
	}
	progress, err := s.ngp.DiscoveryProgress(ctx, node)
	if err != nil {
		s.opts.Log.Info("ход поиска: поток узла не открыт", "node", node, "error", err)
		output <- nodePacket{node: node, progress: ngp.Progress{Err: err}}
		return
	}
	s.opts.Log.Info("ход поиска: чтение узла начато", "node", node, "discover", discover)
	packets, last := 0, ngp.Progress{}
	defer func() {
		s.opts.Log.Info("ход поиска: чтение узла закончено", "node", node, "packets", packets,
			"lastState", last.State, "lastPromille", last.Promille, "lastDevices", len(last.Devices), "lastErr", last.Err, "canceled", ctx.Err() != nil)
	}()
	for packet := range progress {
		packets++
		last = packet
		select {
		case output <- nodePacket{node: node, progress: packet}:
		case <-ctx.Done():
			return
		}
	}
	select {
	case output <- nodePacket{node: node, closed: true}:
	case <-ctx.Done():
	}
}

func (state *ownerState) tookOver() bool { return state.takeover }

func (state *ownerState) gen() int64 {
	if state.doc.Lease == nil {
		return 0
	}
	return state.doc.Lease.Gen
}

func leaseString(lease *leaseRecord) string {
	if lease == nil {
		return ""
	}
	return fmt.Sprintf("%s/%d до %s", lease.Instance, lease.Gen, lease.Until.Format(time.RFC3339Nano))
}

func (s *Service) applyPacket(ctx context.Context, state *ownerState, node string, packet ngp.Progress) bool {
	changed := false
	for i := range state.doc.Nodes {
		current := &state.doc.Nodes[i]
		if current.Node != node {
			continue
		}
		if packet.Err != nil {
			if current.Error == "" {
				current.Error = "unavailable"
				current.State = "ERROR"
				changed = true
			}
			break
		}
		if packet.State != "" && (current.State != packet.State || current.Promille != packet.Promille) {
			current.State = packet.State
			current.Promille = packet.Promille
			changed = true
		}
		break
	}
	for _, device := range packet.Devices {
		candidate, ok := s.makeCandidate(ctx, state, node, device)
		if !ok || state.seen[candidate.ID] {
			continue
		}
		state.seen[candidate.ID] = true
		state.doc.Candidates = append(state.doc.Candidates, candidateRecord{Candidate: candidate, Node: node})
		changed = true
	}
	state.doc.Progress = documentProgress(state.doc.Nodes)
	return changed
}

func (s *Service) makeCandidate(ctx context.Context, state *ownerState, node string, device ngp.DeviceDescription) (Candidate, bool) {
	category := candidateCategory(device.Categories)
	if category != state.doc.Category {
		return Candidate{}, false
	}
	name := strings.TrimSpace(device.Vendor + " " + device.Model)
	if name == "" {
		name = device.IPAddress
	}
	typ := "camera"
	switch category {
	case "acfa":
		typ = "acfa"
	case "textEvent":
		typ = "eventsrc"
	default:
		key := device.Vendor + "\x00" + device.Model
		if cached := state.modelTypes[key]; cached != "" {
			typ = cached
			break
		}
		channels, err := s.ngp.DeviceModel(ctx, device.Vendor, device.Model)
		if err != nil {
			s.opts.Log.Warn("модель найденного устройства не прочитана", "error", err)
		} else if channels > 1 {
			typ = "ipsrv"
		}
		state.modelTypes[key] = typ
	}
	serverID := ""
	for _, current := range state.doc.Nodes {
		if current.Node == node {
			serverID = current.ServerID
			break
		}
	}
	return Candidate{
		ID:   CandidateID(node, device.MACAddress, device.IPAddress, int(device.IPPort)),
		Type: typ, Name: name, IP: device.IPAddress, Port: int(device.IPPort), MAC: device.MACAddress,
		Vendor: device.Vendor, Model: device.Model, Support: candidateSupport(device.SupportMode),
		Category: category, ServerID: serverID, Node: node,
	}, true
}

func candidateCategory(categories []string) string {
	if slices.Contains(categories, "ACFA_DEVICE") {
		return "acfa"
	}
	if slices.Contains(categories, "TEXT_EVENT_DEVICE") {
		return "textEvent"
	}
	return "ip"
}

func candidateSupport(mode string) string {
	switch mode {
	case "FULL_SUPPORT":
		return "ok"
	case "PARTIAL_SUPPORT":
		return "manual"
	default:
		return "bad"
	}
}

func documentProgress(nodes []nodeRecord) int {
	total := 0
	count := 0
	for _, node := range nodes {
		if node.Error != "" {
			continue
		}
		count++
		if node.State == "COMPLETED" || node.State == "INTERRUPTED" {
			total += 100
			continue
		}
		percent := int(node.Promille) / 10
		total += max(0, min(100, percent))
	}
	if count == 0 {
		return 0
	}
	return total / count
}

func allNodesFinished(nodes []nodeRecord) bool {
	for _, node := range nodes {
		if node.Error == "" && node.State != "COMPLETED" && node.State != "INTERRUPTED" && node.State != "ERROR" {
			return false
		}
	}
	return true
}

func nodeFinished(doc document, name string) bool {
	for _, node := range doc.Nodes {
		if node.Node == name {
			return node.Error != "" || node.State == "COMPLETED" || node.State == "INTERRUPTED" || node.State == "ERROR"
		}
	}
	return true
}

func (s *Service) setNodeError(state *ownerState, name, reason string) {
	for i := range state.doc.Nodes {
		if state.doc.Nodes[i].Node == name {
			state.doc.Nodes[i].State = "ERROR"
			state.doc.Nodes[i].Error = reason
			state.doc.Progress = documentProgress(state.doc.Nodes)
			return
		}
	}
}

func sameOwner(current, local document, instance string) bool {
	return current.Lease != nil && local.Lease != nil && current.Lease.Instance == instance &&
		local.Lease.Instance == instance && current.Lease.Gen == local.Lease.Gen
}

func (s *Service) saveOwned(ctx context.Context, domain Domain, state *ownerState, final string) error {
	updated, err := s.updateRecord(ctx, domain, func(current *document, found bool) error {
		if !found || !sameOwner(*current, state.doc, s.opts.Instance) {
			return errLeaseLost
		}
		current.Nodes = append([]nodeRecord(nil), state.doc.Nodes...)
		current.Candidates = append([]candidateRecord(nil), state.doc.Candidates...)
		current.Progress = state.doc.Progress
		if final != "" {
			now := s.now().UTC()
			current.State = final
			if final == "done" {
				current.Progress = 100
			}
			current.FinishedAt = &now
			current.Lease = nil
			current.StopRequested = nil
		} else {
			current.State = "searching"
			current.Lease = &leaseRecord{Instance: s.opts.Instance, Gen: state.doc.Lease.Gen, Until: s.now().Add(s.opts.Lease)}
		}
		return nil
	})
	if err != nil {
		s.opts.Log.Info("ход поиска: запись не удалась", "domain", domain.UID, "gen", state.gen(), "final", final, "error", err, "canceled", ctx.Err() != nil)
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	if final != "" {
		s.opts.Log.Info("ход поиска: итог записан", "domain", domain.UID, "gen", state.gen(), "state", final, "candidates", len(updated.Candidates))
	}
	state.doc = updated
	s.publishDocument(domain, updated, false)
	return nil
}

func (s *Service) finishOwner(ctx context.Context, domain Domain, state *ownerState, final string) error {
	if final == "done" {
		state.doc.Progress = 100
	}
	return s.saveOwned(ctx, domain, state, final)
}

func (s *Service) confirmStop(ctx context.Context, domain Domain, state *ownerState, request stopRecord) error {
	deadline := request.At.Add(s.opts.StopTimeout)
	controlBudget := min(100*time.Millisecond, s.opts.StopTimeout/10)
	waitBeforeFinalRead := deadline.Add(-controlBudget)
	if err := s.holdLeaseForStop(ctx, domain, state, deadline); err != nil {
		return err
	}
	for {
		running := false
		for _, node := range state.doc.Nodes {
			if nodeFinished(state.doc, node.Node) {
				continue
			}
			remaining := time.Until(deadline)
			if remaining <= 0 {
				running = true
				break
			}
			packet := s.readControlPacket(ctx, node.Node, remaining)
			if packet.Err != nil {
				running = true
				continue
			}
			s.applyPacket(ctx, state, node.Node, packet)
			if packet.State == "RUNNING" {
				running = true
			}
		}
		if !running {
			return s.finishOwner(ctx, domain, state, "stopped")
		}
		if !time.Now().Before(deadline) {
			_, err := s.updateRecord(ctx, domain, func(current *document, found bool) error {
				if !found || !sameOwner(*current, state.doc, s.opts.Instance) {
					return errLeaseLost
				}
				if current.StopRequested == nil || !current.StopRequested.At.Equal(request.At) {
					return errResumeReaders
				}
				current.StopRequested = nil
				current.Lease = &leaseRecord{Instance: s.opts.Instance, Gen: state.doc.Lease.Gen, Until: s.now().Add(s.opts.Lease)}
				return nil
			})
			if errors.Is(err, errResumeReaders) {
				latest, found, readErr := s.readRecord(ctx, domain)
				if readErr != nil {
					return readErr
				}
				if found && latest.StopRequested != nil && !latest.StopRequested.At.Equal(request.At) {
					return s.confirmStop(ctx, domain, state, *latest.StopRequested)
				}
			}
			if err != nil {
				return err
			}
			return errResumeReaders
		}
		// Контрольный поток сам продлевает сторож NGP. После RUNNING не читаем его постоянно:
		// следующая проверка — в конце срока, с небольшим запасом на получение первого пакета.
		pause := time.Until(waitBeforeFinalRead)
		if pause < 0 {
			pause = 0
		}
		if err := sleepContext(ctx, pause); err != nil {
			return nil
		}
	}
}

// holdLeaseForStop продлевает аренду владельца до конца ожидания остановки с запасом в срок аренды.
// Пока владелец ждёт INTERRUPTED, ход он не читает и аренду в цикле чтения не продлевает; без этого
// аренда истекала раньше StopTimeout, второй экземпляр перехватывал её и снова читал ход — сторож NGP
// не гасил поиск, и DELETE отвечал 409 otherClient (ПК-3, стенд 2026-12-11).
func (s *Service) holdLeaseForStop(ctx context.Context, domain Domain, state *ownerState, deadline time.Time) error {
	until := deadline.Add(s.opts.Lease)
	_, err := s.updateRecord(ctx, domain, func(current *document, found bool) error {
		if !found || !sameOwner(*current, state.doc, s.opts.Instance) {
			return errLeaseLost
		}
		if current.Lease.Until.Before(until) {
			current.Lease.Until = until
		}
		return nil
	})
	return err
}

func (s *Service) readControlPacket(ctx context.Context, node string, remaining time.Duration) ngp.Progress {
	callCtx, cancel := context.WithTimeout(ctx, remaining)
	defer cancel()
	progress, err := s.ngp.DiscoveryProgress(callCtx, node)
	if err != nil {
		return ngp.Progress{Err: err}
	}
	select {
	case packet, ok := <-progress:
		if !ok {
			return ngp.Progress{Err: errRunStopped}
		}
		return packet
	case <-callCtx.Done():
		return ngp.Progress{Err: callCtx.Err()}
	}
}

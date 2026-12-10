package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/sse"
)

// Start атомарно заменяет прошлый итог и назначает этому экземпляру аренду хода.
func (s *Service) Start(ctx context.Context, user string, domain Domain, req StartRequest) (Doc, error) {
	category := req.Category
	if category == "" {
		category = "ip"
	}
	if !slices.Contains([]string{"ip", "acfa", "textEvent"}, category) {
		p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "category — ip, acfa или textEvent")
		p.Field = "/category"
		return Doc{}, p
	}
	nodes, err := s.ngp.EnumerateNodes(ctx)
	if err != nil {
		return Doc{}, err
	}
	scope, err := discoveryScope(domain, req.ServerID, nodes)
	if err != nil {
		return Doc{}, err
	}
	now := s.now().UTC()
	var started document
	doc, err := s.updateRecord(ctx, domain, func(previous *document, found bool) error {
		if found && previous.State == "searching" {
			return problem.New(http.StatusConflict, problem.CodeBusy, "Поиск в сети домена уже идёт")
		}
		gen := int64(1)
		if previous.Lease != nil {
			gen = previous.Lease.Gen + 1
		}
		revision := previous.Revision
		started = document{
			V: 1, DomainID: domain.UID, DomainNGP: domain.NGPUID, State: "searching", Progress: 0,
			ServerID: cloneString(req.ServerID), Category: category, StartedAt: &now, By: user,
			Nodes: scope, Candidates: []candidateRecord{}, Taken: []string{},
			Lease: &leaseRecord{Instance: s.opts.Instance, Gen: gen, Until: now.Add(s.opts.Lease)}, Revision: revision,
		}
		if started.DomainNGP == "" {
			started.DomainNGP = domain.UID
		}
		*previous = started
		return nil
	})
	if err != nil {
		return Doc{}, err
	}
	started = doc
	s.primeStarted(doc)
	ready := s.startOwner(ctx, domain, doc, false)
	if ready != nil {
		timer := time.NewTimer(s.opts.StartWait)
		select {
		case <-ready:
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return Doc{}, ngp.ToProblem(ctx.Err())
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
	}
	current, _, err := s.readRecord(ctx, domain)
	if err != nil {
		return Doc{}, err
	}
	return s.publicDocument(domain, current, Page{Limit: 1000})
}

func discoveryScope(domain Domain, serverID *string, nodes []ngp.NodeInfo) ([]nodeRecord, error) {
	byName := make(map[string]ngp.NodeInfo, len(nodes))
	for _, node := range nodes {
		byName[node.Name] = node
	}
	selected := make([]ngp.NodeInfo, 0, len(nodes))
	if serverID != nil {
		name, ok := domain.Servers[*serverID]
		if !ok || name == "" {
			p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "serverId — сервер этой области")
			p.Field = "/serverId"
			p.Params = map[string]any{"serverId": *serverID}
			return nil, p
		}
		node, known := byName[name]
		if !known {
			node = ngp.NodeInfo{Name: name, Allocated: true, State: "STOPPED"}
		}
		selected = append(selected, node)
	} else {
		for _, node := range nodes {
			if !node.Allocated || node.State != "STARTED" {
				continue
			}
			if len(domain.Servers) > 0 && !slices.Contains(mapsValues(domain.Servers), node.Name) {
				continue
			}
			selected = append(selected, node)
		}
	}
	slices.SortFunc(selected, func(a, b ngp.NodeInfo) int { return strings.Compare(a.Name, b.Name) })
	serverByNode := make(map[string]string, len(domain.Servers))
	for uid, name := range domain.Servers {
		serverByNode[name] = uid
	}
	result := make([]nodeRecord, 0, len(selected))
	for _, node := range selected {
		result = append(result, nodeRecord{Node: node.Name, State: "RUNNING", Promille: 0, ServerID: serverByNode[node.Name]})
	}
	return result, nil
}

func mapsValues(values map[string]string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		result = append(result, value)
	}
	return result
}

func (s *Service) startOwner(ctx context.Context, domain Domain, doc document, takeover bool) <-chan struct{} {
	if doc.Lease == nil || doc.Lease.Instance != s.opts.Instance {
		return nil
	}
	key := domainKey(domain)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	if current := s.runs[key]; current != nil {
		if current.gen == doc.Lease.Gen && takeover {
			s.mu.Unlock()
			return nil
		}
		s.opts.Log.Info("ход поиска: прежний владелец снят", "domain", domain.UID, "gen", current.gen, "newGen", doc.Lease.Gen, "takeover", takeover)
		current.cancel()
	}
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	run := &ownerRun{cancel: cancel, done: make(chan struct{}), gen: doc.Lease.Gen}
	s.runs[key] = run
	s.mu.Unlock()
	s.opts.Log.Info("ход поиска: владелец запущен", "domain", domain.UID, "instance", s.opts.Instance, "gen", doc.Lease.Gen, "takeover", takeover, "nodes", len(doc.Nodes), "candidates", len(doc.Candidates))
	ready := make(chan struct{})
	go func() {
		defer close(run.done)
		defer func() {
			s.mu.Lock()
			if s.runs[key] == run {
				delete(s.runs, key)
			}
			s.mu.Unlock()
		}()
		err := s.runOwner(runCtx, domain, doc, takeover, ready)
		switch {
		case err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, errLeaseLost):
			s.opts.Log.Warn("владелец хода поиска завершился с ошибкой", "domain", domain.UID, "gen", doc.Lease.Gen, "error", err)
		default:
			s.opts.Log.Info("ход поиска: владелец вышел", "domain", domain.UID, "gen", doc.Lease.Gen, "error", err, "canceled", runCtx.Err() != nil)
		}
	}()
	return ready
}

// Stop просит владельца закрыть потоки и ждёт подтверждённого INTERRUPTED до общего предела.
func (s *Service) Stop(ctx context.Context, domain Domain) (Doc, error) {
	doc, found, err := s.readRecord(ctx, domain)
	if err != nil {
		return Doc{}, err
	}
	if !found || doc.State != "searching" {
		return s.publicDocument(domain, doc, Page{Limit: 1000})
	}
	now := s.now().UTC()
	_, err = s.updateRecord(ctx, domain, func(current *document, found bool) error {
		if !found || current.State != "searching" {
			return nil
		}
		current.StopRequested = &stopRecord{At: now}
		return nil
	})
	if err != nil {
		return Doc{}, err
	}
	_ = s.Poll(ctx)
	deadline := time.Now().Add(s.opts.StopTimeout)
	for {
		current, found, err := s.readRecord(ctx, domain)
		if err != nil {
			return Doc{}, err
		}
		if found && (current.State == "stopped" || current.State == "done") {
			return s.publicDocument(domain, current, Page{Limit: 1000})
		}
		if !found || current.State != "searching" || current.StopRequested == nil || time.Now().After(deadline) {
			p := problem.New(http.StatusConflict, problem.CodeBusy, "Поиск продолжает читать другой клиент")
			p.Params = map[string]any{"reason": "otherClient"}
			return Doc{}, p
		}
		if err := sleepContext(ctx, 20*time.Millisecond); err != nil {
			return Doc{}, ngp.ToProblem(err)
		}
	}
}

// Poll публикует разницу документов и перехватывает просроченную аренду.
func (s *Service) Poll(ctx context.Context) error {
	if s.opts.Do != nil {
		return s.opts.Do(ctx, "", func(ctx context.Context, _ ngp.Session) error { return s.poll(ctx) })
	}
	return s.poll(ctx)
}

func (s *Service) poll(ctx context.Context) error {
	s.mu.Lock()
	before := make(map[string]*ownerRun, len(s.runs))
	for key, run := range s.runs {
		before[key] = run
	}
	s.mu.Unlock()
	records, err := s.kv.KVGet(ctx, nil, false)
	if err != nil {
		return err
	}
	s.mu.Lock()
	firstPoll := !s.primed
	s.primed = true
	s.mu.Unlock()
	current := map[string]bool{}
	for _, raw := range records {
		if !strings.HasPrefix(raw.Key, Prefix) || raw.Revision == "" || len(raw.Value) == 0 {
			continue
		}
		var doc document
		if err := json.Unmarshal(raw.Value, &doc); err != nil {
			return err
		}
		doc.Revision = raw.Revision
		doc.DomainNGP = strings.TrimPrefix(raw.Key, Prefix)
		domain := Domain{UID: doc.DomainID, NGPUID: doc.DomainNGP}
		current[raw.Key] = true
		s.publishDocument(domain, doc, firstPoll)
		if doc.State != "searching" {
			continue
		}
		now := s.now()
		if doc.Lease != nil && doc.Lease.Instance == s.opts.Instance {
			s.mu.Lock()
			run := s.runs[raw.Key]
			s.mu.Unlock()
			if run != nil && run.gen == doc.Lease.Gen {
				continue
			}
			s.startOwner(ctx, domain, doc, true)
			continue
		}
		if doc.Lease != nil && now.Before(doc.Lease.Until) {
			continue
		}
		acquired, err := s.updateRecord(ctx, domain, func(candidate *document, found bool) error {
			if !found || candidate.State != "searching" {
				return errLeaseLost
			}
			if candidate.Lease != nil && now.Before(candidate.Lease.Until) {
				return errLeaseLost
			}
			gen := int64(1)
			if candidate.Lease != nil {
				gen = candidate.Lease.Gen + 1
			}
			candidate.Lease = &leaseRecord{Instance: s.opts.Instance, Gen: gen, Until: now.Add(s.opts.Lease)}
			return nil
		})
		if errors.Is(err, errLeaseLost) {
			continue
		}
		if err != nil {
			return err
		}
		s.opts.Log.Info("ход поиска: аренда перехвачена", "domain", domain.UID, "instance", s.opts.Instance, "gen", acquired.Lease.Gen)
		s.startOwner(ctx, domain, acquired, true)
	}
	s.mu.Lock()
	for key, run := range s.runs {
		if !current[key] && before[key] == run {
			s.opts.Log.Info("ход поиска: записи нет, владелец снят", "key", key, "gen", run.gen)
			run.cancel()
			delete(s.runs, key)
		}
	}
	for key := range s.events {
		if !current[key] {
			delete(s.events, key)
		}
	}
	s.mu.Unlock()
	return nil
}

func (s *Service) publish(user string, msg sse.Message) {
	if s.opts.Publisher != nil {
		s.opts.Publisher.PublishAll(msg)
	}
}

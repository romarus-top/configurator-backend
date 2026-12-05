package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

type leaseRecord struct {
	Instance string    `json:"instance"`
	Gen      int64     `json:"gen"`
	Until    time.Time `json:"until"`
}

type stopRecord struct {
	At time.Time `json:"at"`
	By string    `json:"by"`
}

type nodeRecord struct {
	Node     string `json:"node"`
	State    string `json:"state"`
	Promille int32  `json:"promille"`
	Error    string `json:"error,omitempty"`
	ServerID string `json:"serverId,omitempty"`
}

type candidateRecord struct {
	Candidate
	Node string `json:"node"`
}

type document struct {
	V             int               `json:"v"`
	DomainID      string            `json:"domainId"`
	DomainNGP     string            `json:"-"`
	State         string            `json:"state"`
	Progress      int               `json:"progress"`
	ServerID      *string           `json:"serverId,omitempty"`
	Category      string            `json:"category,omitempty"`
	StartedAt     *time.Time        `json:"startedAt,omitempty"`
	FinishedAt    *time.Time        `json:"finishedAt,omitempty"`
	By            string            `json:"by,omitempty"`
	Nodes         []nodeRecord      `json:"nodes"`
	Candidates    []candidateRecord `json:"candidates"`
	Taken         []string          `json:"taken"`
	Lease         *leaseRecord      `json:"lease,omitempty"`
	StopRequested *stopRecord       `json:"stopRequested,omitempty"`
	Revision      string            `json:"-"`
}

func emptyDocument(domain Domain) document {
	return document{V: 1, DomainID: domain.UID, State: "idle", Nodes: []nodeRecord{}, Candidates: []candidateRecord{}, Taken: []string{}}
}

func (s *Service) readRecord(ctx context.Context, domain Domain) (document, bool, error) {
	key := domainKey(domain)
	records, err := s.kv.KVGet(ctx, []ngp.KVRecord{{Key: key}}, false)
	if err != nil {
		return document{}, false, err
	}
	for _, raw := range records {
		if raw.Key != key || raw.Revision == "" || len(raw.Value) == 0 {
			continue
		}
		var doc document
		if err := json.Unmarshal(raw.Value, &doc); err != nil {
			return document{}, false, fmt.Errorf("discovery: запись %s: %w", key, err)
		}
		doc.Revision = raw.Revision
		if doc.Candidates == nil {
			doc.Candidates = []candidateRecord{}
		}
		if doc.Nodes == nil {
			doc.Nodes = []nodeRecord{}
		}
		if doc.Taken == nil {
			doc.Taken = []string{}
		}
		return doc, true, nil
	}
	return emptyDocument(domain), false, nil
}

func (s *Service) writeRecord(ctx context.Context, doc *document) (bool, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return false, err
	}
	result, err := s.kv.KVCommit(ctx, []ngp.KVRecord{{Key: documentKey(*doc), Revision: doc.Revision, Value: raw}})
	if err != nil {
		return false, err
	}
	if result.Conflict {
		return true, nil
	}
	for _, updated := range result.Updated {
		if updated.Key == documentKey(*doc) {
			doc.Revision = updated.Revision
		}
	}
	return false, nil
}

// documentKey берёт сохранённый в значении служебный ngpUid, не показываемый контрактом.
func documentKey(doc document) string { return Prefix + doc.NGPUID() }

// NGPUID хранится отдельно от внешнего DomainID, чтобы не подменять ключ после перезапуска.
func (doc document) NGPUID() string {
	if doc.DomainNGP != "" {
		return doc.DomainNGP
	}
	return doc.DomainID
}

func (s *Service) updateRecord(ctx context.Context, domain Domain, fn func(*document, bool) error) (document, error) {
	for attempt := 0; attempt < 16; attempt++ {
		doc, found, err := s.readRecord(ctx, domain)
		if err != nil {
			return document{}, err
		}
		doc.DomainNGP = domain.NGPUID
		if doc.DomainNGP == "" {
			doc.DomainNGP = domain.UID
		}
		if err := fn(&doc, found); err != nil {
			return document{}, err
		}
		conflict, err := s.writeRecord(ctx, &doc)
		if err != nil {
			return document{}, err
		}
		if !conflict {
			return doc, nil
		}
		if err := sleepContext(ctx, time.Duration(attempt+1)*time.Millisecond); err != nil {
			return document{}, ngp.ToProblem(err)
		}
	}
	return document{}, problem.New(http.StatusConflict, problem.CodeBusy, "Документ поиска меняется параллельно, повторите запрос")
}

func (s *Service) publicDocument(domain Domain, doc document, page Page) (Doc, error) {
	limit := page.Limit
	if limit == 0 {
		limit = 200
	}
	if limit < 1 || limit > 1000 {
		p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "limit должен быть от 1 до 1000")
		p.Field = "limit"
		return Doc{}, p
	}
	visible := make([]Candidate, 0, len(doc.Candidates))
	for _, stored := range doc.Candidates {
		if !slices.Contains(doc.Taken, stored.ID) {
			candidate := stored.Candidate
			candidate.Node = ""
			visible = append(visible, candidate)
		}
	}
	start := 0
	scope := "discovery:" + domainKey(domain)
	if page.Cursor != "" {
		key, err := index.DecodeCursor(scope, page.Cursor)
		if err != nil {
			p := problem.New(http.StatusUnprocessableEntity, "INVALID_CURSOR", "Курсор просрочен или чужой: читайте с начала")
			p.Field = "cursor"
			return Doc{}, p
		}
		start = slices.IndexFunc(visible, func(candidate Candidate) bool { return candidate.ID == key }) + 1
		if start == 0 {
			p := problem.New(http.StatusUnprocessableEntity, "INVALID_CURSOR", "Курсор просрочен или чужой: читайте с начала")
			p.Field = "cursor"
			return Doc{}, p
		}
	}
	if start > len(visible) {
		start = len(visible)
	}
	end := len(visible)
	if start+limit < end {
		end = start + limit
	}
	result := Doc{
		DomainID: domain.UID, State: doc.State, Progress: doc.Progress,
		StartedAt: doc.StartedAt, FinishedAt: doc.FinishedAt,
		Candidates: append([]Candidate(nil), visible[start:end]...), Total: len(visible),
		IPScanMax: s.opts.IPScanMax, ServerID: cloneString(doc.ServerID), Category: doc.Category,
	}
	if result.Candidates == nil {
		result.Candidates = []Candidate{}
	}
	if end < len(visible) && end > start {
		result.NextCursor = index.EncodeCursor(scope, visible[end-1].ID)
	}
	return result, nil
}

// Get читает только SharedKV. NGP не вызывается, поэтому GET не продлевает сторож поиска.
func (s *Service) Get(ctx context.Context, domain Domain, page Page) (Doc, error) {
	doc, _, err := s.readRecord(ctx, domain)
	if err != nil {
		return Doc{}, err
	}
	return s.publicDocument(domain, doc, page)
}

// Take помечает находку добавленной. Повторное использование того же candidateId отклоняется.
func (s *Service) Take(ctx context.Context, domain Domain, candidateID string) (Candidate, error) {
	var result Candidate
	_, err := s.updateRecord(ctx, domain, func(doc *document, found bool) error {
		if !found {
			return candidateProblem(candidateID)
		}
		for _, stored := range doc.Candidates {
			if stored.ID != candidateID || slices.Contains(doc.Taken, candidateID) {
				continue
			}
			doc.Taken = append(doc.Taken, candidateID)
			result = stored.Candidate
			return nil
		}
		return candidateProblem(candidateID)
	})
	return result, err
}

func candidateProblem(candidateID string) *problem.Problem {
	p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "Находка не найдена или уже добавлена")
	p.Field = "/candidateId"
	p.Params = map[string]any{"keyword": "x-ref", "candidateId": candidateID}
	return p
}

// CandidateID — UUID v5 ADR-015 от узла и нормализованного MAC; без MAC — от узла, IP и порта.
func CandidateID(node, mac, ip string, port int) string {
	mac = strings.ToLower(strings.TrimSpace(mac))
	name := "discovery\x00" + node + "\x00" + mac
	if mac == "" {
		name = fmt.Sprintf("discovery\x00%s\x00%s\x00%d", node, ip, port)
	}
	return extid.Hash(name)
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

var errLeaseLost = errors.New("discovery: аренда потеряна")
var errRunStopped = errors.New("discovery: читатели остановлены")

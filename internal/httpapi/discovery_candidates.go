package httpapi

import (
	"context"
	"maps"
	"slices"

	"configurator-backend/internal/discovery"
	"configurator-backend/internal/index"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/unitcreate"
)

// CandidateDiscovery — часть поиска, нужная созданию объектов.
type CandidateDiscovery interface {
	Get(context.Context, discovery.Domain, discovery.Page) (discovery.Doc, error)
	Take(context.Context, discovery.Domain, string) (discovery.Candidate, error)
}

func (s *OperationService) checkCreateRows(ctx context.Context, items []unitcreate.UnitCreate, idx unitcreate.Index) ([]unitcreate.RowResult, error) {
	prepared := slices.Clone(items)
	unknown := map[int]*unitcreate.Failure{}
	for row := range items {
		if items[row].CandidateID == nil {
			continue
		}
		domain, ok := candidateDomain(idx, items[row])
		if !ok {
			continue // отказ domainId или parentId остаётся у общей проверки строки.
		}
		if s.Discovery == nil {
			unknown[row] = unknownCandidate(*items[row].CandidateID)
			continue
		}
		candidate, found, err := findDiscoveryCandidate(ctx, s.Discovery, domain, *items[row].CandidateID)
		if err != nil {
			return nil, err
		}
		if !found {
			unknown[row] = unknownCandidate(*items[row].CandidateID)
			continue
		}
		prepared[row].Properties = maps.Clone(items[row].Properties)
		if prepared[row].Properties == nil {
			prepared[row].Properties = map[string]any{}
		}
		prepared[row].Properties["mac"] = candidate.MAC
		prepared[row].CandidateServerID = candidate.ServerID
	}
	checked, err := unitcreate.Check(prepared, idx, s.Catalog)
	if err != nil {
		return nil, err
	}
	for row, failed := range unknown {
		checked[row].Plan = nil
		checked[row].Failed = failed
	}
	return checked, nil
}

func candidateDomain(idx unitcreate.Index, row unitcreate.UnitCreate) (discovery.Domain, bool) {
	uid := row.DomainID
	if uid == "" && row.ParentID != nil {
		if parent, err := idx.Get(*row.ParentID); err == nil {
			uid = parent.DomainID
		}
	}
	entry, err := idx.Get(uid)
	if err != nil || entry.Kind != "domain" {
		return discovery.Domain{}, false
	}
	return discovery.Domain{UID: entry.UID, NGPUID: entry.NGPUID}, true
}

func findDiscoveryCandidate(ctx context.Context, service CandidateDiscovery, domain discovery.Domain, id string) (discovery.Candidate, bool, error) {
	page := discovery.Page{Limit: 1000}
	for {
		doc, err := service.Get(ctx, domain, page)
		if err != nil {
			return discovery.Candidate{}, false, err
		}
		for _, candidate := range doc.Candidates {
			if candidate.ID == id {
				return candidate, true, nil
			}
		}
		if doc.NextCursor == "" {
			return discovery.Candidate{}, false, nil
		}
		page.Cursor = doc.NextCursor
	}
}

func unknownCandidate(id string) *unitcreate.Failure {
	return &unitcreate.Failure{
		Code: problem.CodeValidationFailed, Field: "/candidateId",
		Params: map[string]any{"keyword": "x-ref", "candidateId": id},
	}
}

func (s *OperationService) takeCreatedCandidates(ctx context.Context, idx *index.Index, rows []unitcreate.UnitCreate, op oprec.Op) error {
	if s.Discovery == nil {
		return nil
	}
	for row, spec := range rows {
		if spec.CandidateID == nil || !createdRoot(op, row) {
			continue
		}
		domain, ok := candidateDomain(idx, spec)
		if !ok {
			continue
		}
		if _, err := s.Discovery.Take(ctx, domain, *spec.CandidateID); err != nil {
			return err
		}
	}
	return nil
}

func createdRoot(op oprec.Op, row int) bool {
	for _, item := range rowItems(op, row) {
		if item.Action == "createUnit" && item.State == "ok" && item.CreatedID != nil {
			return true
		}
	}
	return false
}

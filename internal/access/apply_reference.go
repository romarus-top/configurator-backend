package access

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	"configurator-backend/internal/caps"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

type accessReference struct {
	Features       []string            `json:"features"`
	Levels         map[string][]string `json:"levels"`
	Restrictions   []string            `json:"restrictions"`
	Plugins        []string            `json:"plugins"`
	LoginSchedules []int               `json:"loginSchedules"`
	// PolicyFields — reference.access.policyFields набора; nil — список бакенда caps.PolicyFields.
	PolicyFields *[]string       `json:"policyFields"`
	Capabilities map[string]bool `json:"-"`
}

type referenceRecord struct {
	V       int             `json:"v"`
	Access  accessReference `json:"access"`
	Feature []string        `json:"features"`
}

func defaultAccessReference() (accessReference, error) {
	raw, err := caps.Reference()
	if err != nil {
		return accessReference{}, err
	}
	var doc struct {
		Access       accessReference `json:"access"`
		Capabilities struct {
			Features []string `json:"features"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return accessReference{}, err
	}
	doc.Access.Capabilities = featureSet(doc.Capabilities.Features)
	return doc.Access, nil
}

func featureSet(features []string) map[string]bool {
	out := map[string]bool{}
	for _, feature := range features {
		out[feature] = true
	}
	return out
}

func (s *Service) accessReference(system context.Context) (accessReference, error) {
	records, err := s.kv.KVGet(system, []ngp.KVRecord{{Key: ReferenceKey}}, false)
	if err != nil {
		return accessReference{}, err
	}
	if len(records) == 0 || records[0].Revision == "" {
		return defaultAccessReference()
	}
	var record referenceRecord
	if err := json.Unmarshal(records[0].Value, &record); err != nil || record.V != recordVersion {
		return accessReference{}, problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, "Справочник прав в SharedKV имеет незнакомый формат")
	}
	record.Access.Capabilities = featureSet(record.Feature)
	return record.Access, nil
}

// policyFields — объявленные поля политики: список набора, но только из исполняемых бакендом
// (caps.PolicyFields): fixturePatch сужает список, исполнения он не добавляет.
func (r accessReference) policyFields() []string {
	if r.PolicyFields == nil {
		return slices.Clone(caps.PolicyFields)
	}
	out := []string{}
	for _, field := range caps.PolicyFields {
		if slices.Contains(*r.PolicyFields, field) {
			out = append(out, field)
		}
	}
	return out
}

func (r accessReference) level(class, value string) bool {
	for _, candidate := range r.Levels[class] {
		if candidate == value {
			return true
		}
	}
	return false
}

func (r accessReference) feature(code string) bool {
	for _, candidate := range r.Features {
		if candidate == code {
			return true
		}
	}
	return false
}

func (r accessReference) plugin(code string) bool {
	for _, candidate := range r.Plugins {
		if candidate == code {
			return true
		}
	}
	return false
}

func (r accessReference) restriction(code string) bool {
	for _, candidate := range r.Restrictions {
		if candidate == code {
			return true
		}
	}
	return false
}

func (r accessReference) schedule(code int) bool {
	for _, candidate := range r.LoginSchedules {
		if candidate == code {
			return true
		}
	}
	return false
}

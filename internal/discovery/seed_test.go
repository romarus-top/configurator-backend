package discovery_test

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"configurator-backend/internal/discovery"
	"configurator-backend/internal/ngp"
)

// Находки, засеянные SeedCandidate, совпадают с находками живого поиска той же сети:
// свой набор (A10) и ответ бакенда считают id одной функцией.
func TestSeedCandidateMatchesLiveSearch(t *testing.T) {
	devices := []discovery.SeedDevice{
		{Node: testNode1, IP: "192.0.2.21", Port: 80, MAC: "00:11:22:33:44:55", Vendor: "Alpha", Model: "One", Support: "ok"},
		{Node: testNode1, IP: "192.0.2.22", Port: 8080, MAC: "AA:11:22:33:44:66", Vendor: "Beta", Model: "Two", Support: "manual"},
	}
	network := []map[string]any{}
	for _, device := range devices {
		network = append(network, map[string]any{
			"domainIds": []string{testDomain}, "serverIds": []string{testNode1}, "ip": device.IP, "port": device.Port,
			"mac": device.MAC, "vendor": device.Vendor, "model": device.Model, "support": device.Support,
		})
	}
	patch, _ := json.Marshal(map[string]any{"network": network})
	f := newDiscoveryFixture(t, string(patch), `{"toolMs":10,"watchdogMs":1000}`)
	if _, err := f.start(testNode1); err != nil {
		t.Fatal(err)
	}
	var live discovery.Doc
	waitFor(t, "итог поиска", func() bool {
		doc, err := f.service.Get(f.ctx, f.domain(testNode1), discovery.Page{})
		live = doc
		return err == nil && doc.State == "done" && len(doc.Candidates) == len(devices)
	})
	for _, device := range devices {
		want := discovery.SeedCandidate(device, testNode1)
		want.Node = ""
		if !slices.Contains(live.Candidates, want) {
			t.Fatalf("находки %+v нет в итоге живого поиска %+v", want, live.Candidates)
		}
	}
}

// Наложение своего набора 3.1 даёт «прошлый итог» домена сразу после загрузки: state done и
// находки в порядке discovery[0].candidateIds; id находок совпадают с id строк network.
func TestOwnsetP31SeedsLastResult(t *testing.T) {
	raw, err := os.ReadFile("../../tests/acceptance/ownset/p31.json")
	if err != nil {
		t.Fatal(err)
	}
	var set struct {
		Network []struct {
			ID string `json:"id"`
		} `json:"network"`
		Discovery []struct {
			DomainID     string   `json:"domainId"`
			CandidateIDs []string `json:"candidateIds"`
		} `json:"discovery"`
	}
	if err := json.Unmarshal(raw, &set); err != nil {
		t.Fatal(err)
	}
	if len(set.Discovery) != 1 || set.Discovery[0].DomainID != testDomain || len(set.Discovery[0].CandidateIDs) < 2 {
		t.Fatalf("discovery своего набора = %+v", set.Discovery)
	}
	f := newDiscoveryFixture(t, string(raw), "")
	doc, err := f.service.Get(f.ctx, f.domain(""), discovery.Page{})
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, candidate := range doc.Candidates {
		ids = append(ids, candidate.ID)
	}
	if doc.State != "done" || !slices.Equal(ids, set.Discovery[0].CandidateIDs) {
		t.Fatalf("итог после загрузки: state %q, находки %v, ждали %v", doc.State, ids, set.Discovery[0].CandidateIDs)
	}
	for _, id := range ids {
		if !slices.ContainsFunc(set.Network, func(row struct {
			ID string `json:"id"`
		}) bool {
			return row.ID == id
		}) {
			t.Fatalf("находки %s нет в network набора", id)
		}
	}
}

func TestSeedDocumentKey(t *testing.T) {
	key, value, err := discovery.SeedDocument(discovery.Domain{UID: testDomain, NGPUID: testDomain}, nil, nil, time.Unix(0, 0))
	if err != nil || key != discovery.Prefix+testDomain || !json.Valid(value) {
		t.Fatalf("SeedDocument = %q, %s, %v", key, value, err)
	}
	if ngp.EncodeKVKey(key) == key {
		t.Fatal("ключ SharedKV должен быть закодирован")
	}
}

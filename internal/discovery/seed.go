package discovery

import (
	"encoding/json"
	"strings"
	"time"
)

// SeedNode — узел законченного поиска для документа, собранного вне хода (свой набор, A10).
type SeedNode struct {
	Node     string
	ServerID string
}

// SeedDevice — находка IP-категории так, как её отдал бы поток узла NGP.
type SeedDevice struct {
	Node    string
	IP      string
	Port    int
	MAC     string
	Vendor  string
	Model   string
	Support string // ok, manual, bad
}

// SeedCandidate строит находку той же формулой, что makeCandidate: id — CandidateID, имя — производитель
// и модель. Тип — camera: многоканальную модель (ipsrv) свой набор не задаёт.
func SeedCandidate(device SeedDevice, serverID string) Candidate {
	name := strings.TrimSpace(device.Vendor + " " + device.Model)
	if name == "" {
		name = device.IP
	}
	return Candidate{
		ID:   CandidateID(device.Node, device.MAC, device.IP, device.Port),
		Type: "camera", Name: name, IP: device.IP, Port: device.Port, MAC: device.MAC,
		Vendor: device.Vendor, Model: device.Model, Support: device.Support,
		Category: "ip", ServerID: serverID, Node: device.Node,
	}
}

// SeedDocument возвращает ключ под configurator/ и значение документа законченного поиска домена
// (state done, все узлы COMPLETED). Так свой набор задаёт «прошлый итог» без запуска поиска.
func SeedDocument(domain Domain, nodes []SeedNode, candidates []Candidate, finishedAt time.Time) (string, []byte, error) {
	doc := emptyDocument(domain)
	doc.DomainNGP = domain.NGPUID
	doc.State = "done"
	doc.Progress = 100
	doc.Category = "ip"
	finished := finishedAt.UTC()
	doc.StartedAt, doc.FinishedAt = &finished, &finished
	for _, node := range nodes {
		doc.Nodes = append(doc.Nodes, nodeRecord{Node: node.Node, State: "COMPLETED", Promille: 1000, ServerID: node.ServerID})
	}
	for _, candidate := range candidates {
		doc.Candidates = append(doc.Candidates, candidateRecord{Candidate: candidate, Node: candidate.Node})
	}
	value, err := json.Marshal(doc)
	if err != nil {
		return "", nil, err
	}
	return domainKey(domain), value, nil
}

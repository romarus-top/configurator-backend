package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
)

type licenseReaderFake struct {
	nodes     []ngp.NodeInfo
	global    []ngp.LicenseCount
	perNode   []ngp.NodeRestrictions
	askedFor  []string
	globalErr error
}

func (f *licenseReaderFake) EnumerateNodes(context.Context) ([]ngp.NodeInfo, error) {
	return f.nodes, nil
}

func (f *licenseReaderFake) GlobalRestrictions(context.Context) ([]ngp.LicenseCount, error) {
	return f.global, f.globalErr
}

func (f *licenseReaderFake) NodeRestrictions(_ context.Context, nodes []string) ([]ngp.NodeRestrictions, error) {
	f.askedFor = nodes
	return f.perNode, nil
}

func licenseTestIndex(t *testing.T) *index.Index {
	t.Helper()
	idx, err := index.Build(index.Snapshot{Domain: index.Domain{UID: "domain-uid", Name: "Домен"}})
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

type licenseRow struct {
	Kind        string          `json:"kind"`
	Used        int             `json:"used"`
	Total       *int            `json:"total"`
	Label       *map[string]any `json:"label"`
	Owners      []string        `json:"owners"`
	OwnersTotal *int            `json:"ownersTotal"`
}

func licenseRequest(t *testing.T, reader *licenseReaderFake, query string) (*httptest.ResponseRecorder, []licenseRow) {
	t.Helper()
	h := listLicenses(reader, stubSessions{}, staticIndexSource{idx: licenseTestIndex(t)})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/licenses"+query, nil))
	var body struct {
		Items []licenseRow `json:"items"`
	}
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("тело: %v %s", err, rec.Body)
		}
	}
	return rec, body.Items
}

func twoNodeReader() *licenseReaderFake {
	return &licenseReaderFake{
		nodes: []ngp.NodeInfo{{Name: "Node1", Allocated: true}, {Name: "Node2", Allocated: true}, {Name: "Free", Allocated: false}},
		global: []ngp.LicenseCount{
			{Feature: "DeviceIpint", Count: 64},
			{Feature: "lpr", Count: 4},
			{Feature: "AbandonedObject_vi"}, // без count — 0: функции нет в ключе, строки нет
			{Feature: "MultimediaStorage_Space", Count: 10},
		},
		perNode: []ngp.NodeRestrictions{
			{Node: "Node1", Acquired: []ngp.LicenseCount{{Feature: "DeviceIpint", Count: 1}, {Feature: "DeviceIpint", Count: 1}, {Feature: "MultimediaStorage_Space", Count: 1}}},
			{Node: "Node2", Acquired: []ngp.LicenseCount{{Feature: "DeviceIpint", Count: 1}, {Feature: "lpr", Count: 1}}},
		},
	}
}

func rowsByKind(rows []licenseRow) map[string]licenseRow {
	out := map[string]licenseRow{}
	for _, row := range rows {
		out[row.Kind] = row
	}
	return out
}

func TestLicensesSumAcquired(t *testing.T) {
	reader := twoNodeReader()
	rec, rows := licenseRequest(t, reader, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("код %d %s", rec.Code, rec.Body)
	}
	if len(reader.askedFor) != 2 || reader.askedFor[0] != "Node1" || reader.askedFor[1] != "Node2" {
		t.Fatalf("узлы запроса %v, ждали только члены домена", reader.askedFor)
	}
	by := rowsByKind(rows)
	if len(rows) != 3 {
		t.Fatalf("строки %+v, ждали cameras, lpr, MultimediaStorage_Space", rows)
	}
	if rows[0].Kind != "cameras" {
		t.Fatalf("порядок строк — как в GetGlobalRestrictions: %+v", rows)
	}
	cams := by["cameras"]
	if cams.Used != 3 || cams.Total == nil || *cams.Total != 64 {
		t.Fatalf("cameras: %+v", cams)
	}
	if cams.Label == nil || (*cams.Label)["text"] != "Камеры" {
		t.Fatalf("подпись cameras: %+v", cams.Label)
	}
	if lpr := by["lpr"]; lpr.Used != 1 || *lpr.Total != 4 || (*lpr.Label)["text"] != "Распознавание номеров" {
		t.Fatalf("lpr: %+v", lpr)
	}
	unknown := by["MultimediaStorage_Space"]
	if unknown.Used != 1 || *unknown.Total != 10 || (*unknown.Label)["text"] != "MultimediaStorage_Space" {
		t.Fatalf("неизвестный feature — код как есть и подпись кодом: %+v", unknown)
	}
	for _, row := range rows {
		if row.Owners != nil || row.OwnersTotal != nil {
			t.Fatalf("owners не отдаём (П-31-2): %+v", row)
		}
	}
}

func TestLicensesNodeFailure(t *testing.T) {
	reader := twoNodeReader()
	reader.perNode[1] = ngp.NodeRestrictions{Node: "Node2", Failure: &ngp.RPCFailure{Code: 14, Message: "Node hasn't been started or crashed"}}
	rec, rows := licenseRequest(t, reader, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("отказ узла не роняет ответ: %d %s", rec.Code, rec.Body)
	}
	if cams := rowsByKind(rows)["cameras"]; cams.Used != 2 {
		t.Fatalf("cameras без Node2: %+v", cams)
	}
}

func TestLicensesDomainIDCurrent(t *testing.T) {
	_, all := licenseRequest(t, twoNodeReader(), "")
	rec, mine := licenseRequest(t, twoNodeReader(), "?domainId="+extid.FromNGP("domain-uid"))
	if rec.Code != http.StatusOK || len(mine) != len(all) {
		t.Fatalf("текущий домен — те же строки: %d %+v", rec.Code, mine)
	}
}

func TestLicensesUnknownDomain404(t *testing.T) {
	rec, _ := licenseRequest(t, twoNodeReader(), "?domainId=other")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("чужой домен: %d %s", rec.Code, rec.Body)
	}
}

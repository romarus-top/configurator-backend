// Команда ownset собирает наложение своего набора прототипа 3.1 (план 3.1, раздел 4.4; В-121):
// JSON Merge Patch к one-domain с сетью для поиска, прошлым итогом домена и лицензиями.
//
// id находок считает discovery.CandidateID — та же функция, что у бакенда, поэтому
// FX.discovery[].candidateIds набора и ответ GET /units/{домен}/discovery совпадают.
// Прошлый итог подделка кладёт в SharedKV из stand.sharedKV при старте и сбросе.
//
//	go run ./cmd/ownset          # перезаписать tests/acceptance/ownset/p31.json
//	go run ./cmd/ownset -check   # код 1, если файл отстал от генератора
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"configurator-backend/internal/discovery"
	"configurator-backend/internal/ngp"
)

const (
	// Домен и первый размещённый сервер набора one-domain; у подделки имя узла — uid сервера.
	domainID = "10000001-0000-4000-8000-000000000000"
	serverID = "20000001-0000-4000-8000-000000000000"
	// kvPrefix — префикс SharedKV бакенда (internal/ngp/sharedkv.go, configuratorKVPrefix).
	kvPrefix = "configurator"
)

// finishedAt — момент прошлого поиска; равен capturedAt набора consolem.
var finishedAt = time.Date(2026, 10, 29, 9, 0, 0, 0, time.UTC)

// devices — находки IP-категории на узле serverID. Адреса — TEST-NET-1 (RFC 5737): в one-domain их нет.
// Порядок — порядок итога поиска и candidateIds.
var devices = []discovery.SeedDevice{
	{IP: "192.0.2.21", Port: 80, MAC: "00:11:22:33:44:55", Vendor: "Hikvision", Model: "DS-2CD2143G2", Support: "ok"},
	{IP: "192.0.2.22", Port: 80, MAC: "AA:11:22:33:44:66", Vendor: "Hikvision", Model: "DS-2CD2143G2", Support: "ok"},
	{IP: "192.0.2.23", Port: 80, MAC: "00:0F:0D:25:12:74", Vendor: "Zet", Model: "HR-FD2030C", Support: "manual"},
	{IP: "192.0.2.24", Port: 8080, MAC: "00:40:8C:AA:01:02", Vendor: "Axis", Model: "P1375", Support: "ok"},
}

// licenses — строки раздела licenses набора consolem; подделка отдаёт их через LicenseService (F9).
var licenses = []map[string]any{
	{"kind": "cameras", "used": 12, "total": 64},
	{"kind": "acfa", "used": 3, "total": 10},
}

func build() ([]byte, error) {
	network := []map[string]any{}
	candidates := []discovery.Candidate{}
	ids := []string{}
	for _, device := range devices {
		device.Node = serverID
		candidate := discovery.SeedCandidate(device, serverID)
		candidates = append(candidates, candidate)
		ids = append(ids, candidate.ID)
		network = append(network, map[string]any{
			"id": candidate.ID, "domainIds": []string{domainID}, "serverIds": []string{serverID},
			"category": "ip", "type": candidate.Type, "name": candidate.Name,
			"ip": device.IP, "port": device.Port, "mac": device.MAC, "vendor": device.Vendor, "model": device.Model,
			"support": device.Support, "login": "", "password": "",
		})
	}
	domain := discovery.Domain{UID: domainID, NGPUID: domainID}
	key, value, err := discovery.SeedDocument(domain, []discovery.SeedNode{{Node: serverID, ServerID: serverID}}, candidates, finishedAt)
	if err != nil {
		return nil, err
	}
	patch := map[string]any{
		"$comment": "Свой набор прототипа 3.1 — наложение на one-domain (план 3.1, раздел 4.4). Собирает go run ./cmd/ownset; руками не править.",
		"network":  network,
		"discovery": []map[string]any{{
			"domainId": domainID, "state": "done", "progress": 100,
			"finishedAt": finishedAt.Format(time.RFC3339), "candidateIds": ids,
		}},
		"licenses": licenses,
		"stand": map[string]any{
			"sharedKV": []map[string]any{{"prefix": kvPrefix, "key": ngp.EncodeKVKey(key), "value": json.RawMessage(value)}},
		},
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(patch); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func main() {
	out := flag.String("out", "tests/acceptance/ownset/p31.json", "файл наложения")
	check := flag.Bool("check", false, "только сверить файл с генератором")
	flag.Parse()
	data, err := build()
	if err != nil {
		fmt.Fprintln(os.Stderr, "ownset:", err)
		os.Exit(2)
	}
	if *check {
		current, err := os.ReadFile(*out)
		if err != nil || !bytes.Equal(current, data) {
			fmt.Fprintf(os.Stderr, "ownset: %s отстал от генератора — go run ./cmd/ownset\n", *out)
			os.Exit(1)
		}
		return
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "ownset:", err)
		os.Exit(2)
	}
}

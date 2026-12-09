// Команда volumeset собирает наложение набора one-domain со вторым томом у хранилища тома
// 60000001-… (кластер К8 доводки 0.11.1, решение владельца Р-5, 3 = Б).
//
// Тесты удаляют FX.volumes[0] (../consolem/tests/api-bulk.js:11, ../consolem/tests/api-storage.js:142),
// а в one-domain у каждого хранилища один том: бакенд отвечает LAST_VOLUME, как велит контракт.
// Второй том добавляется наложением, а не в набор поддельного NGP: иначе разошлись бы FX и бакенд
// (строка «Чтение: каждая коллекция …», ../consolem/tests/api-read.js:16-28). Наложение — JSON Merge
// Patch, массив units заменяется целиком: units набора плюс новый том в конце, FX.volumes[0] прежний.
//
//	go run ./cmd/volumeset          # перезаписать tests/acceptance/ownset/volume2.json
//	go run ./cmd/volumeset -check   # код 1, если файл отстал от генератора или набора
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"configurator-backend/tests/fakengp/data"
)

const (
	// storageID — хранилище тома FX.volumes[0] (60000001-…): «Хранилище — Офис» на сервере 20000001-….
	storageID = "50000001-0000-4000-8000-000000000000"
	// volumeID — uid второго тома; в one-domain тома 60000001…60000041, этого нет.
	volumeID = "60000042-0000-4000-8000-000000000000"
)

func build() ([]byte, error) {
	var fixture struct {
		Units []json.RawMessage `json:"units"`
	}
	if err := json.Unmarshal(data.OneDomain, &fixture); err != nil {
		return nil, err
	}
	var domainID string
	for _, raw := range fixture.Units {
		var unit struct {
			UID      string `json:"uid"`
			DomainID string `json:"domainId"`
		}
		if err := json.Unmarshal(raw, &unit); err != nil {
			return nil, err
		}
		if unit.UID == volumeID {
			return nil, fmt.Errorf("uid %s уже есть в наборе", volumeID)
		}
		if unit.UID == storageID {
			domainID = unit.DomainID
		}
	}
	if domainID == "" {
		return nil, fmt.Errorf("в наборе нет хранилища %s", storageID)
	}
	// Диск O: сервера 20000001 свободен: тома этого сервера — на D: и E:.
	volume, err := json.Marshal(map[string]any{
		"uid": volumeID, "kind": "volume", "parentId": storageID, "domainId": domainID,
		"name": "O:", "version": "1",
		"properties": map[string]any{"disk": "O:", "sizeBytes": 2199023255552, "state": "ready", "mode": "dir", "dir": `O:\AxxonArchive\Офис`},
		"status":     map[string]any{"link": "online", "observed": map[string]any{"usedPercent": 0}},
	})
	if err != nil {
		return nil, err
	}
	units := append(fixture.Units, volume)
	var out bytes.Buffer
	out.WriteString(`{"$comment": "Набор one-domain со вторым томом у хранилища 50000001-… (К8, Р-5). Собирает go run ./cmd/volumeset; руками не править.",` + "\n")
	out.WriteString(`"units": [` + "\n")
	for i, raw := range units {
		if err := json.Compact(&out, raw); err != nil {
			return nil, err
		}
		if i < len(units)-1 {
			out.WriteString(",")
		}
		out.WriteString("\n")
	}
	out.WriteString("]}\n")
	return out.Bytes(), nil
}

func main() {
	out := flag.String("out", "tests/acceptance/ownset/volume2.json", "файл наложения")
	check := flag.Bool("check", false, "только сверить файл с генератором")
	flag.Parse()
	result, err := build()
	if err != nil {
		fmt.Fprintln(os.Stderr, "volumeset:", err)
		os.Exit(2)
	}
	if *check {
		current, err := os.ReadFile(*out)
		if err != nil || !bytes.Equal(current, result) {
			fmt.Fprintf(os.Stderr, "volumeset: %s отстал от генератора — go run ./cmd/volumeset\n", *out)
			os.Exit(1)
		}
		return
	}
	if err := os.WriteFile(*out, result, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "volumeset:", err)
		os.Exit(2)
	}
}

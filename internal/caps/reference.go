package caps

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed reference.json
var referenceJSON []byte

// Reference возвращает JSON раздела reference набора one-domain, где
// capabilities заменён на объявленный минимум 0.0.
func Reference() ([]byte, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(referenceJSON, &m); err != nil {
		return nil, fmt.Errorf("разбор reference.json: %w", err)
	}
	c, err := json.Marshal(struct {
		Operations []string `json:"operations"`
		Features   []string `json:"features"`
	}{Operations: Declared, Features: []string{}})
	if err != nil {
		return nil, err
	}
	m["capabilities"] = c
	return json.Marshal(m)
}

// WatchMax возвращает limits.watchMax встроенного reference.
func WatchMax() (int, error) {
	var r struct {
		Limits struct {
			WatchMax int `json:"watchMax"`
		} `json:"limits"`
	}
	if err := json.Unmarshal(referenceJSON, &r); err != nil {
		return 0, fmt.Errorf("разбор reference.json: %w", err)
	}
	if r.Limits.WatchMax <= 0 {
		return 0, fmt.Errorf("в reference.json нет limits.watchMax")
	}
	return r.Limits.WatchMax, nil
}

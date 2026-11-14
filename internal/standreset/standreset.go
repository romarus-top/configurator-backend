// Пакет standreset сбрасывает данные стенда: просит поддельный NGP перезагрузить набор.
package standreset

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

var (
	// ErrUnknownFixture — стенд не умеет такой набор.
	ErrUnknownFixture = errors.New("стенд не знает такой набор")
	// ErrBadPatch — стенд отклонил fixturePatch.
	ErrBadPatch = errors.New("стенд отклонил fixturePatch")
)

// defaultClient — клиент по умолчанию, таймаут 3 с.
var defaultClient = &http.Client{Timeout: 3 * time.Second}

// HTTP сбрасывает набор через управление поддельного NGP.
type HTTP struct {
	// URL — адрес управления, например http://127.0.0.1:21110.
	URL string
	// Client — по умолчанию клиент с таймаутом 3 с.
	Client *http.Client
}

// Reset вызывает POST <URL>/control/reset.
func (h HTTP) Reset(ctx context.Context, fixture string, patch json.RawMessage, actAs string) error {
	body, err := json.Marshal(struct {
		Fixture      string          `json:"fixture"`
		FixturePatch json.RawMessage `json:"fixturePatch,omitempty"`
		ActAs        string          `json:"actAs,omitempty"`
	}{Fixture: fixture, FixturePatch: patch, ActAs: actAs})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(h.URL, "/")+"/control/reset", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	c := h.Client
	if c == nil {
		c = defaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("управление стендом: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusNotFound:
		return ErrUnknownFixture
	case http.StatusBadRequest:
		return ErrBadPatch
	}
	return fmt.Errorf("управление стендом: статус %d", resp.StatusCode)
}

// State читает поколение данных и логин actAs одним запросом GET <URL>/control/state.
func (h HTTP) State(ctx context.Context) (uint64, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(h.URL, "/")+"/control/state", nil)
	if err != nil {
		return 0, "", err
	}
	c := h.Client
	if c == nil {
		c = defaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, "", fmt.Errorf("состояние стенда: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return 0, "", fmt.Errorf("состояние стенда: статус %d", resp.StatusCode)
	}
	var body struct {
		Generation uint64 `json:"generation"`
		Actor      string `json:"actor"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&body); err != nil {
		return 0, "", fmt.Errorf("состояние стенда: ответ не разобран: %w", err)
	}
	return body.Generation, body.Actor, nil
}

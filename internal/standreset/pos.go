package standreset

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// PosRaw добавляет строку в журнал поддельного NGP или очищает его по источнику.
func (h HTTP) PosRaw(ctx context.Context, source string, at time.Time, text string, clear bool) error {
	request := struct {
		Source    string `json:"source"`
		Timestamp string `json:"timestamp,omitempty"`
		Text      string `json:"text"`
		Clear     bool   `json:"clear,omitempty"`
	}{Source: source, Text: text, Clear: clear}
	if !at.IsZero() {
		request.Timestamp = at.UTC().Format("20060102T150405.000")
	}
	body, err := json.Marshal(request)
	if err != nil {
		return err
	}
	return h.postPosRaw(ctx, body)
}

func (h HTTP) postPosRaw(ctx context.Context, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(h.URL, "/")+"/control/text-event", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := h.Client
	if client == nil {
		client = defaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("управление стендом: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	if resp.StatusCode == http.StatusNotFound {
		return ErrUnknownDevice
	}
	return fmt.Errorf("управление стендом: статус %d", resp.StatusCode)
}

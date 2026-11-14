package index

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
)

type cursorPayload struct {
	Scope string `json:"scope"`
	Key   string `json:"key"`
}

// EncodeCursor кодирует ключ порядка вместе с областью запроса.
func EncodeCursor(scope, key string) string {
	// json.Marshal не может отклонить структуру из двух строк: в ней нет неподдерживаемых типов и циклов.
	data, _ := json.Marshal(cursorPayload{Scope: scope, Key: key})
	return base64.RawURLEncoding.EncodeToString(data)
}

// DecodeCursor проверяет область запроса и возвращает ключ порядка.
func DecodeCursor(scope, cursor string) (string, error) {
	if cursor == "" {
		return "", ErrBadCursor
	}
	data, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return "", fmt.Errorf("%w: неверное кодирование", ErrBadCursor)
	}
	var payload cursorPayload
	if err := json.Unmarshal(data, &payload); err != nil || payload.Key == "" {
		return "", fmt.Errorf("%w: неверное содержимое", ErrBadCursor)
	}
	if payload.Scope != scope {
		return "", fmt.Errorf("%w: другая область запроса", ErrBadCursor)
	}
	return payload.Key, nil
}

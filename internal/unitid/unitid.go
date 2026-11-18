// Пакет unitid резервирует номера камер записями SharedKV.
package unitid

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

const keyPrefix = "ids/camera/"

var (
	ErrConflict = errors.New("unitid: номер уже зарезервирован")
	ErrNotOwner = errors.New("unitid: резерв принадлежит другой операции")
)

// KV — операции SharedKV, нужные резерву. Токен пользователя находится в ctx.
type KV interface {
	KVGet(ctx context.Context, items []ngp.KVRecord, stripped bool) ([]ngp.KVRecord, error)
	KVCommit(ctx context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error)
	KVRemove(ctx context.Context, keys []string) (ngp.KVCommitResult, error)
}

// Index — перечень объектов снимка домена.
type Index interface {
	List(filter index.Filter, cursor string, limit int) (index.ListPage, error)
}

type reservation struct {
	Owner string `json:"owner"`
}

// Key возвращает ключ резерва без префикса configurator.
func Key(n int) string { return keyPrefix + strconv.Itoa(n) }

// Reserve создаёт резерв пустой ревизией. Существующий ключ никогда не перезаписывается.
func Reserve(ctx context.Context, kv KV, n int, owner string) error {
	if n < 1 || !strings.HasPrefix(owner, "op/") || len(owner) == len("op/") {
		return fmt.Errorf("unitid: недопустимый номер или владелец")
	}
	value, err := json.Marshal(reservation{Owner: owner})
	if err != nil {
		return err
	}
	result, err := kv.KVCommit(ctx, []ngp.KVRecord{{Key: Key(n), Value: value}})
	if err != nil {
		return err
	}
	if !result.Conflict {
		return nil
	}
	current, exists, err := read(ctx, kv, n)
	if err != nil {
		return err
	}
	if exists && current.Owner == owner {
		return nil
	}
	return ErrConflict
}

// Release удаляет только резерв своего владельца. Отсутствующий резерв — успешный no-op.
func Release(ctx context.Context, kv KV, n int, owner string) error {
	current, exists, err := read(ctx, kv, n)
	if err != nil || !exists {
		return err
	}
	if current.Owner != owner {
		return ErrNotOwner
	}
	_, err = kv.KVRemove(ctx, []string{Key(n)})
	return err
}

func read(ctx context.Context, kv KV, n int) (reservation, bool, error) {
	records, err := kv.KVGet(ctx, []ngp.KVRecord{{Key: Key(n)}}, false)
	if err != nil {
		return reservation{}, false, err
	}
	if len(records) == 0 || records[0].Revision == "" {
		return reservation{}, false, nil
	}
	var value reservation
	if err := json.Unmarshal(records[0].Value, &value); err != nil || value.Owner == "" {
		return reservation{}, true, nil
	}
	return value, true, nil
}

// NextFree возвращает следующий номер после максимального числового identifier камер,
// пропуская и существующие номера, и резервы SharedKV.
func NextFree(ctx context.Context, idx Index, kv KV) (int, error) {
	max := 0
	cursor := ""
	for {
		page, err := idx.List(index.Filter{}, cursor, 1000)
		if err != nil {
			return 0, err
		}
		for _, item := range page.Items {
			entry := item.Entry
			if entry.Kind != "camera" {
				continue
			}
			identifier, _ := entry.Properties["identifier"].(string)
			if provider, ok := idx.(interface{ Identifier(index.Entry) string }); ok {
				identifier = provider.Identifier(entry)
			}
			if identifier == "" {
				short, _ := entry.Properties["short"].(string)
				if numericShort(short) {
					identifier = short
				}
			}
			n, err := strconv.Atoi(identifier)
			if err == nil && n > max {
				max = n
			}
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}

	records, err := kv.KVGet(ctx, nil, true)
	if err != nil {
		return 0, err
	}
	reserved := make(map[int]bool)
	for _, record := range records {
		text, ok := strings.CutPrefix(record.Key, keyPrefix)
		if !ok {
			continue
		}
		n, err := strconv.Atoi(text)
		if err == nil {
			reserved[n] = true
		}
	}
	for n := max + 1; ; n++ {
		if !reserved[n] {
			return n, nil
		}
	}
}

func numericShort(value string) bool {
	if value == "" {
		return false
	}
	for _, digit := range value {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

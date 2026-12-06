package access

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

// Hashes — хэши трёх групп источников версии прав (ADR-030).
type Hashes struct {
	Snapshot string `json:"snapshot"`
	Rights   string `json:"rights"`
	Policy   string `json:"policy"`
}

// Pending — захват записи applyAccess. X14 его только учитывает при наблюдении.
type Pending struct {
	Owner    string    `json:"owner"`
	Expected int       `json:"expected"`
	Deadline time.Time `json:"deadline"`
}

// VersionRecord — запись access/version. Revision служебная, в JSON не пишется.
type VersionRecord struct {
	V        int      `json:"v"`
	Epoch    string   `json:"epoch"`
	N        int      `json:"n"`
	Hashes   Hashes   `json:"hashes"`
	Pending  *Pending `json:"pending,omitempty"`
	Revision string   `json:"-"`
}

// Version возвращает версию контракта <epoch>.<n>.
func (r VersionRecord) Version() string {
	if r.Epoch == "" || r.N < 1 {
		return ""
	}
	return r.Epoch + "." + strconv.Itoa(r.N)
}

// VersionStore читает и обновляет запись версии прав CAS-ом. X15 использует тот же тип для захвата.
type VersionStore struct {
	kv  KV
	now func() time.Time
}

// NewVersionStore создаёт протокол версии прав.
func NewVersionStore(kv KV, now func() time.Time) *VersionStore {
	if now == nil {
		now = time.Now
	}
	return &VersionStore{kv: kv, now: now}
}

// Read читает запись до снимка NGP. found=false — записи ещё нет.
func (s *VersionStore) Read(ctx context.Context) (record VersionRecord, found bool, err error) {
	records, err := s.kv.KVGet(ctx, []ngp.KVRecord{{Key: VersionKey}}, false)
	if err != nil {
		return VersionRecord{}, false, err
	}
	if len(records) == 0 || records[0].Revision == "" {
		return VersionRecord{}, false, nil
	}
	if err := json.Unmarshal(records[0].Value, &record); err != nil || record.V != recordVersion {
		return VersionRecord{}, false, problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, "Запись версии прав имеет незнакомый формат")
	}
	record.Revision = records[0].Revision
	return record, true, nil
}

// Observe создаёт версию или поднимает n при смене любой полной группы хэшей.
// Действующий pending запрещает наблюдателю менять запись. Проигранный CAS означает,
// что другой экземпляр уже записал версию: она перечитывается и возвращается без повтора записи.
func (s *VersionStore) Observe(ctx context.Context, prior VersionRecord, found bool, hashes Hashes) (VersionRecord, error) {
	if found && prior.Hashes == hashes {
		return prior, nil
	}
	if found && prior.Pending != nil && !s.now().After(prior.Pending.Deadline) {
		return prior, nil
	}
	next := VersionRecord{V: recordVersion, Hashes: hashes}
	if found {
		next.Epoch, next.N, next.Pending, next.Revision = prior.Epoch, prior.N+1, prior.Pending, prior.Revision
	} else {
		epoch, err := newVersionEpoch()
		if err != nil {
			return VersionRecord{}, err
		}
		next.Epoch, next.N = epoch, 1
	}
	value, err := json.Marshal(next)
	if err != nil {
		return VersionRecord{}, fmt.Errorf("access: запись версии: %w", err)
	}
	result, err := s.kv.KVCommit(ctx, []ngp.KVRecord{{Key: VersionKey, Revision: next.Revision, Value: value}})
	if err != nil {
		return VersionRecord{}, err
	}
	if !result.Conflict {
		for _, updated := range result.Updated {
			if updated.Key == VersionKey {
				next.Revision = updated.Revision
			}
		}
		return next, nil
	}
	current, ok, err := s.Read(ctx)
	if err != nil {
		return VersionRecord{}, err
	}
	if !ok {
		return VersionRecord{}, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "Запись версии прав исчезла после конфликта CAS")
	}
	return current, nil
}

func newVersionEpoch() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("access: эпоха версии: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

func hashGroup(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:16]
}

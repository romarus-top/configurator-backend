// Пакет unitver ведёт версию объекта в SharedKV: запись configurator/units/<uid> (ADR-007),
// версию <epoch>.<n>, наблюдателя по хэшам групп и захват записи (ADR-008).
// Пакет не импортирует index: хэши групп ему передаёт вызывающий.
package unitver

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// FormatV — версия формата значения записи, которую пишет этот бакенд (ADR-007, «Формат»).
const FormatV = 1

// KeyPrefix — начало ключей объектов внутри префикса configurator SharedKV.
const KeyPrefix = "units/"

// Key возвращает ключ записи объекта без префикса configurator (его добавляет ngp.KVCommit).
func Key(uid string) string { return KeyPrefix + uid }

// Hashes — хэши групп источников объекта; у детектора заполнена только Core (ADR-008).
// Пустая строка — группа не прочитана полностью: «неизвестно», а не «изменилось».
type Hashes struct {
	Core    string `json:"core,omitempty"`
	Device  string `json:"device,omitempty"`
	Channel string `json:"channel,omitempty"`
	Archive string `json:"archive,omitempty"`
}

// compare сверяет полные группы seen с записанными: changed — хэш полной группы отличается,
// filled — группы, которой в записи нет, а в seen она полная. merged — записанные хэши,
// поверх которых легли полные группы seen.
func compare(recorded, seen Hashes) (merged Hashes, changed, filled bool) {
	merged = recorded
	dst := (&merged).ptrs()
	src := (&seen).ptrs()
	for i := range dst {
		if *src[i] == "" {
			continue
		}
		switch {
		case *dst[i] == "":
			filled = true
		case *dst[i] != *src[i]:
			changed = true
		}
		*dst[i] = *src[i]
	}
	return merged, changed, filled
}

// Differs — хэш полной группы seen отличается от записанного в h: запись описывает другое содержимое.
// Группа, пустая с любой стороны, не сравнивается.
func (h Hashes) Differs(seen Hashes) bool {
	_, changed, _ := compare(h, seen)
	return changed
}

func (h *Hashes) ptrs() [4]*string { return [4]*string{&h.Core, &h.Device, &h.Channel, &h.Archive} }

// HashGroup — первые 16 hex SHA-256 от JSON полей группы (ADR-008, «Модель»).
// encoding/json сортирует ключи map, поэтому хэш не зависит от порядка полей.
func HashGroup(fields any) (string, error) {
	data, err := json.Marshal(fields)
	if err != nil {
		return "", fmt.Errorf("unitver: хэш группы: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:16], nil
}

// Pending — захват записи писателем (ADR-008, «Протокол записи», шаг 5).
type Pending struct {
	Owner    string    `json:"owner"`
	Expected int       `json:"expected"`
	Deadline time.Time `json:"deadline"`
}

// MarshalJSON опускает срок и ожидаемую версию у бессрочного захвата op/<id>.
func (p Pending) MarshalJSON() ([]byte, error) {
	var deadline *time.Time
	if !p.Deadline.IsZero() {
		deadline = &p.Deadline
	}
	return json.Marshal(struct {
		Owner    string     `json:"owner"`
		Expected int        `json:"expected,omitempty"`
		Deadline *time.Time `json:"deadline,omitempty"`
	}{Owner: p.Owner, Expected: p.Expected, Deadline: deadline})
}

// Record — запись версии объекта. Revision — ревизия ключа SharedKV, в значение не пишется.
// Unknown — значение с незнакомой v или не JSON: такую запись бакенд не трогает (ADR-007, «Формат»).
type Record struct {
	V       int
	Epoch   string
	N       int
	Hashes  Hashes
	Pending *Pending
	Props   map[string]any
	// Writer — owner писателя, записавшего последний итог; восстановление его очищает.
	// По нему писатель узнаёт свой итог, лёгший при EConflict, и не путает его с восстановлением.
	Writer   string
	Revision string
	Unknown  bool
}

// Version возвращает <epoch>.<n>; пустая строка — версию из записи прочитать нельзя
// (незнакомый формат без epoch и n — 502 на чтение и запись камеры, ADR-007).
func Version(r Record) string {
	if r.Epoch == "" || r.N < 1 {
		return ""
	}
	return r.Epoch + "." + strconv.Itoa(r.N)
}

// ParseVersion разбирает <epoch>.<n>. Нужна индексу, чтобы не принять меньший n той же epoch.
func ParseVersion(v string) (epoch string, n int, ok bool) {
	epoch, rest, found := strings.Cut(v, ".")
	if !found || epoch == "" {
		return "", 0, false
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 1 {
		return "", 0, false
	}
	return epoch, n, true
}

type wireRecord struct {
	V       int            `json:"v"`
	Epoch   string         `json:"epoch"`
	N       int            `json:"n"`
	Hashes  Hashes         `json:"hashes"`
	Pending *Pending       `json:"pending,omitempty"`
	Props   map[string]any `json:"props,omitempty"`
	Writer  string         `json:"writer,omitempty"`
}

func encode(r Record) ([]byte, error) {
	props := r.Props
	if len(props) == 0 {
		props = nil
	}
	return json.Marshal(wireRecord{V: FormatV, Epoch: r.Epoch, N: r.N, Hashes: r.Hashes, Pending: r.Pending, Props: props, Writer: r.Writer})
}

// decode разбирает значение записи. Незнакомая v или битое значение — Unknown;
// epoch и n такой записи читаются, если поля есть и подходящего типа.
func decode(value []byte, revision string) Record {
	var head struct {
		V     json.RawMessage `json:"v"`
		Epoch json.RawMessage `json:"epoch"`
		N     json.RawMessage `json:"n"`
	}
	if err := json.Unmarshal(value, &head); err != nil {
		return Record{Revision: revision, Unknown: true}
	}
	var v int
	if err := json.Unmarshal(head.V, &v); err == nil && v == FormatV {
		var w wireRecord
		if err := json.Unmarshal(value, &w); err == nil {
			return Record{V: w.V, Epoch: w.Epoch, N: w.N, Hashes: w.Hashes, Pending: w.Pending, Props: w.Props, Writer: w.Writer, Revision: revision}
		}
	}
	r := Record{V: v, Revision: revision, Unknown: true}
	_ = json.Unmarshal(head.Epoch, &r.Epoch)
	_ = json.Unmarshal(head.N, &r.N)
	return r
}

// NewRecord — запись объекта, которого ещё нет в SharedKV: текущий формат, новая эпоха, n=1, без ревизии.
// Её захватывает операция, чей шаг patch запишет итог версии (ПП-1 приёмки 3.1); захват создаёт ключ.
func NewRecord() (Record, error) {
	epoch, err := newEpoch()
	if err != nil {
		return Record{}, err
	}
	return Record{V: FormatV, Epoch: epoch, N: 1}, nil
}

func newEpoch() (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("unitver: epoch: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

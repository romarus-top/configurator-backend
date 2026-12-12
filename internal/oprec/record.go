// Пакет oprec хранит операции, ключи идемпотентности и историю откатов в SharedKV (ADR-009…ADR-011).
package oprec

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"configurator-backend/internal/problem"
	"configurator-backend/internal/unitver"
)

const (
	FormatV    = 1
	OpPrefix   = "ops/"
	IdemPrefix = "idem/"
	HistoryKey = "history"
)

// Lease — владелец исполнения и поколение аренды.
type Lease struct {
	Owner    string    `json:"owner"`
	Gen      int64     `json:"gen"`
	Deadline time.Time `json:"deadline"`
}

// Intent — отметка о вызове NGP с неизвестным исходом (ADR-010).
type Intent struct {
	Index  int       `json:"index"`
	Gen    int64     `json:"gen"`
	At     time.Time `json:"at"`
	Before []string  `json:"before,omitempty"`
}

// Undo — значения для отката и повтора шага.
type Undo struct {
	Before         json.RawMessage `json:"before,omitempty"`
	After          json.RawMessage `json:"after,omitempty"`
	CreatedVersion *string         `json:"createdVersion"`
	Reverted       bool            `json:"reverted"`
}

// Item — один шаг операции. Req не должен содержать секреты.
type Item struct {
	Index     int             `json:"index"`
	TargetID  string          `json:"targetId"`
	Action    string          `json:"action"`
	Req       json.RawMessage `json:"req"`
	State     string          `json:"state"`
	Code      *string         `json:"code"`
	Params    map[string]any  `json:"params"`
	Version   string          `json:"version"`
	CreatedID *string         `json:"createdId"`
	Row       *int            `json:"row,omitempty"`
	ParentRef *int            `json:"parentRef,omitempty"`
	Undo      Undo            `json:"undo"`
}

// Op — запись configurator/ops/<id>. Revision — ревизия ключа SharedKV, не поле JSON.
type Op struct {
	V               int                  `json:"v"`
	ID              string               `json:"id"`
	Actor           string               `json:"actor"`
	Single          bool                 `json:"single"`
	CreatedAt       time.Time            `json:"createdAt"`
	FinishedAt      *time.Time           `json:"finishedAt"`
	State           string               `json:"state"`
	RevertOf        *string              `json:"revertOf"`
	RetryOf         *string              `json:"retryOf"`
	RedoOf          *string              `json:"redoOf"`
	NoUndo          bool                 `json:"noUndo"`
	CancelRequested bool                 `json:"cancelRequested"`
	Lease           *Lease               `json:"lease,omitempty"`
	Next            int                  `json:"next"`
	Intent          *Intent              `json:"intent,omitempty"`
	Holds           map[string]time.Time `json:"holds,omitempty"`
	Items           []Item               `json:"items"`
	Pre             []Item               `json:"pre,omitempty"`
	// Origin — адрес клиента запроса, создавшего операцию: шаги идут позже и, возможно, на другом
	// экземпляре, а вызовы NGP должны нести x-ngp-request-origin-address (план 4, G1).
	Origin   string `json:"origin,omitempty"`
	Revision string `json:"-"`
}

// Idem — значение ключа идемпотентности. Key заполняет вызывающий через IdemKey.
type Idem struct {
	V        int       `json:"v"`
	Key      string    `json:"-"`
	OpID     string    `json:"opId"`
	Actor    string    `json:"actor"`
	BodyHash string    `json:"bodyHash"`
	At       time.Time `json:"at"`
	Wait     bool      `json:"wait,omitempty"`
}

// UnitUpdate — итог одной записи объекта для атомарного Step. Шаг пишет один объект (ADR-010).
type UnitUpdate struct {
	Record  unitver.Record
	Update  unitver.Update
	Release bool
}

// History — стопки отката и повтора. Top и Redo хранят самую свежую операцию в конце.
type History struct {
	V        int             `json:"v"`
	Top      []string        `json:"top"`
	Redo     []string        `json:"redo"`
	Reverted map[string]bool `json:"reverted,omitempty"`
	// Actors — автор каждой операции из Top и Redo: стопки отката и повтора у каждого пользователя
	// свои (Т13, ответ владельца контракта 105437Z), а Top и Redo общие и хранят только id.
	// Операция без автора в карте (запись до Т13) не своя ни для кого.
	Actors  map[string]string `json:"actors,omitempty"`
	Running string            `json:"running,omitempty"`
	// LastFinishedAt — когда какой-то экземпляр завершил последнюю операцию. Его пишет тот же Commit,
	// что завершает операцию (Finish, FinishSingle, откат, повтор), поэтому лишней записи нет.
	// По нему путь записи решает, ждать ли индекс при промахе (В-Г1, план С-ADR-024, раздел 10).
	LastFinishedAt *time.Time `json:"lastFinishedAt,omitempty"`
	Revision       string     `json:"-"`
}

// OpKey возвращает ключ операции без префикса configurator.
func OpKey(id string) string { return OpPrefix + id }

// IdemKey — первые 32 hex SHA-256 от actor и клиентского ключа (ADR-011).
func IdemKey(actor, key string) string {
	sum := sha256.Sum256([]byte(actor + "\n" + key))
	return hex.EncodeToString(sum[:])[:32]
}

// BodyHash — SHA-256 каноничного JSON всего тела, wait тоже (с 0.51.0, ../consolem/api/BACKEND.md:121); значения password и encryptionKey заменяются их хэшами.
// Для значения вне JSON возвращается пустая строка: такое тело не проходит проверку OperationRequest.
func BodyHash(req any) string {
	if raw, ok := req.(json.RawMessage); ok {
		var decoded any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return ""
		}
		req = decoded
	}
	data, err := json.Marshal(hashSecrets(req))
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hashSecrets(value any) any {
	switch value := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, item := range value {
			if key == "password" || key == "encryptionKey" {
				data, _ := json.Marshal(item)
				sum := sha256.Sum256(data)
				out[key] = hex.EncodeToString(sum[:])
				continue
			}
			out[key] = hashSecrets(item)
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = hashSecrets(item)
		}
		return out
	default:
		return value
	}
}

func notRevertible(reason string) *problem.Problem {
	p := problem.New(http.StatusConflict, problem.CodeNotRevertible, "Операцию нельзя откатить или повторить")
	p.Params = map[string]any{"reason": reason}
	return p
}

func decodeOp(value []byte, revision string) (Op, error) {
	var op Op
	if err := json.Unmarshal(value, &op); err != nil {
		return Op{}, fmt.Errorf("oprec: запись операции: %w", err)
	}
	if op.V != FormatV || op.ID == "" {
		return Op{}, fmt.Errorf("oprec: запись операции незнакомого формата")
	}
	op.Revision = revision
	return op, nil
}

func decodeHistory(value []byte, revision string) (History, error) {
	var history History
	if err := json.Unmarshal(value, &history); err != nil {
		return History{}, fmt.Errorf("oprec: история: %w", err)
	}
	if history.V != FormatV {
		return History{}, fmt.Errorf("oprec: история незнакомого формата")
	}
	history.Revision = revision
	return history, nil
}

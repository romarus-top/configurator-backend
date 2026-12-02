// Пакет archfetch заказывает дозапись и делит суточную квоту между экземплярами через SharedKV.
package archfetch

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/ngp"
)

var (
	ErrTo           = errors.New("конец периода должен быть позже начала")
	ErrNoPrimary    = errors.New("у камеры нет указанного основного архива")
	ErrOtherCluster = errors.New("архив принадлежит другому кластеру")
	ErrCAS          = errors.New("не удалось зарезервировать квоту после конфликтов SharedKV")
)

// NGP — вызовы топологии и дозаписи.
type NGP interface {
	ArchiveContexts(context.Context, string) ([]ngp.ArchiveContext, error)
	Replications(context.Context, string) ([]ngp.Replication, error)
	MakeBackup(context.Context, string, []ngp.BackupInterval) (ngp.BackupTask, error)
	History(context.Context, string, time.Time, time.Time) (ngp.History, error)
}

// KV — общая CAS-запись квоты пользователя.
type KV interface {
	KVGet(context.Context, []ngp.KVRecord, bool) ([]ngp.KVRecord, error)
	KVCommit(context.Context, []ngp.KVRecord) (ngp.KVCommitResult, error)
}

// Camera — камера и запрошенный внешний uid основного архива.
type Camera struct {
	UID          string
	AccessPoint  string
	ArchiveID    string
	Location     *time.Location
	OtherCluster bool
}

// Service не хранит квоту локально: все намерения находятся в SharedKV.
type Service struct {
	ngp      NGP
	kv       KV
	Now      func() time.Time
	Instance string
}

func New(client NGP, kv KV) *Service {
	return &Service{ngp: client, kv: kv, Now: time.Now, Instance: randomID()}
}

// Result — итог подачи суточных интервалов.
type Result struct {
	Accepted    int       `json:"accepted"`
	Refused     []Refusal `json:"refused"`
	EdgeOrdered *int      `json:"edgeOrdered,omitempty"`
}

type Refusal struct {
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
	Reason string    `json:"reason"`
}

type period struct {
	from time.Time
	to   time.Time
}

type intent struct {
	ID       string    `json:"id"`
	Camera   string    `json:"camera"`
	Archive  string    `json:"archive"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	State    string    `json:"state"`
	TaskID   string    `json:"taskId,omitempty"`
	At       time.Time `json:"at"`
	Instance string    `json:"instance"`
}

type quotaRecord struct {
	Day     string   `json:"day"`
	Intents []intent `json:"intents"`
}

type reservation struct {
	result Result
	new    []intent
}

const (
	stateReserved  = "reserved"
	stateSubmitted = "submitted"
	stateUnknown   = "unknown"
	stateRefused   = "refused"
	stateFilled    = "filled"
)

func quotaKey(user ngp.Session) string { return "fetch/" + user.UserID }

func (s *Service) location(camera Camera) *time.Location {
	if camera.Location != nil {
		return camera.Location
	}
	return time.Local
}

// Fetch делит период на части по 24 часа, резервирует максимум семь новых намерений и подаёт каждое отдельно.
func (s *Service) Fetch(ctx context.Context, user ngp.Session, camera Camera, from, to time.Time, edgeOnly bool) (Result, error) {
	if !from.Before(to) {
		return Result{}, ErrTo
	}
	if camera.OtherCluster {
		return Result{}, ErrOtherCluster
	}
	primary, err := s.primary(ctx, camera)
	if err != nil {
		return Result{}, err
	}
	if edgeOnly {
		ordered, err := s.orderEdge(ctx, primary, from, to)
		if err != nil {
			return Result{}, err
		}
		if ordered == nil {
			zero := 0
			ordered = &zero
		}
		return Result{Refused: []Refusal{}, EdgeOrdered: ordered}, nil
	}
	periods := splitDays(from, to)
	source, err := s.backupSource(ctx, camera.AccessPoint, primary.StorageUID)
	if err != nil {
		return Result{}, err
	}
	if source == "" {
		zero := 0
		result := Result{Refused: make([]Refusal, 0, len(periods)), EdgeOrdered: &zero}
		for _, part := range periods {
			result.Refused = append(result.Refused, Refusal{From: part.from, To: part.to, Reason: "no_source"})
		}
		return result, nil
	}
	reserved, err := s.reserve(ctx, user, camera, primary, periods)
	if err != nil {
		return Result{}, err
	}
	result := reserved.result
	if result.Refused == nil {
		result.Refused = []Refusal{}
	}
	for _, item := range reserved.new {
		state, reason, taskID := s.submit(ctx, source, item)
		if err := s.finish(ctx, user, item.ID, state, taskID); err != nil {
			return Result{}, err
		}
		switch state {
		case stateSubmitted:
			result.Accepted++
		case stateRefused:
			result.Refused = append(result.Refused, Refusal{From: item.From, To: item.To, Reason: reason})
		}
	}
	ordered, err := s.orderEdge(ctx, primary, from, to)
	if err != nil {
		return Result{}, err
	}
	result.EdgeOrdered = ordered
	return result, nil
}

func (s *Service) primary(ctx context.Context, camera Camera) (ngp.ArchiveContext, error) {
	contexts, err := s.ngp.ArchiveContexts(ctx, camera.AccessPoint)
	if err != nil {
		return ngp.ArchiveContext{}, err
	}
	for _, item := range contexts {
		if item.IsDefault && extid.FromNGP(item.StorageUID) == camera.ArchiveID {
			return item, nil
		}
	}
	return ngp.ArchiveContext{}, ErrNoPrimary
}

func (s *Service) backupSource(ctx context.Context, cameraAP, storageUID string) (string, error) {
	replications, err := s.ngp.Replications(ctx, cameraAP)
	if err != nil {
		return "", err
	}
	for _, item := range replications {
		if item.StorageUID == storageUID && item.BackupSource != "" {
			return item.BackupSource, nil
		}
	}
	return "", nil
}

func splitDays(from, to time.Time) []period {
	var result []period
	for start := from; start.Before(to); start = start.Add(24 * time.Hour) {
		result = append(result, period{from: start, to: minTime(to, start.Add(24*time.Hour))})
	}
	return result
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func (s *Service) read(ctx context.Context, user ngp.Session, camera Camera) (quotaRecord, string, error) {
	key := quotaKey(user)
	records, err := s.kv.KVGet(ctx, []ngp.KVRecord{{Key: key}}, false)
	if err != nil {
		return quotaRecord{}, "", err
	}
	record := quotaRecord{Day: s.Now().In(s.location(camera)).Format("2006-01-02")}
	if len(records) == 0 || records[0].Revision == "" {
		// NGP возвращает отсутствующий ключ без ревизии и значения.
		return record, "", nil
	}
	if records[0].Key != key {
		return quotaRecord{}, "", fmt.Errorf("archfetch: SharedKV вернул чужой ключ")
	}
	var stored quotaRecord
	if err := json.Unmarshal(records[0].Value, &stored); err != nil {
		return quotaRecord{}, "", fmt.Errorf("archfetch: запись квоты: %w", err)
	}
	if stored.Day == record.Day {
		record = stored
	}
	return record, records[0].Revision, nil
}

func (s *Service) reserve(ctx context.Context, user ngp.Session, camera Camera, primary ngp.ArchiveContext, periods []period) (reservation, error) {
	for attempt := 0; attempt < 32; attempt++ {
		record, revision, err := s.read(ctx, user, camera)
		if err != nil {
			return reservation{}, err
		}
		dirty := s.resolveIntents(ctx, &record, primary)
		result := Result{Refused: []Refusal{}}
		var added []intent
		used := 0
		for _, item := range record.Intents {
			if occupiesQuota(item.State) {
				used++
			}
		}
		for _, part := range periods {
			duplicate := false
			for _, item := range record.Intents {
				if sameIntent(item, camera, part) && (item.State == stateSubmitted || item.State == stateUnknown || item.State == stateFilled) {
					result.Accepted++
					duplicate = true
					break
				}
			}
			if duplicate {
				continue
			}
			if used >= 7 {
				result.Refused = append(result.Refused, Refusal{From: part.from, To: part.to, Reason: "per_person"})
				continue
			}
			item := intent{
				ID: randomID(), Camera: camera.UID, Archive: camera.ArchiveID, From: part.from, To: part.to,
				State: stateReserved, At: s.Now().UTC(), Instance: s.Instance,
			}
			record.Intents = append(record.Intents, item)
			added = append(added, item)
			used++
			dirty = true
		}
		if !dirty {
			return reservation{result: result}, nil
		}
		value, err := json.Marshal(record)
		if err != nil {
			return reservation{}, err
		}
		committed, err := s.kv.KVCommit(ctx, []ngp.KVRecord{{Key: quotaKey(user), Revision: revision, Value: value}})
		if err != nil {
			return reservation{}, err
		}
		if committed.Conflict {
			continue
		}
		return reservation{result: result, new: added}, nil
	}
	return reservation{}, ErrCAS
}

func sameIntent(item intent, camera Camera, part period) bool {
	return item.Camera == camera.UID && item.Archive == camera.ArchiveID && item.From.Equal(part.from) && item.To.Equal(part.to)
}

func occupiesQuota(state string) bool {
	return state == stateReserved || state == stateSubmitted || state == stateUnknown || state == stateFilled
}

func (s *Service) resolveIntents(ctx context.Context, record *quotaRecord, primary ngp.ArchiveContext) bool {
	changed := false
	for i := range record.Intents {
		item := &record.Intents[i]
		if item.State == stateReserved && s.Now().Sub(item.At) > 35*time.Second {
			item.State = stateUnknown
			changed = true
		}
		if item.State != stateUnknown || len(primary.Sources) == 0 {
			continue
		}
		if s.historyCovers(ctx, primary.Sources[0].AccessPoint, item.From, item.To) {
			item.State = stateFilled
			changed = true
		}
	}
	return changed
}

func (s *Service) historyCovers(ctx context.Context, source string, from, to time.Time) bool {
	history, err := s.ngp.History(ctx, source, from, to)
	if err != nil || history.Result != "FULL" {
		return false
	}
	intervals := append([]ngp.HistoryInterval(nil), history.Intervals...)
	sort.Slice(intervals, func(i, j int) bool { return intervals[i].Begin.Before(intervals[j].Begin) })
	cursor := from
	for _, interval := range intervals {
		if interval.Begin.After(cursor) || !interval.End.After(cursor) {
			continue
		}
		cursor = minTime(interval.End, to)
		if !cursor.Before(to) {
			return true
		}
	}
	return false
}

func (s *Service) submit(ctx context.Context, source string, item intent) (state, reason, taskID string) {
	if source == "" {
		return stateRefused, "no_source", ""
	}
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	task, err := s.ngp.MakeBackup(callCtx, source, []ngp.BackupInterval{{Begin: item.From, End: item.To}})
	if err == nil {
		return stateSubmitted, "", task.TaskID
	}
	if isUnknownBackupOutcome(err) {
		return stateUnknown, "", ""
	}
	return stateRefused, status.Code(err).String(), ""
}

func isUnknownBackupOutcome(err error) bool {
	if errors.Is(err, ngp.ErrUnknownOutcome) {
		return true
	}
	switch status.Code(err) {
	case codes.DeadlineExceeded, codes.Canceled:
		return true
	case codes.Unavailable:
		return !strings.Contains(err.Error(), "Can't resolve reference")
	default:
		return false
	}
}

func (s *Service) finish(ctx context.Context, user ngp.Session, id, state, taskID string) error {
	for attempt := 0; attempt < 32; attempt++ {
		key := quotaKey(user)
		records, err := s.kv.KVGet(ctx, []ngp.KVRecord{{Key: key}}, false)
		if err != nil {
			return err
		}
		if len(records) == 0 {
			return fmt.Errorf("archfetch: намерение %s потеряно", id)
		}
		var record quotaRecord
		if err := json.Unmarshal(records[0].Value, &record); err != nil {
			return err
		}
		found := false
		for i := range record.Intents {
			if record.Intents[i].ID == id {
				record.Intents[i].State = state
				record.Intents[i].TaskID = taskID
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("archfetch: намерение %s потеряно", id)
		}
		value, err := json.Marshal(record)
		if err != nil {
			return err
		}
		committed, err := s.kv.KVCommit(ctx, []ngp.KVRecord{{Key: key, Revision: records[0].Revision, Value: value}})
		if err != nil {
			return err
		}
		if !committed.Conflict {
			return nil
		}
	}
	return ErrCAS
}

func randomID() string {
	var value [12]byte
	if _, err := rand.Read(value[:]); err == nil {
		return hex.EncodeToString(value[:])
	}
	return fmt.Sprintf("%d", time.Now().UnixNano())
}

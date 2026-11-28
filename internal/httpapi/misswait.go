package httpapi

import (
	"context"
	"log/slog"
	"time"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/oprec"
)

// DefaultMissWait — сколько путь записи ждёт объекты запроса в индексе (ADR-024, ответ владельца на вопрос 5).
const DefaultMissWait = time.Second

// recentWriteWindow — запись «недавняя», если операция кончилась не раньше стольких секунд назад (В-Г1).
const recentWriteWindow = 2 * time.Second

// indexAwaiter — источник индекса, который умеет ждать объекты в индексе (cachedIndexSource).
type indexAwaiter interface {
	// AwaitIndex ждёт до max, пока в общем индексе появятся все uids, и отдаёт его суженным
	// видимостью сеанса, как Index.
	AwaitIndex(ctx context.Context, session ngp.Session, uids []string, max time.Duration) (*index.Index, error)
}

// MissWaiter — ожидание индекса при промахе на пути записи (ADR-024, план С-ADR-024, раздел 2.2).
// Экземпляр узнаёт о чужой записи только из события NGP. Если проверка записи не нашла объект,
// созданный мгновение назад на другом экземпляре, MissWaiter ждёт, пока он появится в индексе,
// а не пересобирает индекс (вопросы 4 и 5 владельца). Ждёт, только если за recentWriteWindow
// какой-то экземпляр завершил операцию (В-Г1): иначе опечатка в ссылке стоила бы MissWait.
// nil или Wait <= 0 — не ждать.
type MissWaiter struct {
	Wait    time.Duration
	Records *oprec.Store
	KV      oprec.KV
	Now     func() time.Time
}

// Await возвращает индекс, в котором есть все uids, или idx как был. waited — индекс дождались
// (или ждали до срока): проверку нужно повторить по новому индексу.
func (m *MissWaiter) Await(ctx context.Context, src IndexSource, session ngp.Session, idx *index.Index, uids []string) (_ *index.Index, waited bool) {
	if m == nil || m.Wait <= 0 || idx == nil {
		return idx, false
	}
	missing := absent(idx, uids)
	if len(missing) == 0 {
		return idx, false
	}
	awaiter, ok := src.(indexAwaiter)
	if !ok || m.Records == nil || m.KV == nil {
		return idx, false
	}
	now := time.Now
	if m.Now != nil {
		now = m.Now
	}
	recent, err := m.Records.RecentWrite(ctx, m.KV, now(), recentWriteWindow)
	if err != nil {
		slog.Warn("не прочитан признак недавней записи: промах индекса без ожидания", "error", err)
		return idx, false
	}
	if !recent {
		return idx, false
	}
	start := time.Now()
	next, err := awaiter.AwaitIndex(ctx, session, missing, m.Wait)
	if err != nil || next == nil {
		return idx, false
	}
	slog.Info("промах индекса на пути записи: ждали события", "missing", missing, "found", len(absent(next, missing)) == 0,
		"wait_ms", time.Since(start).Milliseconds())
	return next, true
}

// absent — uids, которых нет в индексе (без фильтра видимости); пустые строки пропускаются.
func absent(idx *index.Index, uids []string) []string {
	var missing []string
	for _, uid := range uids {
		if uid != "" && !idx.Has(uid) {
			missing = append(missing, uid)
		}
	}
	return missing
}

// AwaitIndex — indexAwaiter: ожидание по кэшу (index.Cache.Await), без построения.
func (s *cachedIndexSource) AwaitIndex(ctx context.Context, session ngp.Session, uids []string, max time.Duration) (*index.Index, error) {
	key := index.Key{Generation: standGeneration(ctx)}
	idx := s.cache.Await(ctx, key, func(idx *index.Index) bool { return len(absent(idx, uids)) == 0 }, max)
	if idx == nil {
		return s.Index(ctx, session)
	}
	if s.visibility == nil {
		return idx, nil
	}
	visible, err := s.visibility.For(ctx, session)
	if err != nil {
		return nil, err
	}
	return idx.For(visible), nil
}

// missRecorder — индекс для unitcreate.Check, который запоминает uid, не найденные проверкой.
type missRecorder struct {
	*index.Index
	missing []string
}

func (m *missRecorder) Get(uid string) (index.Entry, error) {
	entry, err := m.Index.Get(uid)
	if err != nil {
		m.missing = append(m.missing, uid)
	}
	return entry, err
}

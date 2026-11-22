package live

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

// RefreshFunc читает свежие камеры uids для точечного перечитывания (план «Большой домен», 3.3; БД-4)
// от имени сеанса наблюдателя — системного аккаунта. Результат применяется к актуальному индексу
// внутри Store.Update (index.(*Index).PatchCameras).
type RefreshFunc func(ctx context.Context, session ngp.Session, idx *index.Index, uids []string) (index.CameraRefresh, error)

// Попытки точечного перечитывания: три попытки с отступлением, затем пересборка (раздел 3.3).
const (
	refreshAttempts = 3
	refreshBackoff  = 200 * time.Millisecond
	// refreshTimeout — срок одной попытки: зависшее чтение нескольких камер не держит наблюдателя
	// сроком пересборки (минуты), а уходит в повтор и пересборку.
	refreshTimeout = 10 * time.Second
)

// indexedTypes — типы пакетов NGP, из которых индекс строит записи (internal/index/load.go).
// Событие пакета другого типа, которого индекс не знает по имени, не перечитывается (В-37в).
var indexedTypes = map[string]bool{
	"DeviceIpint": true, "VideoChannel": true, "Streaming": true, "PrivacyMask": true,
	"MultimediaStorage": true, "ArchiveVolume": true, "ArchiveContext": true, "AVDetector": true,
}

// Stats — счётчики точечного пути наблюдателей (ADR-012: метрика событий вне таблицы и расхождений).
type Stats struct {
	// Ignored — события вне таблицы 3.3: не перечитаны и не вызвали пересборку.
	Ignored int64
	// Skipped — события пакета с etag, совпавшим с индексом (отклик на свою запись, дубль).
	Skipped int64
	// Refreshed — удачные точечные перечитывания.
	Refreshed int64
	// Fallbacks — точечные перечитывания, после трёх неудач отданные пересборке.
	Fallbacks int64
	// Drift — сверки раз в 10 мин, нашедшие расхождение с индексом.
	Drift int64
}

type stats struct{ ignored, skipped, refreshed, fallbacks, drift atomic.Int64 }

// Stats отдаёт счётчики точечного пути всех наблюдателей.
func (m *Manager) Stats() Stats {
	return Stats{
		Ignored: m.stats.ignored.Load(), Skipped: m.stats.skipped.Load(), Refreshed: m.stats.refreshed.Load(),
		Fallbacks: m.stats.fallbacks.Load(), Drift: m.stats.drift.Load(),
	}
}

// refreshPlan — что сделать с пачкой событий конфигурации и топологии.
type refreshPlan struct {
	rebuild bool
	cameras []string
}

// classify раскладывает пачку событий по таблице 3.3. Точечно перечитываются камеры: CameraChangedEvent
// CHANGED известной камеры и ConfigChangedEvent CHANGED пакета DeviceIpint с камерами в индексе.
// Пакет с etag, равным индексному, пропускается вместе с событиями камер этого устройства в пачке.
// События вне таблицы (пакет неизвестного индексу имени и типа вне indexedTypes, общий пакет не групп)
// только считаются и пишутся в лог. Остальные известные события — пересборка, как до БД-4.
func (w *watcher) classify(idx *index.Index, events []ngp.Event) refreshPlan {
	var plan refreshPlan
	cameras := map[string]bool{}
	var cameraEvents []string
	skippedDevices := map[string]bool{}
	device := idx.Device
	for _, ev := range events {
		switch ev.Source {
		case ngp.SourceCamera:
			entry, ok := idx.ByNGP(ev.Name)
			if ev.Action != ngp.ActionChanged || !ok || entry.Kind != "camera" {
				plan.rebuild = true
				continue
			}
			cameraEvents = append(cameraEvents, entry.UID)
		case ngp.SourceConfig:
			if ev.Action == ngp.ActionChanged {
				if d, ok := device(ev.Name); ok {
					if ev.Etag != "" && ev.Etag == d.ETag {
						skippedDevices[ev.Name] = true
						w.m.stats.skipped.Add(1)
						continue
					}
					for _, uid := range d.Cameras {
						cameras[uid] = true
					}
					continue
				}
			}
			if _, known := idx.ByNGP(ev.Name); !known && ev.Type != "" && !indexedTypes[ev.Type] {
				w.ignore(ev)
				continue
			}
			plan.rebuild = true
		case ngp.SourceShared:
			// Папки — пакеты groups/Group.* и relations/Relation.* (../ngp.axxon/BL/NativeBL/GroupsProvider.cpp:105-123).
			if !strings.HasPrefix(ev.Name, "groups/") && !strings.HasPrefix(ev.Name, "relations/") {
				w.ignore(ev)
				continue
			}
			plan.rebuild = true
		default:
			plan.rebuild = true
		}
	}
	if plan.rebuild {
		return refreshPlan{rebuild: true}
	}
	skippedCameras := map[string]bool{}
	for uid := range skippedDevices {
		d, _ := device(uid)
		for _, camera := range d.Cameras {
			skippedCameras[camera] = true
		}
	}
	for _, uid := range cameraEvents {
		if skippedCameras[uid] && !cameras[uid] {
			w.m.stats.skipped.Add(1)
			continue
		}
		cameras[uid] = true
	}
	plan.cameras = slices.Sorted(maps.Keys(cameras))
	return plan
}

func (w *watcher) ignore(ev ngp.Event) {
	w.m.stats.ignored.Add(1)
	w.log.Info("живой индекс: событие вне таблицы точечного перечитывания пропущено",
		"source", ev.Source, "name", ev.Name, "type", ev.Type, "action", ev.Action)
}

// errRefreshPatch — точечная правка не применилась к индексу: повтор не поможет, нужна пересборка.
var errRefreshPatch = errors.New("точечная правка не применилась")

// refresh перечитывает камеры uids и подставляет их в индекс одной правкой.
func (w *watcher) refresh(ctx context.Context, uids []string) error {
	o := w.m.o
	started := o.Clock.Now()
	current := o.Store.Current(w.key)
	if current == nil {
		return index.ErrGone
	}
	ctx, cancel := context.WithTimeout(ctx, min(refreshTimeout, o.RebuildTimeout))
	defer cancel()
	read, err := o.Refresh(ctx, w.currentSession(), current, uids)
	if err != nil {
		return err
	}
	_, _, changes, err := o.Store.Edit(w.key, func(idx *index.Index) (*index.Index, []index.Change, error) {
		return idx.PatchCameras(read)
	})
	switch {
	case errors.Is(err, index.ErrGone):
		return err
	case err != nil:
		return errors.Join(errRefreshPatch, err)
	}
	// Счёт — до публикации: получатель потока видит изменение и уже засчитанное перечитывание.
	w.m.stats.refreshed.Add(1)
	w.log.Info("живой индекс: точечное перечитывание", "cameras", len(uids), "duration", o.Clock.Now().Sub(started), "changes", len(changes))
	w.publish(changes)
	return nil
}

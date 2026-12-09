package live

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
)

// RefreshFunc читает камеры и хранилища из плана пачки для точечного перечитывания
// (план «Большой домен», 3.3; БД-4) от имени сеанса наблюдателя — системного аккаунта.
// Результат применяется к актуальному индексу внутри Store.Edit через index.(*Index).PatchRefresh.
type RefreshFunc func(ctx context.Context, session ngp.Session, idx *index.Index, req index.RefreshRequest) (index.Refresh, error)

// Попытки точечного перечитывания: три попытки с отступлением, затем пересборка (раздел 3.3).
const (
	refreshAttempts = 3
	refreshBackoff  = 200 * time.Millisecond
	// refreshTimeout ограничивает одну попытку, чтобы чтение не держало наблюдателя сроком пересборки.
	refreshTimeout = 10 * time.Second
)

// indexedTypes — типы пакетов NGP, из которых индекс строит записи (internal/index/load.go).
// Неизвестный пакет другого типа не перечитывается (В-37в).
var indexedTypes = map[string]bool{
	"DeviceIpint": true, "VideoChannel": true, "Streaming": true, "PrivacyMask": true,
	"MultimediaStorage": true, "ArchiveVolume": true, "ArchiveContext": true, "AVDetector": true,
}

// Stats — счётчики точечного пути наблюдателей (ADR-012).
type Stats struct {
	// Ignored — события вне таблицы 3.3: не перечитаны и не вызвали пересборку.
	Ignored int64
	// Skipped — события с etag, совпавшим с индексом, и парные события CHANGED.
	Skipped int64
	// Refreshed — удачные точечные перечитывания.
	Refreshed int64
	// Fallbacks — пачки, после неудач отданные пересборке.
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

// refreshPlan — чтение и удаления одной пачки либо признак полной пересборки.
// domainConfigPackage — пакет SharedConfig, в котором NGP хранит display_name домена.
const domainConfigPackage = "DOMAIN/COMMON.CFG"

type refreshPlan struct {
	rebuild    bool
	request    index.RefreshRequest
	components []string
}

// classify раскладывает пачку по таблице 3.3: камеры, хранилища, детекторы и папки идут точечно.
// Полная пересборка остаётся для неизвестных типов и компонентов, которым нельзя найти камеру.
func (w *watcher) classify(idx *index.Index, events []ngp.Event) refreshPlan {
	var plan refreshPlan
	events = w.dropEmbeddedArchiveEvents(events)
	cameras := map[string]bool{}
	addedCameras := map[string]bool{}
	removedCameras := map[string]bool{}
	addedDevices := map[string]index.RefreshDevice{}
	removedDevices := map[string]bool{}
	detectorPackages := map[string]bool{}
	membershipGroups := map[string]bool{}
	groupConfig := false
	domainName := false
	storages := map[string]index.RefreshStorage{}
	removedStorages := map[string]bool{}
	var cameraEvents []string
	skippedDevices := map[string]bool{}
	device := idx.Device

	storageKey := func(storage index.RefreshStorage) string {
		if storage.UID != "" {
			return storage.UID
		}
		return storage.AccessPoint
	}
	for _, ev := range events {
		switch ev.Source {
		case ngp.SourceCamera:
			entry, known := idx.ByNGP(ev.Name)
			switch {
			case ev.Action == ngp.ActionChanged && known && entry.Kind == "camera":
				cameraEvents = append(cameraEvents, entry.UID)
			case ev.Action == ngp.ActionAdded && (!known || entry.Kind == "camera"):
				if known {
					cameraEvents = append(cameraEvents, entry.UID)
				} else {
					addedCameras[ev.Name] = true
				}
			case ev.Action == ngp.ActionRemoved && known && entry.Kind == "camera":
				removedCameras[entry.UID] = true
			case ev.Action == ngp.ActionRemoved && !known:
				w.ignore(ev)
				continue
			default:
				plan.rebuild = true
			}
		case ngp.SourceConfig:
			packetType := ev.Type
			if packetType == "" {
				if _, ok := device(ev.Name); ok {
					packetType = "DeviceIpint"
				} else if _, ok := idx.StorageByUID(ev.Name); ok {
					packetType = "MultimediaStorage"
				} else if entry, ok := idx.ByNGP(ev.Name); ok && entry.Kind == "det" {
					packetType = "AVDetector"
				}
			}
			if packetType == "MultimediaStorage" {
				continue
			}
			switch packetType {
			case "DeviceIpint":
				d, known := device(ev.Name)
				switch ev.Action {
				case ngp.ActionChanged:
					if known {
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
				case ngp.ActionAdded:
					if known {
						for _, uid := range d.Cameras {
							cameras[uid] = true
						}
					} else {
						addedDevices[ev.Name] = index.RefreshDevice{UID: ev.Name, NodeUID: ev.Node}
					}
					continue
				case ngp.ActionRemoved:
					if known {
						removedDevices[ev.Name] = true
					}
					continue
				}
			case "AVDetector":
				entry, known := idx.ByNGP(ev.Name)
				if known && entry.Kind == "det" && ev.Action == ngp.ActionRemoved &&
					(removedCameras[entry.ParentID] || cameraRemovedByDevice(idx, entry.ParentID, removedDevices)) {
					continue
				}
				switch {
				case known && entry.Kind == "det" && (ev.Action == ngp.ActionChanged || ev.Action == ngp.ActionRemoved):
					cameras[entry.ParentID] = true
					if ev.Action == ngp.ActionRemoved {
						// Камеры, что пишут по детектору, теряют его из recordDetectorIds с ростом версии
						// (К2; эталон ../consolem/api/server.js:1388-1390): точечный путь перечитывает и их.
						for _, uid := range idx.CamerasRecording(entry.UID) {
							cameras[uid] = true
						}
						camera, _ := idx.Get(entry.ParentID)
						for _, archiveUID := range camera.Archives {
							archiveEntry, archiveErr := idx.Get(archiveUID)
							if archiveErr != nil {
								continue
							}
							if archive, ok := idx.StorageByUID(archiveEntry.NGPUID); ok {
								storages[archive.NGPUID] = index.RefreshStorage{UID: archive.NGPUID, NodeUID: archive.NodeUID}
							}
						}
					}
					continue
				case !known && ev.Action == ngp.ActionAdded:
					detectorPackages[ev.Name] = true
					continue
				}
			}
			if _, known := idx.ByNGP(ev.Name); !known && ev.Type != "" && !indexedTypes[ev.Type] {
				w.ignore(ev)
				continue
			}
			plan.rebuild = true
		case ngp.SourceArchive:
			continue
		case ngp.SourceComponent:
			plan.components = append(plan.components, ev.Name)
		case ngp.SourceShared:
			// Имя домена — пакет DOMAIN/COMMON.CFG (стенд-3.1-пробы.md, раздел 7; ПП-3 приёмки 3.1).
			if ev.Name == domainConfigPackage {
				domainName = true
				continue
			}
			// Папки — пакеты groups/Group.* и relations/Relation.* (../ngp.axxon/BL/NativeBL/GroupsProvider.cpp:105-123).
			if !strings.HasPrefix(ev.Name, "groups/") && !strings.HasPrefix(ev.Name, "relations/") {
				w.ignore(ev)
				continue
			}
			groupConfig = true
		case ngp.SourceMembership:
			membershipGroups[ev.Name] = true
		default:
			plan.rebuild = true
		}
	}
	if plan.rebuild {
		return refreshPlan{rebuild: true}
	}
	if w.classifyStorages(idx, events, storages, removedStorages) {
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
	for _, component := range plan.components {
		entry, known := idx.ByComponent(component)
		if known {
			if entry.Kind != "stream" && entry.Kind != "det" {
				if len(storages) > 0 {
					continue
				}
				return refreshPlan{rebuild: true}
			}
			if removedCameras[entry.ParentID] || cameraRemovedByDevice(idx, entry.ParentID, removedDevices) {
				continue
			}
			cameras[entry.ParentID] = true
			continue
		}
		// Неизвестный компонент разрешается через GetCamerasByComponents либо покрывается новой камерой пачки.
	}

	plan.request = index.RefreshRequest{
		Cameras: slices.Sorted(maps.Keys(cameras)), AddedCameras: slices.Sorted(maps.Keys(addedCameras)),
		RemovedCameras: slices.Sorted(maps.Keys(removedCameras)), RemovedDevices: slices.Sorted(maps.Keys(removedDevices)),
		RemovedStorages: slices.Sorted(maps.Keys(removedStorages)), Components: slices.Clone(plan.components),
		DetectorPackages: slices.Sorted(maps.Keys(detectorPackages)),
		GroupConfig:      groupConfig, MembershipGroups: slices.Sorted(maps.Keys(membershipGroups)),
		DomainName: domainName,
	}
	for _, device := range addedDevices {
		plan.request.AddedDevices = append(plan.request.AddedDevices, device)
	}
	slices.SortFunc(plan.request.AddedDevices, func(a, b index.RefreshDevice) int { return strings.Compare(a.UID, b.UID) })
	for _, storage := range storages {
		if removedStorages[storage.UID] {
			continue
		}
		plan.request.Storages = append(plan.request.Storages, storage)
	}
	slices.SortFunc(plan.request.Storages, func(a, b index.RefreshStorage) int { return strings.Compare(storageKey(a), storageKey(b)) })
	return plan
}

// classifyStorages дважды проходит события: сначала группирует Config и Archive по uid,
// затем применяет etag и выбирает одно чтение. Пакет в пачке даёт чтение по uid.
func (w *watcher) classifyStorages(idx *index.Index, events []ngp.Event, storages map[string]index.RefreshStorage, removed map[string]bool) bool {
	type group struct {
		config  *ngp.Event
		archive []ngp.Event
		info    index.StorageInfo
		known   bool
	}
	groups := map[string]group{}
	for n := range events {
		ev := events[n]
		switch ev.Source {
		case ngp.SourceConfig:
			info, known := idx.StorageByUID(ev.Name)
			if ev.Type != "MultimediaStorage" && !(ev.Type == "" && known) {
				continue
			}
			g := groups[ev.Name]
			evCopy := ev
			g.config, g.info, g.known = &evCopy, info, known
			groups[ev.Name] = g
		case ngp.SourceArchive:
			info, known := idx.StorageByAccessPoint(ev.Name)
			uid := ev.Name
			if known {
				uid = info.NGPUID
			}
			g := groups[uid]
			g.archive = append(g.archive, ev)
			g.info, g.known = info, known
			groups[uid] = g
		}
	}
	for _, uid := range slices.Sorted(maps.Keys(groups)) {
		g := groups[uid]
		skipChanged := false
		if g.config != nil {
			ev := *g.config
			switch ev.Action {
			case ngp.ActionChanged:
				if g.known && ev.Etag != "" && ev.Etag == g.info.ETag {
					w.m.stats.skipped.Add(1)
					skipChanged = true
				} else {
					storages[uid] = index.RefreshStorage{UID: uid, NodeUID: ev.Node}
				}
			case ngp.ActionAdded:
				storages[uid] = index.RefreshStorage{UID: uid, NodeUID: ev.Node, Added: true}
			case ngp.ActionRemoved:
				if g.known {
					removed[uid] = true
					delete(storages, uid)
				}
			default:
				return true
			}
			if !skipChanged {
				continue
			}
		}
		for _, ev := range g.archive {
			if ev.Action == ngp.ActionChanged && skipChanged {
				w.m.stats.skipped.Add(1)
				continue
			}
			switch ev.Action {
			case ngp.ActionChanged, ngp.ActionAdded:
				if _, exists := storages[uid]; !exists {
					storages[uid] = index.RefreshStorage{AccessPoint: ev.Name, Added: ev.Action == ngp.ActionAdded, ByAccessPoint: true}
				}
			case ngp.ActionRemoved:
				if g.known {
					removed[uid] = true
					delete(storages, uid)
				}
			default:
				return true
			}
		}
	}
	return false
}

// dropEmbeddedArchiveEvents пропускает события архива и компонента по точке встроенного архива
// устройства …/DeviceIpint.N/MultimediaStorage.M (Е3-1). Индекс встроенных хранилищ не показывает (В-Е1),
// а GetCamerasByComponents по такой точке отвечает not_found, и чтение пачки уходило в пересборку
// (docs/dev-notes/работа/stand_e3_edgecomp.out.txt:2-5). Камеру и пакет устройства той же правки
// покрывают CameraChangedEvent и ConfigChangedEvent (Е1-7, docs/dev-notes/стенд-проверки-находки.md).
func (w *watcher) dropEmbeddedArchiveEvents(events []ngp.Event) []ngp.Event {
	var out []ngp.Event
	for n, ev := range events {
		if (ev.Source == ngp.SourceArchive || ev.Source == ngp.SourceComponent) && embeddedArchiveAP(ev.Name) {
			if out == nil {
				out = slices.Clone(events[:n])
			}
			w.ignore(ev)
			continue
		}
		if out != nil {
			out = append(out, ev)
		}
	}
	if out == nil {
		return events
	}
	return out
}

// embeddedArchiveAP — точка доступа встроенного архива: последний сегмент MultimediaStorage.<id>
// прямо под DeviceIpint.<n> (стенд: docs/dev-notes/работа/stand_edge.out.txt:24-30).
func embeddedArchiveAP(accessPoint string) bool {
	parent, last, ok := cutLast(accessPoint)
	if !ok || !strings.HasPrefix(last, "MultimediaStorage.") || len(last) == len("MultimediaStorage.") {
		return false
	}
	_, device, ok := cutLast(parent)
	return ok && strings.HasPrefix(device, "DeviceIpint.")
}

func cutLast(s string) (head, tail string, ok bool) {
	i := strings.LastIndex(s, "/")
	if i < 0 {
		return "", "", false
	}
	return s[:i], s[i+1:], true
}

// cameraRemovedByDevice проверяет по карте устройства, удаляется ли камера вместе с его пакетом.
func cameraRemovedByDevice(idx *index.Index, uid string, devices map[string]bool) bool {
	for device := range devices {
		if info, ok := idx.Device(device); ok && slices.Contains(info.Cameras, uid) {
			return true
		}
	}
	return false
}

// refreshRequestEmpty отличает пустую пачку после пропусков от работы для точечного пути.
func refreshRequestEmpty(req index.RefreshRequest) bool {
	return len(req.Cameras)+len(req.AddedCameras)+len(req.AddedDevices)+len(req.RemovedCameras)+
		len(req.RemovedDevices)+len(req.Storages)+len(req.RemovedStorages)+len(req.DetectorPackages)+len(req.Components)+
		len(req.MembershipGroups) == 0 && !req.GroupConfig && !req.DomainName
}

// mergeRefreshRequests объединяет новую пачку с ожидающей повтор, чтобы не потерять события.
func mergeRefreshRequests(a, b index.RefreshRequest) index.RefreshRequest {
	return index.RefreshRequest{
		Cameras: mergeSorted(a.Cameras, b.Cameras), AddedCameras: mergeSorted(a.AddedCameras, b.AddedCameras),
		RemovedCameras: mergeSorted(a.RemovedCameras, b.RemovedCameras), RemovedDevices: mergeSorted(a.RemovedDevices, b.RemovedDevices),
		RemovedStorages: mergeSorted(a.RemovedStorages, b.RemovedStorages), Components: mergeSorted(a.Components, b.Components),
		DetectorPackages: mergeSorted(a.DetectorPackages, b.DetectorPackages),
		GroupConfig:      a.GroupConfig || b.GroupConfig, MembershipGroups: mergeSorted(a.MembershipGroups, b.MembershipGroups),
		DomainName:   a.DomainName || b.DomainName,
		AddedDevices: mergeRefreshDevices(a.AddedDevices, b.AddedDevices), Storages: mergeRefreshStorages(a.Storages, b.Storages),
	}
}

func mergeRefreshDevices(a, b []index.RefreshDevice) []index.RefreshDevice {
	out := map[string]index.RefreshDevice{}
	for _, item := range append(slices.Clone(a), b...) {
		out[item.UID] = item
	}
	return slices.SortedFunc(maps.Values(out), func(a, b index.RefreshDevice) int { return strings.Compare(a.UID, b.UID) })
}

func mergeRefreshStorages(a, b []index.RefreshStorage) []index.RefreshStorage {
	out := map[string]index.RefreshStorage{}
	for _, item := range append(slices.Clone(a), b...) {
		key := item.UID
		if key == "" {
			key = item.AccessPoint
		}
		out[key] = item
	}
	return slices.SortedFunc(maps.Values(out), func(a, b index.RefreshStorage) int {
		return strings.Compare(a.UID+a.AccessPoint, b.UID+b.AccessPoint)
	})
}

func (w *watcher) ignore(ev ngp.Event) {
	w.m.stats.ignored.Add(1)
	w.log.Info("живой индекс: событие вне таблицы точечного перечитывания пропущено",
		"source", ev.Source, "name", ev.Name, "type", ev.Type, "action", ev.Action)
}

// errRefreshPatch — правка не легла на актуальный индекс: повтор не поможет, нужна пересборка.
var errRefreshPatch = errors.New("точечная правка не применилась")

// refresh читает план вне Store.Edit и применяет его одной правкой к актуальному индексу.
func (w *watcher) refresh(ctx context.Context, req index.RefreshRequest) error {
	o := w.m.o
	started := o.Clock.Now()
	current := o.Store.Current(w.key)
	if current == nil {
		return index.ErrGone
	}
	ctx, cancel := context.WithTimeout(ctx, min(refreshTimeout, o.RebuildTimeout))
	defer cancel()
	read, err := o.Refresh(ctx, w.currentSession(), current, req)
	if err != nil {
		return err
	}
	_, _, changes, err := o.Store.Edit(w.key, func(idx *index.Index) (*index.Index, []index.Change, error) {
		return idx.PatchRefresh(read)
	})
	switch {
	case errors.Is(err, index.ErrGone):
		return err
	case err != nil:
		return errors.Join(errRefreshPatch, err)
	}
	w.m.stats.refreshed.Add(1)
	w.log.Info("живой индекс: точечное перечитывание", "cameras", len(req.Cameras)+len(req.AddedCameras),
		"storages", len(req.Storages)+len(req.RemovedStorages), "duration", o.Clock.Now().Sub(started), "changes", len(changes))
	w.publish(changes)
	return nil
}

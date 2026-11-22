package index

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"

	"github.com/romarus-top/configurator-backend/internal/kinds"
	"github.com/romarus-top/configurator-backend/internal/unitver"
)

type storageMeta struct {
	accessPoint string
	etag        string
}

// cameraMeta — то, что нужно хэшам групп камеры сверх записи индекса (ADR-008, «Модель»).
type cameraMeta struct {
	listDisplayID string        // ListCameras.display_id — в группе core независимо от прав
	rawDisplayID  string        // сырое display_id видеоканала — в группе channel
	device        bool          // устройство найдено, узел не выпал
	channel       bool          // пакет видеоканалов прочитан, канал есть
	archive       bool          // Snapshot.ArchivesComplete
	deviceUID     string        // DeviceIpint NGP: захват по устройству и запись login, password
	channelUID    string        // VideoChannel NGP: запись name, identifier
	privacyMasks  []PrivacyMask // uid и тип масок для позиционной записи В-72
	deviceETag    string        // ревизия пакета устройства; в хэш не входит (БД-4)
}

const (
	groupCore    = "core"
	groupDevice  = "device"
	groupChannel = "channel"
	groupArchive = "archive"
)

// cameraGroup относит свойство камеры к группе хэша. Пустая строка — свойство в хэш не входит:
// identifier хэшируется по источникам (cameraMeta), props бакенда передаются отдельно.
func cameraGroup(prop string) string {
	switch prop {
	case "identifier":
		return ""
	case "serverId":
		return groupDevice
	case "archiveId", "recordMode", "extraArchives":
		return groupArchive
	}
	source, ok := kinds.Source("camera", prop)
	if !ok {
		return groupCore
	}
	switch source.From {
	case kinds.SourceDevice:
		return groupDevice
	case kinds.SourceVideoChannel, kinds.SourceStream, kinds.SourcePrivacyMask:
		return groupChannel
	case kinds.SourceArchiveBinding:
		return groupArchive
	case kinds.SourceServiceData:
		return ""
	default:
		return groupCore
	}
}

func isServiceData(prop string) bool {
	source, ok := kinds.Source("camera", prop)
	return ok && source.From == kinds.SourceServiceData
}

// HashGroups считает хэши групп камер и детекторов индекса. props — поля бакенда из записей SharedKV
// (ADR-007): хэш core считается после их подстановки, иначе хэш писателя и наблюдателя не совпадут.
// Группа, которую снимок прочитал не полностью, остаётся пустой.
func (i *Index) HashGroups(props map[string]map[string]any) (map[string]unitver.Hashes, error) {
	out := make(map[string]unitver.Hashes, i.cameraMeta.len()+i.kindLen("det"))
	for uid, meta := range i.cameraMeta.all() {
		entry, ok := i.entry(uid)
		if !ok {
			continue
		}
		h, err := hashCamera(*entry, meta, props[uid])
		if err != nil {
			return nil, fmt.Errorf("хэш камеры %q: %w", uid, err)
		}
		out[uid] = h
	}
	for entry := range i.kindAll("det") {
		sum, err := versionEntry(*entry)
		if err != nil {
			return nil, fmt.Errorf("хэш детектора %q: %w", entry.UID, err)
		}
		out[entry.UID] = unitver.Hashes{Core: sum}
	}
	return out, nil
}

func applyArchiveBindings(properties map[string]any, bindings map[string]map[string]any) []string {
	for name := range properties {
		if cameraGroup(name) == groupArchive {
			delete(properties, name)
		}
	}
	archives := slices.Sorted(maps.Keys(bindings))
	if len(archives) == 0 {
		return nil
	}
	// UNVERIFIED: Н-16: основной архив — с наименьшим внешним uid, остальные — extraArchives.
	properties["archiveId"] = archives[0]
	for _, prop := range []string{"retentionDays", "preRecordSec", "stream"} {
		addSourcedProperty(properties, "camera", prop, kinds.SourceArchiveBinding, bindings[archives[0]])
	}
	if mode, ok := bindingRecordMode(bindings[archives[0]]); ok {
		properties["recordMode"] = mode
	}
	if len(archives) > 1 {
		extra := make([]any, 0, len(archives)-1)
		for _, archiveID := range archives[1:] {
			values := map[string]any{"archiveId": archiveID}
			if mode, ok := bindingRecordMode(bindings[archiveID]); ok {
				values["recordMode"] = mode
			}
			extra = append(extra, values)
		}
		properties["extraArchives"] = extra
	}
	return archives
}

func archiveBindingKey(cameraUID, archiveUID string) string {
	return cameraUID + "\x00" + archiveUID
}

func (i *Index) archiveBindingsFor(entry Entry) map[string]map[string]any {
	out := make(map[string]map[string]any, len(entry.Archives))
	for _, archiveUID := range entry.Archives {
		if properties, ok := i.archiveBindingProps.get(archiveBindingKey(entry.UID, archiveUID)); ok {
			out[archiveUID] = cloneProperties(properties)
		}
	}
	return out
}

func cloneArchiveBindings(source map[string]map[string]any) map[string]map[string]any {
	if source == nil {
		return nil
	}
	out := make(map[string]map[string]any, len(source))
	for uid, properties := range source {
		out[uid] = cloneProperties(properties)
	}
	return out
}

func hashCamera(entry Entry, meta cameraMeta, props map[string]any) (unitver.Hashes, error) {
	service := map[string]any{}
	for name, value := range props {
		if isServiceData(name) {
			service[name] = value
		}
	}
	// Пустые срезы и карты — в том виде, что даёт Rebuild: копия записи (cloneEntry) делает пустые
	// папки nil, а хэш не должен зависеть от того, копия это или запись индекса.
	folders := entry.Folders
	if len(folders) == 0 {
		folders = []string{}
	}
	archives := entry.Archives
	if len(archives) == 0 {
		archives = nil
	}
	secrets := entry.Secrets
	if len(secrets) == 0 {
		secrets = nil
	}
	groups := map[string]map[string]any{
		groupCore:    {"name": entry.Name, "folders": folders, "listDisplayId": meta.listDisplayID, "props": service},
		groupDevice:  {"secrets": secrets},
		groupChannel: {"displayId": meta.rawDisplayID},
		groupArchive: {"archives": archives},
	}
	for name, value := range entry.Properties {
		if group := cameraGroup(name); group != "" {
			groups[group][name] = value
		}
	}
	var h unitver.Hashes
	for _, item := range []struct {
		group    string
		complete bool
		dst      *string
	}{
		{groupCore, true, &h.Core},
		{groupDevice, meta.device, &h.Device},
		{groupChannel, meta.channel, &h.Channel},
		{groupArchive, meta.archive, &h.Archive},
	} {
		if !item.complete {
			continue
		}
		sum, err := unitver.HashGroup(groups[item.group])
		if err != nil {
			return unitver.Hashes{}, err
		}
		*item.dst = sum
	}
	return h, nil
}

// KVRevisions — ревизии записей SharedKV, из которых взяты версии индекса; для опроса записей.
func (i *Index) KVRevisions() map[string]string {
	if i.kvRev.parts == nil {
		return nil
	}
	revisions := make(map[string]string, i.kvRev.len())
	for uid, revision := range i.kvRev.all() {
		revisions[uid] = revision
	}
	return revisions
}

// WithVersions подставляет версии <epoch>.<n> и props записей SharedKV в камеры и детекторы (ADR-008).
// floor — индекс, версии которого нельзя откатить: запись той же epoch с меньшим n отвергается,
// и объект остаётся с записью floor (содержимое и версия вместе). floor == nil — без сверки.
// rejected — объекты с отвергнутой записью: индексу нужна пересборка.
func (i *Index) WithVersions(recs map[string]unitver.Record, floor *Index) (updated *Index, rejected []string) {
	delta := Delta{kvRev: make(map[string]string, len(recs))}
	for uid, rec := range recs {
		delta.kvRev[uid] = rec.Revision
		stored, ok := i.entry(uid)
		_, camera := i.cameraMeta.get(uid)
		version := unitver.Version(rec)
		if !ok || (!camera && stored.Kind != "det") || version == "" {
			continue
		}
		entry := *stored
		if floor != nil {
			if oldEntry, ok := floor.entry(uid); ok {
				old := *oldEntry
				if epoch, n, ok := unitver.ParseVersion(old.Version); ok && epoch == rec.Epoch && n > rec.N {
					rejected = append(rejected, uid)
					if floor != i {
						delta.Entries = append(delta.Entries, old)
					}
					continue
				}
			}
		}
		entry = applyRecord(entry, rec, version)
		delta.Entries = append(delta.Entries, entry)
	}
	idx, _, err := Patch(i, delta)
	if err != nil {
		panic(fmt.Errorf("точечная правка версий: %w", err))
	}
	return idx, rejected
}

// ApplyRecord подставляет в объект версию <epoch>.<n> и props записи SharedKV — как WithVersions,
// но для одной записи вне индекса: ответ PATCH и current в 412 (план 1.1, раздел 3.1).
// Запись без версии (незнакомый формат) оставляет entry как есть.
func ApplyRecord(entry Entry, rec unitver.Record) Entry {
	version := unitver.Version(rec)
	if version == "" {
		return cloneEntry(entry)
	}
	return applyRecord(cloneEntry(entry), rec, version)
}

func applyRecord(entry Entry, rec unitver.Record, version string) Entry {
	properties := cloneProperties(entry.Properties)
	if properties == nil {
		properties = map[string]any{}
	}
	for name := range properties {
		if isServiceData(name) {
			delete(properties, name)
		}
	}
	for name, value := range rec.Props {
		if isServiceData(name) && value != nil {
			properties[name] = cloneProperty(value)
		}
	}
	entry.Properties = properties
	entry.Version = version
	return entry
}

// withoutLostDetectors убирает из props камер детекторы, которых больше нет в снимке (В-48).
// Под активным захватом запись не меняется: её итог принадлежит писателю или операции.
func withoutLostDetectors(idx *Index, read map[string]unitver.Record, versions *unitver.Store) map[string]unitver.Record {
	detectors := make(map[string]bool, idx.kindLen("det"))
	for detector := range idx.kindAll("det") {
		detectors[detector.UID] = true
	}
	var out map[string]unitver.Record
	for uid, rec := range read {
		state := versions.State(rec, "")
		if state == unitver.PendingActive || state == unitver.PendingOp {
			continue
		}
		raw, ok := rec.Props["recordDetectorIds"]
		if !ok {
			continue
		}
		var ids []any
		switch value := raw.(type) {
		case []any:
			ids = value
		case []string:
			ids = make([]any, len(value))
			for i, id := range value {
				ids[i] = id
			}
		default:
			continue
		}
		kept := make([]any, 0, len(ids))
		changed := false
		for _, rawID := range ids {
			id, _ := rawID.(string)
			if id != "" && !detectors[id] {
				changed = true
				continue
			}
			kept = append(kept, rawID)
		}
		if !changed {
			continue
		}
		if out == nil {
			out = maps.Clone(read)
		}
		rec.Props = maps.Clone(rec.Props)
		rec.Props["recordDetectorIds"] = kept
		out[uid] = rec
	}
	if out != nil {
		return out
	}
	return read
}

// BuildVersioned строит индекс со версиями камер и детекторов из SharedKV: записи читаются
// до снимка, затем Load, Rebuild, unitver.Observe и WithVersions. kv == nil — версии-хэши ADR-005.
// Ctx несёт токен пользователя.
func BuildVersioned(ctx context.Context, source SnapshotSource, kv unitver.KV, versions *unitver.Store, prev *Index) (*Index, error) {
	var read map[string]unitver.Record
	if kv != nil {
		var err error
		// ADR-008: записи SharedKV — до снимка NGP, иначе наблюдатель откатит чужую правку старым снимком.
		if read, err = versions.Read(ctx, kv); err != nil {
			return nil, err
		}
	}
	snapshot, err := Load(ctx, source)
	if err != nil {
		return nil, err
	}
	keepConfirmedETags(&snapshot, prev)
	idx, err := Rebuild(snapshot, prev)
	if err != nil || kv == nil {
		return idx, err
	}
	read = withoutLostDetectors(idx, read, versions)
	props := make(map[string]map[string]any, len(read))
	for uid, rec := range read {
		props[uid] = rec.Props
	}
	seen, err := idx.HashGroups(props)
	if err != nil {
		return nil, err
	}
	observed, err := versions.Observe(ctx, kv, read, seen)
	if err != nil {
		return nil, err
	}
	// Сироты (записи без объекта в индексе) тоже попадают в ревизии: опрос не дочитывает их каждый раз.
	recs := make(map[string]unitver.Record, len(read)+len(observed.Records))
	for uid, rec := range read {
		recs[uid] = rec
	}
	for uid, rec := range observed.Records {
		recs[uid] = rec
	}
	idx, rejected := idx.WithVersions(recs, prev)
	if len(observed.Stale) > 0 || len(rejected) > 0 {
		// Опрос записей увидит расхождение ревизий и хэшей и пересоберёт индекс.
		slog.Info("версии объектов устарели во время пересборки", "stale", len(observed.Stale), "rejected", len(rejected))
	}
	return idx, nil
}

// keepConfirmedETags оставляет в полном снимке только ревизии пакетов устройств и хранилищ,
// которые уже были в prev (БД-4). Совпавший etag события пропускает точечное перечитывание, а это верно, только если
// индекс знает и содержимое, и версию камеры. Полная сборка, прочитавшая NGP посреди чужой записи,
// знает новое содержимое при ещё не закрытой записи SharedKV (старая версия). Её новый etag не даёт
// права пропуска: первое событие пакета перечитает камеры, и опрос SharedKV поднимет версию.
// Свежий etag индекс берёт от писателя и точечного пути (LoadCameras): они читают камеру после фиксации.
func keepConfirmedETags(snapshot *Snapshot, prev *Index) {
	for i := range snapshot.Devices {
		device := &snapshot.Devices[i]
		if device.ETag == "" {
			continue
		}
		known := ""
		if prev != nil {
			if info, ok := prev.Device(device.UID); ok {
				known = info.ETag
			}
		}
		if known != device.ETag {
			device.ETag = ""
		}
	}
	for i := range snapshot.Storages {
		storage := &snapshot.Storages[i]
		if storage.ETag == "" {
			continue
		}
		known := ""
		if prev != nil {
			if info, ok := prev.StorageByUID(storage.UID); ok {
				known = info.ETag
			}
		}
		if known != storage.ETag {
			storage.ETag = ""
		}
	}
}

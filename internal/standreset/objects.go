package standreset

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/ngp"
)

const desiredStateVersion = 1

// ObjectStore — чтение и запись объектов NGP, нужные сбросу стенда; *ngp.Conn подходит.
type ObjectStore interface {
	ListUnitsStream(ctx context.Context, uids []string, mask int32) ([]ngp.Unit, []string, []string, error)
	EnumerateNodes(ctx context.Context) ([]ngp.NodeInfo, error)
	ListGroups(ctx context.Context) ([]ngp.Group, error)
	GroupIDs(ctx context.Context, uid string) ([]string, error)
	ChangeConfig(ctx context.Context, added []ngp.UnitAdd, changed []ngp.UnitChange, removed []ngp.UnitRemove) (ngp.ChangeResult, error)
	Remove(ctx context.Context, uids []ngp.UnitRemove) (ngp.ChangeResult, error)
	AddDevice(ctx context.Context, node string, props map[string]any) (string, ngp.AddResult, error)
	AddStorage(ctx context.Context, node string, props map[string]any) (string, ngp.AddResult, error)
	AddVolume(ctx context.Context, storageUID string, props map[string]any) (string, ngp.AddResult, error)
	AddNode(ctx context.Context, node string, endpoints []string) (string, error)
	DropNode(ctx context.Context, node string) (string, error)
	ChangeGroups(ctx context.Context, add, remove []ngp.Group) error
	ChangeGroup(ctx context.Context, group ngp.Group) error
	SetMembership(ctx context.Context, uid string, add, remove []string) (bool, error)
	ArchiveContexts(ctx context.Context, cameraUID string) ([]ngp.ArchiveContext, error)
	ChangeArchiveContexts(ctx context.Context, plan ngp.ArchiveContextPlan) (ngp.ChangeResult, error)
	ListBookmarks(ctx context.Context, from, to time.Time, cameraAccessPoint string) ([]ngp.Bookmark, error)
	DeleteBookmark(ctx context.Context, id string) error
}

// ObjectResetter — шаги 1–3 сброса стенда перед очисткой SharedKV. Reset возвращает
// псевдонимы «uid NGP → внешний uid» пересозданных детекторов (В-84).
type ObjectResetter interface {
	Reset(ctx context.Context) (map[string]string, error)
}

// Objects приводит объекты NGP к файлу желаемого состояния при каждом вызове Reset.
type Objects struct {
	Store       ObjectStore
	DesiredPath string
	Log         *slog.Logger
}

type desiredState struct {
	V         int               `json:"v"`
	Domain    desiredDomain     `json:"domain"`
	Nodes     []desiredNode     `json:"nodes"`
	Devices   []desiredDevice   `json:"devices"`
	Storages  []desiredStorage  `json:"storages"`
	Detectors []desiredDetector `json:"detectors"`
	Folders   []desiredFolder   `json:"folders"`
}

type desiredDomain struct {
	RootGroup string `json:"rootGroup"`
}

type desiredNode struct {
	Name     string `json:"name"`
	InDomain bool   `json:"inDomain"`
}

type desiredDevice struct {
	NGPUID    string `json:"ngpUid"`
	Node      string `json:"node"`
	DisplayID string `json:"displayId"`
	Name      string `json:"name"`
	Vendor    string `json:"vendor"`
	Model     string `json:"model"`
	Enabled   bool   `json:"enabled"`
	// Свойства подключения устройства (С-СБРОС-1). Пустое поле сброс не трогает. Пароля здесь нет:
	// желаемое состояние без секретов, у камер Virtual он по умолчанию.
	// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator_DeviceProperties.cpp:41-43 — address, port, user.
	Address     string `json:"address,omitempty"`
	Port        int32  `json:"port,omitempty"`
	User        string `json:"user,omitempty"`
	Channel     string `json:"channel"`
	AccessPoint string `json:"accessPoint"`
	// Streams — потоки канала по порядку (А-24-2): лишние сброс удаляет, у оставшихся возвращает
	// resolution, fps и folder. Пусто — потоки устройства сброс не трогает.
	Streams []desiredStream `json:"streams,omitempty"`
	// ArchiveID и RecordMode — желаемая основная привязка камеры (решение A7 этапа 2.1).
	ArchiveID  string `json:"archiveId,omitempty"`
	RecordMode string `json:"recordMode,omitempty"`
}

type desiredStream struct {
	Res string `json:"res,omitempty"`
	FPS int32  `json:"fps,omitempty"`
	// Folder — путь к видеоролику камеры Virtual: свойство folder потока vstream-virtual
	// (/opt/AxxonSoft/Ipint.DriverPack/3.0.0/Ipint.Virtual.rep:316-317). Пусто — не трогать.
	Folder string `json:"folder,omitempty"`
}

// connectionProps — свойства подключения из желаемого состояния, которые надо записать в устройство.
// current == nil — устройство создаётся, пишутся все заданные свойства.
func (d desiredDevice) connectionProps(current *ngp.Unit) map[string]any {
	props := map[string]any{}
	if d.Address != "" && (current == nil || stringProperty(current.Properties, "address") != d.Address) {
		props["address"] = d.Address
	}
	if d.Port != 0 {
		if port, _ := propertyOf(current, "port").(int32); current == nil || port != d.Port {
			props["port"] = d.Port
		}
	}
	if d.User != "" && (current == nil || stringProperty(current.Properties, "user") != d.User) {
		props["user"] = d.User
	}
	return props
}

type desiredStorage struct {
	NGPUID      string          `json:"ngpUid"`
	Node        string          `json:"node"`
	Color       string          `json:"color"`
	Name        string          `json:"name"`
	StorageType string          `json:"storageType,omitempty"`
	Volumes     []desiredVolume `json:"volumes"`
}

// defaultStorageType — вид хранилища и тома стенда, когда желаемое состояние его не называет.
const defaultStorageType = "object"

type desiredVolume struct {
	VolumeID   string `json:"volumeId"`
	Path       string `json:"path"`
	VolumeType string `json:"volumeType,omitempty"`
	// SizeBytes — форматировать том при создании: данные удалённого тома стёрты (ПС-2). Нет — том подключается.
	SizeBytes uint64 `json:"sizeBytes,omitempty"`
}

type desiredDetector struct {
	NGPUID   string `json:"ngpUid"`
	Node     string `json:"node"`
	Channel  string `json:"channel"`
	Detector string `json:"detector"`
	Name     string `json:"name"`
}

type desiredFolder struct {
	GUID    string   `json:"guid"`
	Name    string   `json:"name"`
	Parent  string   `json:"parent"`
	Members []string `json:"members"`
}

type currentState struct {
	devices   map[string]currentDevice
	storages  map[string]currentStorage
	detectors []currentDetector
	groups    map[string]ngp.Group
}

type currentDevice struct {
	node     string
	unit     ngp.Unit
	channels map[string]ngp.Unit
}

type currentStorage struct {
	node    string
	unit    ngp.Unit
	volumes []ngp.Unit
}

type currentDetector struct {
	node      string
	unit      ngp.Unit
	channelAP string
	factory   string
}

// Reset сравнивает фактическое состояние с desired.json и пишет только разницу. Детектор,
// который NGP пересоздал под другим uid, получает псевдоним: внешний uid из desired.json
// (В-84, риск Р-1). Так набор тестов, снятый с желаемого состояния, остаётся верным.
func (o *Objects) Reset(ctx context.Context) (map[string]string, error) {
	if o.Store == nil {
		return nil, errors.New("сброс объектов стенда: не задан ObjectStore")
	}
	desired, err := readDesired(o.DesiredPath)
	if err != nil {
		return nil, err
	}
	if err := desired.validate(); err != nil {
		return nil, fmt.Errorf("желаемое состояние стенда: %w", err)
	}
	nodes, err := o.Store.EnumerateNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("сброс объектов: узлы: %w", err)
	}
	if err := reconcileNodes(ctx, o.Store, desired, nodes); err != nil {
		return nil, err
	}
	if err := o.removeAndCreate(ctx, desired); err != nil {
		return nil, err
	}
	if err := o.removeBookmarks(ctx, desired); err != nil {
		return nil, err
	}
	return o.restorePropertiesAndMembership(ctx, desired)
}

const (
	// bookmarkPoll и bookmarkMax — опрос списка отметок после удаления: NGP обновляет его с задержкой.
	bookmarkPoll = 100 * time.Millisecond
	bookmarkMax  = 5 * time.Second
)

// removeBookmarks удаляет отметки, все камеры которых есть в желаемом состоянии, и ждёт, пока они
// исчезнут из списка: отметки прошлых прогонов ломают перечни тестов (ПС-5, В-116).
func (o *Objects) removeBookmarks(ctx context.Context, desired desiredState) error {
	ours := make(map[string]bool, len(desired.Devices))
	for _, device := range desired.Devices {
		ours[device.AccessPoint] = true
	}
	// Границы окна NGP требует ненулевыми (../ngp.axxon/BL/NativeBL/BookmarkService.cpp:1998).
	from, to := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
	deleted := map[string]bool{}
	deadline := time.Now().Add(bookmarkMax)
	for {
		bookmarks, err := o.Store.ListBookmarks(ctx, from, to, "")
		if err != nil {
			return fmt.Errorf("сброс отметок: %w", err)
		}
		left := 0
		for _, bookmark := range bookmarks {
			if len(bookmark.CameraAccessPoints) == 0 || !allIn(bookmark.CameraAccessPoints, ours) {
				continue
			}
			left++
			if deleted[bookmark.ID] {
				continue
			}
			if err := o.Store.DeleteBookmark(ctx, bookmark.ID); err != nil {
				return fmt.Errorf("сброс отметок: %s: %w", bookmark.ID, err)
			}
			deleted[bookmark.ID] = true
		}
		if left == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("сброс отметок: %d не исчезли за %v", left, bookmarkMax)
		}
		if err := sleepCtx(ctx, bookmarkPoll); err != nil {
			return err
		}
	}
}

func allIn(values []string, set map[string]bool) bool {
	for _, value := range values {
		if !set[value] {
			return false
		}
	}
	return true
}

func readDesired(path string) (desiredState, error) {
	var desired desiredState
	raw, err := os.ReadFile(path)
	if err != nil {
		return desired, fmt.Errorf("желаемое состояние стенда: %w", err)
	}
	if err := json.Unmarshal(raw, &desired); err != nil {
		return desired, fmt.Errorf("желаемое состояние стенда не разобрано: %w", err)
	}
	if desired.V != desiredStateVersion {
		return desired, fmt.Errorf("желаемое состояние стенда: версия схемы %d, ожидали %d", desired.V, desiredStateVersion)
	}
	return desired, nil
}

func (d desiredState) validate() error {
	if d.Domain.RootGroup == "" {
		return errors.New("domain.rootGroup пуст")
	}
	desiredNodes := map[string]bool{}
	for _, node := range d.Nodes {
		if node.Name == "" {
			return errors.New("узел без name")
		}
		if _, exists := desiredNodes[node.Name]; exists {
			return fmt.Errorf("узел %s повторяется", node.Name)
		}
		desiredNodes[node.Name] = node.InDomain
	}
	devices := map[string]bool{}
	channels := map[string]desiredDevice{}
	accessPoints := map[string]bool{}
	for _, device := range d.Devices {
		if device.NGPUID == "" || device.Node == "" || device.DisplayID == "" || device.Channel == "" || device.AccessPoint == "" {
			return fmt.Errorf("устройство %s: не заполнены ngpUid, node, displayId, channel или accessPoint", device.DisplayID)
		}
		if !desiredNodes[device.Node] {
			return fmt.Errorf("устройство %s: узел %s не входит в желаемый домен", device.DisplayID, device.Node)
		}
		key := deviceKey(device.Node, device.DisplayID)
		if devices[key] {
			return fmt.Errorf("устройство %s на узле %s повторяется", device.DisplayID, device.Node)
		}
		devices[key] = true
		channels[device.Channel] = device
		accessPoints[device.AccessPoint] = true
	}
	storages := map[string]bool{}
	for _, storage := range d.Storages {
		if storage.NGPUID == "" || storage.Node == "" || storage.Color == "" {
			return fmt.Errorf("хранилище %s: не заполнены ngpUid, node или color", storage.Color)
		}
		if !desiredNodes[storage.Node] {
			return fmt.Errorf("хранилище %s: узел %s не входит в желаемый домен", storage.Color, storage.Node)
		}
		key := storageKey(storage.Node, storage.Color)
		if storages[key] {
			return fmt.Errorf("хранилище %s на узле %s повторяется", storage.Color, storage.Node)
		}
		storages[key] = true
		volumes := map[string]bool{}
		for _, volume := range storage.Volumes {
			if volume.VolumeID == "" && volume.Path == "" {
				return fmt.Errorf("хранилище %s: том без volumeId и path", storage.Color)
			}
			key := volume.VolumeID + "\x00" + volume.Path
			if volumes[key] {
				return fmt.Errorf("хранилище %s: том повторяется", storage.Color)
			}
			volumes[key] = true
		}
	}
	for _, device := range d.Devices {
		if device.ArchiveID == "" {
			continue
		}
		if !slices.ContainsFunc(d.Storages, func(storage desiredStorage) bool { return storage.NGPUID == device.ArchiveID }) {
			return fmt.Errorf("устройство %s: archiveId не принадлежит желаемым хранилищам", device.DisplayID)
		}
		if device.RecordMode != "" && device.RecordMode != "always" && device.RecordMode != "none" {
			return fmt.Errorf("устройство %s: неизвестный recordMode", device.DisplayID)
		}
	}
	detectors := map[string]bool{}
	for _, detector := range d.Detectors {
		device, ok := channels[detector.Channel]
		if !ok || detector.Detector == "" {
			return fmt.Errorf("детектор %s: канал не принадлежит желаемому устройству или detector пуст", detector.NGPUID)
		}
		key := detectorKey(device.AccessPoint, detector.Detector)
		if detectors[key] {
			return fmt.Errorf("детектор %s на канале повторяется", detector.Detector)
		}
		detectors[key] = true
	}
	folders := map[string]bool{d.Domain.RootGroup: true}
	for _, folder := range d.Folders {
		if folder.GUID == "" || folder.GUID == d.Domain.RootGroup || folder.Parent == "" {
			return fmt.Errorf("папка %s: не заполнены guid или parent", folder.GUID)
		}
		if folders[folder.GUID] {
			return fmt.Errorf("папка %s повторяется", folder.GUID)
		}
		folders[folder.GUID] = true
		for _, member := range folder.Members {
			if !accessPoints[member] {
				return fmt.Errorf("папка %s: член %s не принадлежит желаемому устройству", folder.GUID, member)
			}
		}
	}
	for _, folder := range d.Folders {
		if !folders[folder.Parent] {
			return fmt.Errorf("папка %s: родитель %s отсутствует", folder.GUID, folder.Parent)
		}
	}
	return nil
}

func reconcileNodes(ctx context.Context, store ObjectStore, desired desiredState, current []ngp.NodeInfo) error {
	desiredMembership := make(map[string]bool, len(desired.Nodes))
	for _, node := range desired.Nodes {
		desiredMembership[node.Name] = node.InDomain
	}
	currentByName := make(map[string]ngp.NodeInfo, len(current))
	remaining := 0
	for _, node := range current {
		currentByName[node.Name] = node
		if node.Allocated && desiredMembership[node.Name] {
			remaining++
		}
	}
	for name, inDomain := range desiredMembership {
		node, exists := currentByName[name]
		if inDomain && !exists {
			return fmt.Errorf("сброс объектов: желаемый узел %s не найден", name)
		}
		if inDomain && !node.Allocated {
			remaining++
		}
	}
	if remaining == 0 {
		return errors.New("сброс объектов: желаемое состояние исключает последний узел домена")
	}
	changed := map[string]bool{} // узел → желаемый allocated после DropNode/AddNode
	for _, node := range current {
		if !node.Allocated || desiredMembership[node.Name] {
			continue
		}
		changed[node.Name] = false
		status, err := store.DropNode(ctx, node.Name)
		if err != nil {
			return fmt.Errorf("исключение узла %s: %w", node.Name, err)
		}
		if status != "OK" {
			return fmt.Errorf("исключение узла %s: NGP ответил %s", node.Name, status)
		}
	}
	for _, node := range desired.Nodes {
		currentNode := currentByName[node.Name]
		if !node.InDomain || currentNode.Allocated {
			continue
		}
		changed[node.Name] = true
		status, err := store.AddNode(ctx, node.Name, nil)
		if err != nil {
			return fmt.Errorf("приём узла %s: %w", node.Name, err)
		}
		if status != "OK" {
			return fmt.Errorf("приём узла %s: NGP ответил %s", node.Name, status)
		}
	}
	return waitNodesSettled(ctx, store, changed)
}

const (
	// nodeSettlePoll — шаг опроса EnumerateNodes после смены членства в сбросе.
	nodeSettlePoll = 100 * time.Millisecond
	// nodeSettleMax — предел ожидания конца перехода. Стенд (Г-1): после DropNode 0,1–2,7 с,
	// после AddNode — до 18,6 с.
	nodeSettleMax = 30 * time.Second
)

// waitNodesSettled ждёт, пока каждый узел из changed снова виден в EnumerateNodes с желаемым
// allocated. После AddNode/DropNode NGP какое-то время не показывает узел ни в домене, ни среди
// свободных (Г-1). Без ожидания сброс повышал поколение на стенде в переходе, и индекс следующего
// теста строился без сервера (ПО-3).
func waitNodesSettled(ctx context.Context, store ObjectStore, changed map[string]bool) error {
	if len(changed) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, nodeSettleMax)
	defer cancel()
	ticker := time.NewTicker(nodeSettlePoll)
	defer ticker.Stop()
	for {
		pending, err := unsettledNodes(ctx, store, changed)
		if err == nil && len(pending) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			if err != nil {
				return fmt.Errorf("ожидание узлов после смены членства: %w", err)
			}
			return fmt.Errorf("узлы %s не стали видны после смены членства за %v", strings.Join(pending, ", "), nodeSettleMax)
		case <-ticker.C:
		}
	}
}

// unsettledNodes возвращает отсортированные имена узлов, которых EnumerateNodes ещё не показывает
// с желаемым allocated.
func unsettledNodes(ctx context.Context, store ObjectStore, changed map[string]bool) ([]string, error) {
	nodes, err := store.EnumerateNodes(ctx)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(nodes))
	for _, node := range nodes {
		if want, ok := changed[node.Name]; ok && node.Allocated == want {
			seen[node.Name] = true
		}
	}
	var pending []string
	for name := range changed {
		if !seen[name] {
			pending = append(pending, name)
		}
	}
	sort.Strings(pending)
	return pending, nil
}

func (o *Objects) removeAndCreate(ctx context.Context, desired desiredState) error {
	current, err := o.readCurrent(ctx)
	if err != nil {
		return err
	}
	desiredDevices := make(map[string]desiredDevice, len(desired.Devices))
	for _, device := range desired.Devices {
		desiredDevices[deviceKey(device.Node, device.DisplayID)] = device
	}
	desiredStorages := make(map[string]desiredStorage, len(desired.Storages))
	for _, storage := range desired.Storages {
		desiredStorages[storageKey(storage.Node, storage.Color)] = storage
	}
	matchedDetectors := matchDetectors(current.detectors, desired)
	var remove []ngp.UnitRemove
	matched := map[string]bool{}
	for _, detector := range current.detectors {
		key := detectorKey(detector.channelAP, detector.factory)
		if matchedDetectors[key] == detector.unit.UID {
			matched[key] = true
			continue
		}
		remove = append(remove, ngp.UnitRemove{UID: detector.unit.UID, Type: "AVDetector"})
	}
	if err := o.remove(ctx, "детекторы", remove); err != nil {
		return err
	}
	remove = nil
	for key, storage := range current.storages {
		desiredStorage, wanted := desiredStorages[key]
		// Сброс стирает данные удаляемых томов и хранилищ: иначе следующий тест на том же каталоге
		// получает already_formatted (Р3-2, решение владельца 2026-11-29). Тома лишнего хранилища
		// удаляются раньше него: хранилище с двумя object-томами и erase_volume_data NGP не удаляет (Р3-4).
		for _, volume := range storage.volumes {
			if !wanted || !hasDesiredVolume(desiredStorage.Volumes, volume) {
				remove = append(remove, ngp.RemoveErasingData(volume.UID, "ArchiveVolume"))
			}
		}
	}
	if err := o.remove(ctx, "тома", remove); err != nil {
		return err
	}
	remove = nil
	for key, storage := range current.storages {
		if _, wanted := desiredStorages[key]; !wanted {
			remove = append(remove, ngp.RemoveErasingData(storage.unit.UID, "MultimediaStorage"))
		}
	}
	if err := o.remove(ctx, "хранилища", remove); err != nil {
		return err
	}
	remove = nil
	for key, device := range current.devices {
		if _, wanted := desiredDevices[key]; !wanted {
			remove = append(remove, ngp.UnitRemove{UID: device.unit.UID, Type: "DeviceIpint"})
		}
	}
	if err := o.remove(ctx, "устройства", remove); err != nil {
		return err
	}
	if err := o.removeExtraGroups(ctx, current.groups, desired); err != nil {
		return err
	}
	for _, device := range desired.Devices {
		if _, exists := current.devices[deviceKey(device.Node, device.DisplayID)]; exists {
			continue
		}
		props := map[string]any{
			"display_id": device.DisplayID, "display_name": device.Name,
			"vendor": device.Vendor, "model": device.Model, "enabled": device.Enabled,
		}
		maps.Copy(props, device.connectionProps(nil))
		uid, result, err := o.Store.AddDevice(ctx, device.Node, props)
		if err != nil {
			return fmt.Errorf("создание устройства %s: %w", device.DisplayID, err)
		}
		if err := createdUID("устройство", device.DisplayID, device.NGPUID, uid, result); err != nil {
			return err
		}
	}
	for _, storage := range desired.Storages {
		if _, exists := current.storages[storageKey(storage.Node, storage.Color)]; exists {
			continue
		}
		// Без storage_type NGP создаёт block-хранилище и не принимает в него object-том (ПС-2).
		storageType := storage.StorageType
		if storageType == "" {
			storageType = defaultStorageType
		}
		props := map[string]any{"color": storage.Color, "display_name": storage.Name, "storage_type": storageType}
		uid, result, err := o.Store.AddStorage(ctx, storage.Node, props)
		if err != nil {
			return fmt.Errorf("создание хранилища %s: %w", storage.Color, err)
		}
		if err := createdUID("хранилище", storage.Color, storage.NGPUID, uid, result); err != nil {
			return err
		}
	}
	for _, storage := range desired.Storages {
		currentStorage, existed := current.storages[storageKey(storage.Node, storage.Color)]
		for _, volume := range storage.Volumes {
			if existed && hasDesiredVolume([]desiredVolume{volume}, currentStorage.volumes...) {
				continue
			}
			// Т1-1: путь — в connection_params, вложенной в volume_type (ngp.VolumeProps); без
			// размера NGP подключает существующий каталог тома, не форматируя его. Вид тома
			// по умолчанию — object: тома стенда — каталоги с UUID в volumeId (desired.json).
			volumeType := volume.VolumeType
			if volumeType == "" {
				volumeType = storage.StorageType
			}
			if volumeType == "" {
				volumeType = defaultStorageType
			}
			props := ngp.VolumeProps(volumeType, volume.Path, volume.SizeBytes)
			if volume.VolumeID != "" && volumeType == "object" {
				props["volume_type"].(ngp.Nested).Props["volume_id"] = volume.VolumeID
			}
			_, result, err := o.Store.AddVolume(ctx, storage.NGPUID, props)
			if err != nil {
				return fmt.Errorf("создание тома %s: %w", volume.VolumeID, err)
			}
			if len(result.Failed) > 0 {
				return changeFailures("создание тома", result.Failed)
			}
		}
	}
	for _, detector := range desired.Detectors {
		device := desiredDeviceByChannel(desired, detector.Channel)
		key := detectorKey(device.AccessPoint, detector.Detector)
		if matched[key] {
			continue
		}
		result, err := o.Store.ChangeConfig(ctx, []ngp.UnitAdd{{
			ParentUID: detector.Channel, ParentType: "VideoChannel", Type: "AVDetector",
			Props: map[string]any{"detector": detector.Detector, "display_name": detector.Name},
		}}, nil, nil)
		if err != nil {
			return fmt.Errorf("создание детектора %s: %w", detector.NGPUID, err)
		}
		if len(result.Failed) > 0 {
			return changeFailures("создание детектора", result.Failed)
		}
		if len(result.Added) == 0 || result.Added[0].UID == "" {
			return fmt.Errorf("создание детектора %s: NGP не вернул uid", detector.NGPUID)
		}
		if uid := result.Added[0].UID; uid != detector.NGPUID {
			o.logger().Warn("пересозданный детектор получил новый uid NGP; внешний uid сохраняет псевдоним (В-84)",
				"old_uid", detector.NGPUID, "new_uid", uid, "channel", detector.Channel)
		}
	}
	return o.createMissingGroups(ctx, current.groups, desired)
}

func (o *Objects) restorePropertiesAndMembership(ctx context.Context, desired desiredState) (map[string]string, error) {
	current, err := o.readCurrent(ctx)
	if err != nil {
		return nil, err
	}
	matchedDetectors := matchDetectors(current.detectors, desired)
	aliases := map[string]string{}
	var changes []ngp.UnitChange
	for _, device := range desired.Devices {
		currentDevice, ok := current.devices[deviceKey(device.Node, device.DisplayID)]
		if !ok {
			return nil, fmt.Errorf("после создания не найдено устройство %s", device.DisplayID)
		}
		channel, ok := currentDevice.channels[device.Channel]
		if !ok {
			return nil, fmt.Errorf("после создания устройства %s не найден канал", device.DisplayID)
		}
		props := map[string]any{}
		// Р-ПП-2: имя камеры с одним каналом хранится у устройства, имя канала пустое — NGP наследует
		// имя устройства (../ngp.axxon/BL/NativeBL/FriendlyNameDecorator.cpp:160-170). Так же пишет
		// бакенд правку имени (ngp.SetCameraName) и так видит камеру клиент AxxonNext.
		if channel.DisplayName != "" {
			props["display_name"] = ""
		}
		if unitEnabled(channel) != device.Enabled {
			props["enabled"] = device.Enabled
		}
		if len(props) > 0 {
			changes = append(changes, ngp.UnitChange{UID: device.Channel, Type: "VideoChannel", Props: props})
		}
		streamChanges, err := o.restoreStreams(ctx, device)
		if err != nil {
			return nil, err
		}
		changes = append(changes, streamChanges...)
		connection := device.connectionProps(&currentDevice.unit)
		if currentDevice.unit.DisplayName != device.Name {
			if connection == nil {
				connection = map[string]any{}
			}
			connection["display_name"] = device.Name
		}
		if len(connection) > 0 {
			changes = append(changes, ngp.UnitChange{UID: currentDevice.unit.UID, Type: "DeviceIpint", Props: connection})
		}
	}
	for _, storage := range desired.Storages {
		currentStorage, ok := current.storages[storageKey(storage.Node, storage.Color)]
		if !ok {
			return nil, fmt.Errorf("после создания не найдено хранилище %s", storage.Color)
		}
		if currentStorage.unit.DisplayName != storage.Name {
			changes = append(changes, ngp.UnitChange{UID: currentStorage.unit.UID, Type: "MultimediaStorage", Props: map[string]any{"display_name": storage.Name}})
		}
	}
	for _, detector := range desired.Detectors {
		device := desiredDeviceByChannel(desired, detector.Channel)
		uid := matchedDetectors[detectorKey(device.AccessPoint, detector.Detector)]
		if uid == "" {
			return nil, fmt.Errorf("после создания не найден детектор %s", detector.NGPUID)
		}
		if uid != detector.NGPUID {
			aliases[uid] = extid.Hash(detector.NGPUID)
		}
		currentDetector := current.detectorsByUID()[uid]
		if currentDetector.DisplayName != detector.Name {
			changes = append(changes, ngp.UnitChange{UID: uid, Type: "AVDetector", Props: map[string]any{"display_name": detector.Name}})
		}
	}
	if len(changes) > 0 {
		result, err := o.Store.ChangeConfig(ctx, nil, changes, nil)
		if err != nil {
			return nil, fmt.Errorf("возврат свойств: %w", err)
		}
		if len(result.Failed) > 0 {
			return nil, changeFailures("возврат свойств", result.Failed)
		}
	}
	for _, folder := range desired.Folders {
		group, ok := current.groups[folder.GUID]
		if !ok {
			return nil, fmt.Errorf("после создания не найдена папка %s", folder.GUID)
		}
		if group.Name != folder.Name || group.ParentID != folder.Parent {
			if err := o.Store.ChangeGroup(ctx, ngp.Group{UID: folder.GUID, Name: folder.Name, ParentID: folder.Parent}); err != nil {
				return nil, fmt.Errorf("возврат папки %s: %w", folder.GUID, err)
			}
		}
	}
	if err := o.restoreArchiveBindings(ctx, desired); err != nil {
		return nil, err
	}
	if err := o.restoreMembership(ctx, desired); err != nil {
		return nil, err
	}
	return aliases, nil
}

func (o *Objects) restoreArchiveBindings(ctx context.Context, desired desiredState) error {
	for _, device := range desired.Devices {
		contexts, err := o.Store.ArchiveContexts(ctx, device.AccessPoint)
		if err != nil {
			return fmt.Errorf("чтение привязок устройства %s: %w", device.DisplayID, err)
		}
		plan := ngp.ArchiveContextPlan{}
		var current *ngp.ArchiveContext
		defaultOK := false
		for i := range contexts {
			item := contexts[i]
			if device.ArchiveID == "" || item.StorageUID != device.ArchiveID {
				plan.Removed = append(plan.Removed, ngp.UnitRemove{UID: item.UID, Type: "ArchiveContext"})
				continue
			}
			current = &item
			defaultOK = item.IsDefault
			constant := device.RecordMode == "" || device.RecordMode == "always"
			if item.ConstantRecording != constant {
				plan.Changed = append(plan.Changed, ngp.UnitChange{UID: item.UID, Type: "ArchiveContext", Props: map[string]any{"constant_recording": constant}})
			}
		}
		if device.ArchiveID != "" {
			if current == nil {
				plan.Added = append(plan.Added, ngp.UnitAdd{
					ParentUID: device.ArchiveID, ParentType: "MultimediaStorage", Type: "ArchiveContext",
					UID: ngp.ArchiveContextUID(device.ArchiveID, device.AccessPoint),
					Props: map[string]any{
						"camera_ref": device.AccessPoint, "constant_recording": device.RecordMode == "" || device.RecordMode == "always",
					},
				})
			}
			if !defaultOK {
				plan.DefaultArchive = &ngp.DefaultArchive{CameraAccessPoint: device.AccessPoint, ArchiveAccessPoint: device.ArchiveID + "/MultimediaStorage"}
			}
		}
		if len(plan.Added)+len(plan.Changed)+len(plan.Removed) == 0 && plan.DefaultArchive == nil {
			continue
		}
		result, err := o.Store.ChangeArchiveContexts(ctx, plan)
		if err != nil {
			return fmt.Errorf("возврат привязки устройства %s: %w", device.DisplayID, err)
		}
		if len(result.Failed) > 0 {
			return changeFailures("возврат привязки", result.Failed)
		}
	}
	return nil
}

// restoreStreams удаляет потоки канала сверх desired.streams (с конца) и возвращает правки
// resolution и fps оставшихся. Поток NGP удаляется Remove с типом Streaming, как в шаге
// удаления бакенда (internal/opstep/deletion.go).
func (o *Objects) restoreStreams(ctx context.Context, device desiredDevice) ([]ngp.UnitChange, error) {
	if len(device.Streams) == 0 {
		return nil, nil
	}
	units, err := o.readUnits(ctx, []string{device.Channel})
	if err != nil {
		return nil, err
	}
	if len(units) != 1 {
		return nil, fmt.Errorf("канал устройства %s не прочитан", device.DisplayID)
	}
	var streams []ngp.Unit
	for _, child := range units[0].Children {
		if child.Type == "Streaming" {
			streams = append(streams, child)
		}
	}
	var changes []ngp.UnitChange
	for i, stream := range streams {
		if i >= len(device.Streams) {
			break
		}
		want := device.Streams[i]
		props := map[string]any{}
		if want.Res != "" && stringProperty(stream.Properties, "resolution") != want.Res {
			props["resolution"] = want.Res
		}
		if fps, _ := stream.Properties["fps"].(int32); want.FPS != 0 && fps != want.FPS {
			props["fps"] = want.FPS
		}
		if want.Folder != "" && stringProperty(stream.Properties, "folder") != want.Folder {
			props["folder"] = want.Folder
		}
		if len(props) > 0 {
			changes = append(changes, ngp.UnitChange{UID: stream.UID, Type: "Streaming", Props: props})
		}
	}
	for i := len(streams) - 1; i >= len(device.Streams); i-- {
		if err := o.remove(ctx, "поток", []ngp.UnitRemove{{UID: streams[i].UID, Type: "Streaming"}}); err != nil {
			return nil, err
		}
	}
	return changes, nil
}

func (o *Objects) restoreMembership(ctx context.Context, desired desiredState) error {
	foldersByMember := map[string]map[string]bool{}
	managed := map[string]bool{}
	for _, folder := range desired.Folders {
		managed[folder.GUID] = true
		for _, member := range folder.Members {
			if foldersByMember[member] == nil {
				foldersByMember[member] = map[string]bool{}
			}
			foldersByMember[member][folder.GUID] = true
		}
	}
	for _, device := range desired.Devices {
		current, err := o.Store.GroupIDs(ctx, device.AccessPoint)
		if err != nil {
			return fmt.Errorf("членство камеры %s: %w", device.DisplayID, err)
		}
		wanted := foldersByMember[device.AccessPoint]
		var add, remove []string
		for _, groupID := range current {
			if managed[groupID] && !wanted[groupID] {
				remove = append(remove, groupID)
			}
		}
		for groupID := range wanted {
			if !stringsContains(current, groupID) {
				add = append(add, groupID)
			}
		}
		sort.Strings(add)
		sort.Strings(remove)
		failed, err := o.Store.SetMembership(ctx, device.AccessPoint, add, remove)
		if err != nil {
			return fmt.Errorf("членство камеры %s: %w", device.DisplayID, err)
		}
		if failed {
			return fmt.Errorf("членство камеры %s: NGP вернул failed", device.DisplayID)
		}
	}
	return nil
}

func (o *Objects) readCurrent(ctx context.Context) (currentState, error) {
	state := currentState{
		devices: map[string]currentDevice{}, storages: map[string]currentStorage{}, groups: map[string]ngp.Group{},
	}
	nodes, err := o.Store.EnumerateNodes(ctx)
	if err != nil {
		return state, fmt.Errorf("чтение узлов: %w", err)
	}
	var nodeUIDs []string
	nodeNames := map[string]string{}
	for _, node := range nodes {
		if node.Allocated {
			nodeUIDs = append(nodeUIDs, node.UID)
			nodeNames[node.UID] = node.Name
		}
	}
	roots, err := o.readUnits(ctx, nodeUIDs)
	if err != nil {
		return state, err
	}
	type stub struct {
		node string
		unit ngp.Unit
	}
	stubs := map[string]stub{}
	var directUIDs []string
	for _, root := range roots {
		node := nodeNames[root.UID]
		for _, child := range root.Children {
			switch child.Type {
			case "DeviceIpint", "MultimediaStorage", "AVDetector":
				stubs[child.UID] = stub{node: node, unit: child}
				directUIDs = append(directUIDs, child.UID)
			}
		}
	}
	direct, err := o.readUnits(ctx, directUIDs)
	if err != nil {
		return state, err
	}
	for _, unit := range direct {
		stub := stubs[unit.UID]
		switch unit.Type {
		case "DeviceIpint":
			displayID := stringProperty(unit.Properties, "display_id")
			if displayID == "" {
				displayID = unit.DisplayID
			}
			channels := map[string]ngp.Unit{}
			for _, child := range unit.Children {
				if child.Type == "VideoChannel" {
					channels[child.UID] = child
				}
			}
			key := deviceKey(stub.node, displayID)
			if displayID == "" {
				key = deviceKey(stub.node, "uid:"+unit.UID)
			}
			state.devices[key] = currentDevice{node: stub.node, unit: unit, channels: channels}
		case "MultimediaStorage":
			// Свойством color NGP его не отдаёт: цвет — id хранилища в uid (ngp.StorageColor).
			color := ngp.StorageColor(unit.UID)
			key := storageKey(stub.node, color)
			if color == "" {
				key = storageKey(stub.node, "uid:"+unit.UID)
			}
			state.storages[key] = currentStorage{node: stub.node, unit: unit, volumes: volumesOf(unit)}
		case "AVDetector":
			state.detectors = append(state.detectors, currentDetector{
				node: stub.node, unit: unit, channelAP: stringProperty(unit.Traits, "camera_ref"),
				factory: stringProperty(unit.Properties, "detector"),
			})
		}
	}
	groups, err := o.Store.ListGroups(ctx)
	if err != nil {
		return state, fmt.Errorf("чтение папок: %w", err)
	}
	for _, group := range groups {
		state.groups[group.UID] = group
	}
	sort.Slice(state.detectors, func(i, j int) bool { return state.detectors[i].unit.UID < state.detectors[j].unit.UID })
	return state, nil
}

func (o *Objects) readUnits(ctx context.Context, uids []string) ([]ngp.Unit, error) {
	if len(uids) == 0 {
		return nil, nil
	}
	units, notFound, unreachable, err := o.Store.ListUnitsStream(ctx, uids, 5)
	if err != nil {
		return nil, fmt.Errorf("чтение объектов NGP: %w", err)
	}
	if len(notFound) > 0 || len(unreachable) > 0 {
		return nil, fmt.Errorf("чтение объектов NGP неполное: notFound=%d unreachable=%d", len(notFound), len(unreachable))
	}
	return units, nil
}

func (o *Objects) remove(ctx context.Context, label string, units []ngp.UnitRemove) error {
	if len(units) == 0 {
		return nil
	}
	sort.Slice(units, func(i, j int) bool { return units[i].UID < units[j].UID })
	result, err := o.Store.Remove(ctx, units)
	if err != nil {
		return fmt.Errorf("удаление: %s: %w", label, err)
	}
	if len(result.Failed) > 0 {
		return changeFailures("удаление: "+label, result.Failed)
	}
	return nil
}

func (o *Objects) removeExtraGroups(ctx context.Context, current map[string]ngp.Group, desired desiredState) error {
	wanted := map[string]bool{desired.Domain.RootGroup: true}
	for _, folder := range desired.Folders {
		wanted[folder.GUID] = true
	}
	var remove []ngp.Group
	for id := range current {
		if !wanted[id] {
			remove = append(remove, ngp.Group{UID: id})
		}
	}
	if len(remove) == 0 {
		return nil
	}
	sort.Slice(remove, func(i, j int) bool { return remove[i].UID < remove[j].UID })
	if err := o.Store.ChangeGroups(ctx, nil, remove); err != nil {
		return fmt.Errorf("удаление лишних папок: %w", err)
	}
	return nil
}

func (o *Objects) createMissingGroups(ctx context.Context, current map[string]ngp.Group, desired desiredState) error {
	var add []ngp.Group
	for _, folder := range desired.Folders {
		if _, exists := current[folder.GUID]; !exists {
			add = append(add, ngp.Group{UID: folder.GUID, Name: folder.Name, ParentID: folder.Parent})
		}
	}
	if len(add) == 0 {
		return nil
	}
	sort.Slice(add, func(i, j int) bool { return add[i].UID < add[j].UID })
	if err := o.Store.ChangeGroups(ctx, add, nil); err != nil {
		return fmt.Errorf("создание папок: %w", err)
	}
	return nil
}

func matchDetectors(current []currentDetector, desired desiredState) map[string]string {
	matched := map[string]string{}
	for _, detector := range current {
		key := detectorKey(detector.channelAP, detector.factory)
		if _, exists := matched[key]; exists {
			continue
		}
		for _, wanted := range desired.Detectors {
			device := desiredDeviceByChannel(desired, wanted.Channel)
			if key == detectorKey(device.AccessPoint, wanted.Detector) {
				matched[key] = detector.unit.UID
				break
			}
		}
	}
	return matched
}

func (s currentState) detectorsByUID() map[string]ngp.Unit {
	out := make(map[string]ngp.Unit, len(s.detectors))
	for _, detector := range s.detectors {
		out[detector.unit.UID] = detector.unit
	}
	return out
}

func desiredDeviceByChannel(desired desiredState, channel string) desiredDevice {
	for _, device := range desired.Devices {
		if device.Channel == channel {
			return device
		}
	}
	return desiredDevice{}
}

func hasDesiredVolume(desired []desiredVolume, current ...ngp.Unit) bool {
	for _, wanted := range desired {
		for _, volume := range current {
			id := stringProperty(volume.Properties, "volume_id")
			path := stringProperty(volume.Properties, "path")
			// NGP отдаёт путь object-тома только в connection_params (Т1-2).
			if params, ok := volume.Properties[ngp.ConnectionParams].(map[string]any); ok && path == "" {
				path, _ = params["path"].(string)
			}
			if (wanted.VolumeID != "" && wanted.VolumeID == id) || (wanted.Path != "" && wanted.Path == path) {
				return true
			}
		}
	}
	return false
}

func volumesOf(storage ngp.Unit) []ngp.Unit {
	var volumes []ngp.Unit
	for _, child := range storage.Children {
		if child.Type == "ArchiveVolume" {
			volumes = append(volumes, child)
		}
	}
	return volumes
}

func createdUID(kind, key, wanted, got string, result ngp.AddResult) error {
	if len(result.Failed) > 0 {
		return changeFailures("создание: "+kind+" "+key, result.Failed)
	}
	if got == "" {
		return fmt.Errorf("создание: %s %s: NGP не вернул uid", kind, key)
	}
	if wanted != got {
		return fmt.Errorf("создание: %s %s: uid %s вместо прежнего %s", kind, key, got, wanted)
	}
	return nil
}

func changeFailures(action string, failures []ngp.ChangeFailure) error {
	if len(failures) == 0 {
		return nil
	}
	failure := failures[0]
	return fmt.Errorf("%s: %s %s: %s %s", action, failure.Type, failure.UID, failure.Reason, failure.Description)
}

func deviceKey(node, displayID string) string { return node + "\x00" + displayID }
func storageKey(node, color string) string    { return node + "\x00" + color }
func detectorKey(channelAP, factory string) string {
	return channelAP + "\x00" + factory
}

func propertyOf(unit *ngp.Unit, name string) any {
	if unit == nil {
		return nil
	}
	return unit.Properties[name]
}

func stringProperty(properties map[string]any, name string) string {
	value, _ := properties[name].(string)
	return value
}

func unitEnabled(unit ngp.Unit) bool {
	if enabled, ok := unit.Properties["enabled"].(bool); ok {
		return enabled
	}
	return unit.Status != "UNIT_STATUS_INACTIVE"
}

func stringsContains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func (o *Objects) logger() *slog.Logger {
	if o.Log != nil {
		return o.Log
	}
	return slog.Default()
}

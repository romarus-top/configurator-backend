package index

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strings"
	"sync"

	"configurator-backend/internal/ngp"
)

// ngpRootUID — uid корня конфигурации NGP.
const ngpRootUID = "root"

// SnapshotSource — вызовы адаптера NGP, нужные для построения снимка.
// Токен пользователя уже содержится в контексте вызова.
type SnapshotSource interface {
	ListUnitsStream(ctx context.Context, uids []string, mask int32) (units []ngp.Unit, notFound []string, unreachable []string, err error)
	EnumerateNodes(ctx context.Context) ([]ngp.NodeInfo, error)
	ListGroups(ctx context.Context) ([]ngp.Group, error)
	ListCameras(ctx context.Context, pageSize int32) ([]ngp.Camera, error)
	ListUnitsByAccessPointsStream(ctx context.Context, accessPoints []string, mask int32) (units []ngp.Unit, notFound []string, unreachable []string, err error)
}

// rootSource — корни узла с кэшем (ngp.Conn.CachedRoots, срок ngp.RootsTTL). Источник без них
// (подделки тестов) оставляет диски серверов пустыми.
type rootSource interface {
	CachedRoots(ctx context.Context, node string) ([]ngp.Disk, error)
}

// rootsParallel — сколько узлов loadNodeDisks читает одновременно (предложено). По очереди
// 250 узлов по 20–25 мс — 5–6 с (ADR-005, правка Т1и; stand_t1i_roots_timing.out.txt),
// по 16 сразу — около 0,3–0,4 с.
const rootsParallel = 16

// loadNodeDisks читает корни распределённых узлов, не больше rootsParallel сразу. Ошибка узла не
// срывает снимок: у сервера остаётся пустой список дисков, а disk тома — его путь целиком.
// Каждый вызов пишет только свой nodes[i].
func loadNodeDisks(ctx context.Context, src any, nodes []Node, missing map[string]bool) {
	roots, ok := src.(rootSource)
	if !ok {
		return
	}
	slots := make(chan struct{}, rootsParallel)
	var wg sync.WaitGroup
	for i := range nodes {
		if !nodes[i].Allocated || missing[nodes[i].UID] {
			continue
		}
		wg.Add(1)
		slots <- struct{}{}
		go func(node *Node) {
			defer func() { <-slots; wg.Done() }()
			list, err := roots.CachedRoots(ctx, strings.TrimPrefix(node.UID, "hosts/"))
			if err != nil {
				slog.Warn("корни узла NGP не прочитаны", "node", node.UID, "error", err)
				return
			}
			node.Disks = UsableDisks(list)
		}(&nodes[i])
	}
	wg.Wait()
}

// Load читает снимок домена семью шагами ADR-005.
func Load(ctx context.Context, src SnapshotSource) (Snapshot, error) {
	// Корень — явным uid: поток с пустым списком у NGP пуст, корень по пустому списку
	// подставляет только унарный ListUnits.
	// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:1765-1770, :557-558; UnitConfigurator.cpp:20.
	roots, _, _, err := src.ListUnitsStream(ctx, []string{ngpRootUID}, 0)
	if err != nil {
		return Snapshot{}, fmt.Errorf("загрузка корня домена: %w", err)
	}
	domain, nodes, err := domainFromRoots(roots)
	if err != nil {
		return Snapshot{}, err
	}
	snapshot := Snapshot{Domain: domain, Nodes: nodes}

	nodeUIDs := make([]string, 0, len(nodes))
	knownNodes := make(map[string]bool, len(nodes))
	for _, node := range nodes {
		nodeUIDs = append(nodeUIDs, node.UID)
		knownNodes[node.UID] = true
	}
	nodeInfos, err := src.EnumerateNodes(ctx)
	if err != nil {
		return Snapshot{}, fmt.Errorf("загрузка свободных узлов: %w", err)
	}
	nodeStates := make(map[string]string, len(nodeInfos))
	nodeNames := make(map[string]string, len(nodeInfos))
	for _, node := range nodeInfos {
		nodeNames[node.UID] = node.Name
		if node.Allocated {
			nodeStates[node.UID] = node.State
		}
	}
	for n := range snapshot.Nodes {
		snapshot.Nodes[n].State = nodeStates[snapshot.Nodes[n].UID]
		snapshot.Nodes[n].ID = nodeNames[snapshot.Nodes[n].UID]
	}
	for _, node := range nodeInfos {
		if knownNodes[node.UID] || knownNodes[node.Name] || knownNodes["hosts/"+node.Name] {
			continue
		}
		name := node.DisplayName
		if name == "" {
			name = node.Name
		}
		snapshot.Nodes = append(snapshot.Nodes, Node{UID: node.UID, ID: node.Name, Name: name, Allocated: node.Allocated, State: node.State})
	}
	nodeUnits, _, unreachable, err := src.ListUnitsStream(ctx, nodeUIDs, 5)
	if err != nil {
		return Snapshot{}, fmt.Errorf("загрузка детей узлов: %w", err)
	}
	// Выпавший узел — тот, что NGP назвал недоступным или не вернул вовсе. Узел без видимых
	// пользователю камер (архивный сервер, камеры без права) выпавшим не считается.
	missingNodes := make(map[string]bool)
	for _, uid := range unreachable {
		if knownNodes[uid] {
			missingNodes[uid] = true
		}
	}
	returnedNodes := make(map[string]bool, len(nodeUnits))
	for _, node := range nodeUnits {
		returnedNodes[node.UID] = true
	}
	for _, node := range nodes {
		if !returnedNodes[node.UID] {
			missingNodes[node.UID] = true
		}
	}

	// X12: платформа и журнал читаются на сборке, а не на каждом GET /units.
	if source, ok := src.(interface {
		NodeProperties(context.Context, []Node) []map[string]any
	}); ok {
		properties := source.NodeProperties(ctx, snapshot.Nodes)
		for i := range snapshot.Nodes {
			if i < len(properties) {
				snapshot.Nodes[i].Properties = properties[i]
			}
		}
	}
	loadNodeDisks(ctx, src, snapshot.Nodes, missingNodes)

	storageNodes := make(map[string]string)
	for _, node := range nodeUnits {
		for _, child := range node.Children {
			switch child.Type {
			case "DeviceIpint":
				snapshot.Devices = append(snapshot.Devices, snapshotDevice(node.UID, child))
			case "MultimediaStorage":
				storageNodes[child.UID] = node.UID
			case "AVDetector":
				cameraAP, _ := child.Traits["camera_ref"].(string)
				snapshot.Detectors = append(snapshot.Detectors, Detector{
					UID:         child.UID,
					Name:        child.DisplayName,
					CameraAP:    cameraAP,
					AccessPoint: child.AccessPoint,
					Enabled:     child.Status == "UNIT_STATUS_ACTIVE",
					Kind:        "other",
				})
			}
		}
	}

	loadFullDevices(ctx, src, snapshot.Devices)

	storageUIDs := make([]string, 0, len(storageNodes))
	for uid := range storageNodes {
		storageUIDs = append(storageUIDs, uid)
	}
	sort.Strings(storageUIDs)
	storageUnits, _, unreachable, err := src.ListUnitsStream(ctx, storageUIDs, 5)
	if err != nil {
		return Snapshot{}, fmt.Errorf("загрузка хранилищ: %w", err)
	}
	storagesUnreachable := len(unreachable) > 0
	for _, uid := range unreachable {
		if nodeUID, ok := storageNodes[uid]; ok {
			missingNodes[nodeUID] = true
		}
	}
	storagesSeen := appendStorageSnapshot(&snapshot, storageUnits, storageNodes)
	if err := loadFullBindings(ctx, src, &snapshot); err != nil {
		// Привязки остаются укороченными: у камер нет stream, preRecordSec и recordMode из NGP.
		slog.Warn("чтение привязок архива NGP по uid не выполнено", "bindings", len(snapshot.Bindings), "error", err)
	}

	groups, err := src.ListGroups(ctx)
	if err != nil {
		return Snapshot{}, fmt.Errorf("загрузка групп: %w", err)
	}
	for _, group := range groups {
		snapshot.Groups = append(snapshot.Groups, Group{UID: group.UID, Name: group.Name, ParentID: group.ParentID})
	}

	cameras, err := src.ListCameras(ctx, 1000)
	if err != nil {
		return Snapshot{}, fmt.Errorf("загрузка камер: %w", err)
	}
	seenCameras := make(map[string]bool, len(cameras))
	for _, camera := range cameras {
		if seenCameras[camera.AccessPoint] {
			continue
		}
		seenCameras[camera.AccessPoint] = true
		converted := snapshotCamera(camera)
		snapshot.Cameras = append(snapshot.Cameras, converted)
	}
	loadChannelBatch(ctx, src, &snapshot)
	applyDetectorGroups(&snapshot, cameras)
	loadTextSources(&snapshot, missingNodes)
	for uid := range missingNodes {
		snapshot.MissingNodes = append(snapshot.MissingNodes, uid)
	}
	sort.Strings(snapshot.MissingNodes)
	snapshot.ArchivesComplete = storagesSeen > 0 && storagesSeen == len(storageUIDs) &&
		!storagesUnreachable && len(snapshot.MissingNodes) == 0
	if len(snapshot.MissingNodes) > 0 {
		slog.Warn("при построении снимка выпали узлы NGP", "uids", snapshot.MissingNodes)
	}
	if len(snapshot.Cameras) == 0 && len(snapshot.Devices) > 0 {
		slog.Warn("камер нет, устройства есть", "devices", len(snapshot.Devices))
	}
	return snapshot, nil
}

// deviceSource — чтение устройств по uid; SnapshotSource и CameraSource подходят.
type deviceSource interface {
	ListUnitsStream(ctx context.Context, uids []string, mask int32) (units []ngp.Unit, notFound []string, unreachable []string, err error)
}

// vmWithProperties — EUnitDisplayMode.VM_WITH_PROPERTIES: свойства без детей
// (../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:125-132).
const (
	vmWithProperties     = 1
	listRequestBatchSize = 2000
)

func snapshotDevice(nodeUID string, unit ngp.Unit) Device {
	device := Device{
		UID: unit.UID, NodeUID: nodeUID, Properties: unit.Properties, SecretsSet: unit.SecretsSet, ETag: unit.ConfigETag,
	}
	setDeviceChildren(&device, unit.DisplayName, unit.Children)
	return device
}

func setDeviceChildren(device *Device, name string, children []ngp.Unit) {
	device.Embedded = nil
	device.TextSources = nil
	for _, child := range children {
		if child.Type == "TextEventSource" {
			// Источник кассы (план 2.1, X9): ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:1662-1686, :1797-1812.
			sourceName := child.DisplayName
			if sourceName == "" {
				sourceName = name
			}
			device.TextSources = append(device.TextSources, TextSource{
				UID: child.UID, DeviceUID: device.UID, NodeUID: device.NodeUID, Name: sourceName,
				Enabled: child.Status == "UNIT_STATUS_ACTIVE",
			})
			continue
		}
		if child.Type == "EmbeddedStorage" {
			device.Embedded = append(device.Embedded, EmbeddedStorage{
				UID: child.UID, AccessPoint: child.AccessPoint, Name: child.DisplayName, Properties: child.Properties,
			})
		}
	}
}

// loadFullDevices дочитывает устройства по uid: укороченное устройство из детей узла не несёт
// user и password (план 1.1, раздел 3.2: login ← DeviceIpint.user). Без права настройки устройств
// NGP скрывает устройство по uid (../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:155-162): такое
// устройство остаётся укороченным, Full = false. Ошибка RPC не срывает снимок.
func loadFullDevices(ctx context.Context, src deviceSource, devices []Device) {
	if len(devices) == 0 {
		return
	}
	uids := make([]string, 0, len(devices))
	for _, device := range devices {
		uids = append(uids, device.UID)
	}
	var units []ngp.Unit
	for start := 0; start < len(uids); start += listRequestBatchSize {
		end := min(start+listRequestBatchSize, len(uids))
		// Полное устройство несёт EmbeddedStorage; свойства каналов читаются отдельным потоковым RPC.
		batch, _, _, err := src.ListUnitsStream(ctx, uids[start:end], 5)
		if err != nil {
			slog.Warn("чтение устройств NGP по uid не выполнено", "devices", len(uids), "error", err)
			return
		}
		units = append(units, batch...)
	}
	full := make(map[string]ngp.Unit, len(units))
	for _, unit := range units {
		if unit.Type == "DeviceIpint" && !unit.Stripped {
			full[unit.UID] = unit
		}
	}
	for i := range devices {
		if unit, ok := full[devices[i].UID]; ok {
			devices[i].Properties = unit.Properties
			devices[i].SecretsSet = unit.SecretsSet
			devices[i].Full = true
			setDeviceChildren(&devices[i], unit.DisplayName, unit.Children)
			if unit.ConfigETag != "" {
				devices[i].ETag = unit.ConfigETag
			}
		}
	}
}

// loadFullBindings дочитывает привязки ArchiveContext по uid (СП-1). Ребёнок хранилища у NGP укорочен:
// только archive_ref, archive_name и camera_ref (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:741-759);
// stream_index, streaming_id, prerecord_sec, day_depth и constant_recording NGP отдаёт только по uid привязки
// (там же, :606-660, :837-858; стенд — docs/dev-notes/работа/stand_streambind.out.txt:11-15).
// Привязка, которой нет в ответе, остаётся укороченной.
func loadFullBindings(ctx context.Context, src deviceSource, snapshot *Snapshot) error {
	bindings := snapshot.Bindings
	defer snapshot.mergeReplicas()
	uids := make([]string, 0, len(bindings))
	for _, binding := range bindings {
		if binding.UID != "" {
			uids = append(uids, binding.UID)
		}
	}
	if len(uids) == 0 {
		return nil
	}
	full := make(map[string]ngp.Unit, len(uids))
	for start := 0; start < len(uids); start += listRequestBatchSize {
		end := min(start+listRequestBatchSize, len(uids))
		batch, _, _, err := src.ListUnitsStream(ctx, uids[start:end], vmWithProperties)
		if err != nil {
			return fmt.Errorf("чтение привязок архива: %w", err)
		}
		for _, unit := range batch {
			if unit.Type == "ArchiveContext" {
				full[unit.UID] = unit
			}
		}
	}
	for i := range bindings {
		if unit, ok := full[bindings[i].UID]; ok {
			bindings[i].Properties = unit.Properties
		}
	}
	return nil
}

// snapshotCamera переводит камеру ListCameras или BatchGetCameras в камеру снимка.
func snapshotCamera(camera ngp.Camera) Camera {
	converted := Camera{
		AccessPoint:          camera.AccessPoint,
		DeviceID:             camera.DeviceID,
		Name:                 camera.DisplayName,
		DisplayID:            camera.DisplayID,
		IPAddress:            camera.IPAddress,
		Port:                 camera.Port,
		Vendor:               camera.Vendor,
		Model:                camera.Model,
		GroupIDs:             append([]string(nil), camera.GroupIDs...),
		Enabled:              camera.Enabled,
		Activated:            camera.Activated,
		Telemetry:            camera.Telemetry,
		TelemetryAccessPoint: camera.TelemetryAccessPoint,
		TelemetryEnabled:     camera.TelemetryEnabled,
		PresetMax:            camera.PresetMax,
		DefaultArchive:       camera.DefaultArchive,
	}
	for _, binding := range camera.ArchiveBindings {
		converted.ArchiveBindings = append(converted.ArchiveBindings, ArchiveBindingState{
			StorageUID: binding.StorageUID, Replica: binding.Replica, Origin: binding.Origin,
		})
	}
	for i, stream := range camera.Streams {
		converted.Streams = append(converted.Streams, Stream{
			AccessPoint: stream.AccessPoint,
			DisplayName: stream.DisplayName,
			DisplayID:   stream.DisplayID,
			FPS:         stream.FPS,
			Number:      i + 1,
		})
	}
	return converted
}

// channelSource — чтение пакета видеоканалов; SnapshotSource и CameraSource подходят.
type channelSource interface {
	ListUnitsByAccessPointsStream(ctx context.Context, accessPoints []string, mask int32) (units []ngp.Unit, notFound []string, unreachable []string, err error)
}

func loadChannelBatch(ctx context.Context, src channelSource, snapshot *Snapshot) {
	accessPoints := make([]string, 0, len(snapshot.Cameras))
	cameraByAP := make(map[string]int, len(snapshot.Cameras))
	type streamRef struct {
		camera int
		stream int
	}
	streamByAP := map[string]streamRef{}
	streamCount := 0
	for i, camera := range snapshot.Cameras {
		accessPoints = append(accessPoints, camera.AccessPoint)
		cameraByAP[camera.AccessPoint] = i
		for j, stream := range camera.Streams {
			streamByAP[stream.AccessPoint] = streamRef{camera: i, stream: j}
			streamCount++
		}
	}
	if len(accessPoints) == 0 {
		return
	}
	var channels []ngp.Unit
	var notFound, unreachable []string
	var err error
	for start := 0; start < len(accessPoints); start += listRequestBatchSize {
		end := min(start+listRequestBatchSize, len(accessPoints))
		var batchChannels []ngp.Unit
		var batchNotFound, batchUnreachable []string
		batchChannels, batchNotFound, batchUnreachable, err = src.ListUnitsByAccessPointsStream(ctx, accessPoints[start:end], 5)
		channels = append(channels, batchChannels...)
		notFound = append(notFound, batchNotFound...)
		unreachable = append(unreachable, batchUnreachable...)
		if err != nil {
			break
		}
	}
	outcome := "ok"
	if err != nil || len(notFound) > 0 || len(unreachable) > 0 {
		outcome = "error"
		if errors.Is(err, context.DeadlineExceeded) {
			outcome = "timeout"
		}
	}
	if outcome != "ok" {
		slog.Warn("пакетное чтение видеоканалов NGP не выполнено",
			"access_points", len(accessPoints), "outcome", outcome,
			"not_found", len(notFound), "unreachable", len(unreachable))
		return
	}
	slog.Info("пакетное чтение видеоканалов NGP выполнено",
		"access_points", len(accessPoints), "outcome", outcome, "streams", streamCount)
	for _, channel := range channels {
		cameraIndex, ok := cameraByAP[channel.AccessPoint]
		if !ok {
			continue
		}
		snapshot.Cameras[cameraIndex].ChannelProperties = channel.Properties
		snapshot.Cameras[cameraIndex].ChannelUID = channel.UID
		snapshot.Cameras[cameraIndex].ChannelLoaded = true
		for _, child := range channel.Children {
			if child.Type == "PrivacyMask" {
				// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:533-560 — дочерний PrivacyMask канала.
				polygon, ok := child.Properties["privacy_mask"].(ngp.SimplePolygon)
				if !ok {
					continue
				}
				mask := PrivacyMask{UID: child.UID}
				mask.Type, _ = child.Properties["privacy_mask_type"].(int32)
				// З4-3: NGP не проверяет координаты и хранит NaN и ±Inf от другого клиента. encoding/json
				// такое число не кодирует, и построение индекса падает целиком: нечисловую точку отбрасываем.
				// Прочее, в том числе вне пределов 0–1 и сверх 64 точек, отдаём как есть.
				for _, point := range polygon.Points {
					if !finite(point.X) || !finite(point.Y) {
						continue
					}
					mask.Points = append(mask.Points, [2]float64{point.X, point.Y})
				}
				snapshot.Cameras[cameraIndex].PrivacyMasks = append(snapshot.Cameras[cameraIndex].PrivacyMasks, mask)
				continue
			}
			if child.Type != "Streaming" {
				continue
			}
			ref, ok := streamByAP[child.AccessPoint]
			if !ok {
				continue
			}
			snapshot.Cameras[ref.camera].Streams[ref.stream].UID = child.UID
			snapshot.Cameras[ref.camera].Streams[ref.stream].Properties = child.Properties
		}
	}
}

func applyDetectorGroups(snapshot *Snapshot, cameras []ngp.Camera) {
	byAccessPoint := map[string]ngp.Detector{}
	for _, camera := range cameras {
		for _, detector := range camera.Detectors {
			byAccessPoint[detector.AccessPoint] = detector
		}
	}
	for i := range snapshot.Detectors {
		// Н-26: связываем только точным access_point; детекторы ListCameras без пары не создают объектов.
		domainDetector, ok := byAccessPoint[snapshot.Detectors[i].AccessPoint]
		if !ok {
			continue
		}
		// NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.proto:153-178.
		for _, group := range domainDetector.Groups {
			switch group {
			case "DG_MOTION_DETECTOR":
				snapshot.Detectors[i].Kind = "motion"
			case "DG_LPR_DETECTOR":
				snapshot.Detectors[i].Kind = "lpr"
			}
		}
	}
}

func domainFromRoots(roots []ngp.Unit) (Domain, []Node, error) {
	var domains []ngp.Unit
	var walk func([]ngp.Unit)
	walk = func(units []ngp.Unit) {
		for _, unit := range units {
			if unit.Type == "Domain" {
				domains = append(domains, unit)
				continue
			}
			walk(unit.Children)
		}
	}
	walk(roots)
	if len(domains) != 1 {
		return Domain{}, nil, fmt.Errorf("в корне NGP найдено доменов: %d, ожидали 1", len(domains))
	}
	domain := Domain{UID: domains[0].UID, Name: domains[0].DisplayName}
	var nodes []Node
	for _, child := range domains[0].Children {
		if child.Type == "Node" {
			nodes = append(nodes, Node{UID: child.UID, Name: child.DisplayName, Allocated: true})
		}
	}
	return domain, nodes, nil
}

func volumeProperties(unit ngp.Unit) map[string]any {
	properties := cloneProperties(unit.Properties)
	if properties == nil {
		properties = map[string]any{}
	}
	// В-В2: том с autoMount=false NGP отдаёт как UNIT_STATUS_INACTIVE
	// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1958); в контракте это off.
	// Т2-1: остальные state и usedPercent индекс не придумывает — их читает GetVolumesState
	// при ответе (internal/httpapi/units.go, readVolumeStates): стенд держит том в ошибке,
	// а прежнее ready по умолчанию показывало его исправным (stand_t2_volumes.out.txt:85, :115).
	if _, ok := properties["state"]; !ok && unit.Status == "UNIT_STATUS_INACTIVE" {
		properties["state"] = "off"
	}
	if readonly, ok := properties["readonly"].(bool); ok {
		properties["writeStopped"] = readonly
	}
	return properties
}

// loadTextSources берёт источники кассы (план 2.1, X9) у устройств без камер: дети TextEventSource
// пришли в том же чтении полного устройства, что и EmbeddedStorage (loadFullDevices), — отдельного RPC нет.
func loadTextSources(snapshot *Snapshot, missingNodes map[string]bool) {
	withCamera := make(map[string]bool, len(snapshot.Cameras))
	for _, camera := range snapshot.Cameras {
		withCamera[camera.DeviceID] = true
	}
	for _, device := range snapshot.Devices {
		if withCamera[device.UID] || missingNodes[device.NodeUID] {
			continue
		}
		snapshot.TextSources = append(snapshot.TextSources, device.TextSources...)
	}
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

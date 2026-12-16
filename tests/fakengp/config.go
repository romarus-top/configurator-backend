package fakengp

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"fmt"
	"hash/maphash"
	"math"
	"strconv"
	"strings"
	"unsafe"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	primitivepb "configurator-backend/gen/ngp/axxonsoft/bl/primitive"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
)

const rootUID = "root"

// ListUnits с пустым списком возвращает корень root.
func (s *Server) ListUnits(ctx context.Context, req *configpb.ListUnitsRequest) (*configpb.ListUnitsResponse, error) {
	caller := s.configCaller(ctx)
	uids := req.GetUnitUids()
	if len(uids) == 0 {
		// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:557-558
		uids = []string{rootUID}
	}
	// ChangeConfig меняет карты хранилища на месте под s.mu: обход держит блокировку до конца.
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.store
	idx := s.configIndex(st)
	resp := &configpb.ListUnitsResponse{}
	seen := map[string]bool{} // повтор uid в ответе не нужен: NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:1756
	for _, uid := range uids {
		if seen[uid] {
			continue
		}
		seen[uid] = true
		if uid == rootUID {
			resp.Units = append(resp.Units, s.rootUnit(st))
			continue
		}
		if s.unreachableUID(st, idx, uid) {
			// Н-5: объект неизвестного или недоступного узла возвращается отдельно, статус gRPC остаётся OK.
			// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:536-544
			resp.UnreachableObjects = append(resp.UnreachableObjects, uid)
			continue
		}
		if u := s.lookup(st, idx, uid, req.GetDisplayMode(), caller); u != nil {
			resp.Units = append(resp.Units, u)
			continue
		}
		// Н-5: несуществующий объект живого узла уходит в not_found_objects.
		// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:609-613. Туда же — точка доступа
		// видеоканала по uid, как на стенде (docs/dev-notes/работа/stand_ch2_read.out.txt:25-26).
		resp.NotFoundObjects = append(resp.NotFoundObjects, uid)
	}
	return resp, nil
}

// ListUnitsStream отдаёт тот же снимок, что ListUnits, порциями верхних объектов.
// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:1776-1805 — потоковая форма ListUnits.
func (s *Server) ListUnitsStream(req *configpb.ListUnitsStreamRequest, stream configpb.ConfigurationService_ListUnitsStreamServer) error {
	if len(req.GetUnitUids()) == 0 {
		// Пустой список — пустой поток, корень не подставляется, в отличие от ListUnits:
		// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:1765-1770 (стенд С, 2026-11-24).
		return nil
	}
	resp, err := s.ListUnits(stream.Context(), &configpb.ListUnitsRequest{
		UnitUids: req.GetUnitUids(), DisplayMode: req.GetDisplayMode(),
	})
	if err != nil {
		return err
	}
	return sendListUnits(stream, resp, int(req.GetPortionSize()))
}

type listUnitsSendStream interface {
	Send(*configpb.ListUnitsResponse) error
}

func sendListUnits(stream listUnitsSendStream, resp *configpb.ListUnitsResponse, portionSize int) error {
	if portionSize <= 0 {
		// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:1764 — порция по умолчанию 100.
		portionSize = 100
	}
	var messages []*configpb.ListUnitsResponse
	for start := 0; start < len(resp.GetUnits()) || start == 0; start += portionSize {
		end := min(start+portionSize, len(resp.GetUnits()))
		portion := &configpb.ListUnitsResponse{Units: resp.GetUnits()[start:end]}
		if start == 0 {
			portion.NotFoundObjects = resp.GetNotFoundObjects()
			portion.UnreachableObjects = resp.GetUnreachableObjects()
			portion.ExternEnumConstraints = resp.GetExternEnumConstraints()
		}
		messages = append(messages, splitListUnitsBySize(portion)...)
		if end == len(resp.GetUnits()) {
			break
		}
	}
	for i, message := range messages {
		message.MoreData = i < len(messages)-1
		if err := stream.Send(message); err != nil {
			return err
		}
	}
	return nil
}

func splitListUnitsBySize(resp *configpb.ListUnitsResponse) []*configpb.ListUnitsResponse {
	const maxBytes = 4 * 1024 * 1024
	remaining := resp.GetUnits()
	if len(remaining) == 0 {
		return []*configpb.ListUnitsResponse{resp}
	}
	var chunks []*configpb.ListUnitsResponse
	for len(remaining) > 0 {
		byteSize := 0
		count := 0
		for count < len(remaining) {
			byteSize += proto.Size(remaining[count])
			if byteSize > maxBytes {
				if count == 0 {
					count = 1
				}
				break
			}
			count++
		}
		chunk := &configpb.ListUnitsResponse{}
		if len(chunks) == 0 {
			chunk.NotFoundObjects = resp.GetNotFoundObjects()
			chunk.UnreachableObjects = resp.GetUnreachableObjects()
			chunk.ExternEnumConstraints = resp.GetExternEnumConstraints()
		}
		chunk.Units = remaining[:count]
		chunks = append(chunks, chunk)
		remaining = remaining[count:]
	}
	// NGP: ../ngp.axxon/BL/NativeBL/Chunker.h:18-72 — суммируются только верхние UnitDescriptor;
	// один большой объект и его дети не делятся.
	return chunks
}

// ListUnitsByAccessPoints отдаёт видеоканалы по точкам доступа камер.
func (s *Server) ListUnitsByAccessPoints(ctx context.Context, req *configpb.ListUnitsByAccessPointsRequest) (*configpb.ListUnitsResponse, error) {
	caller := s.configCaller(ctx)
	// ChangeConfig меняет карты хранилища на месте под s.mu: обход держит блокировку до конца.
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.store
	idx := s.configIndex(st)
	roles := caller.roleIDs
	noDeviceSetup := !s.hasFeatureRoles(roles, securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP)
	noArchiveSetup := !s.hasFeatureRoles(roles, securitypb.EFeatureAccess_FEATURE_ACCESS_ARCHIVES_SETUP)
	resp := &configpb.ListUnitsResponse{}
	seen := map[string]bool{}
	for _, accessPoint := range req.GetAccessPoints() {
		if seen[accessPoint] {
			continue
		}
		seen[accessPoint] = true
		if embeddedUID := embeddedStorageUIDFromAP(accessPoint); embeddedUID != "" {
			// Стенд: docs/dev-notes/работа/stand_edge.out.txt:310-311,453-454 — без device setup не переводится точка;
			// после removed и без archive setup читается тот же EmbeddedStorage (:177-178,331-336).
			if noDeviceSetup {
				resp.NotFoundObjects = append(resp.NotFoundObjects, accessPoint)
				continue
			}
			embedded := idx.embeddedByAP[accessPoint]
			var camera *Camera
			if embedded != nil {
				camera = idx.byDevice[embedded.DeviceUID]
			}
			if embedded == nil || camera == nil {
				resp.NotFoundObjects = append(resp.NotFoundObjects, embeddedUID)
				continue
			}
			if s.unreachableUID(st, idx, embedded.UID) {
				resp.UnreachableObjects = append(resp.UnreachableObjects, accessPoint)
				continue
			}
			resp.Units = append(resp.Units, embeddedStorageUnit(*embedded, *camera, withProperties(req.GetDisplayMode()), s.cameraAccessRoles(roles, *camera) < securitypb.ECameraAccess_CAMERA_ACCESS_FULL, st.Hidden[camera.VideoAP]))
			continue
		}
		storage := idx.storageByAP[accessPoint]
		if storage == nil && strings.HasSuffix(accessPoint, storageAPSuffix) && strings.Contains(accessPoint, "/MultimediaStorage.") {
			// Р1-1, Н-В1: право проверяется до перевода точки (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:849-865);
			// переведённый uid хранилища без пакета — в not_found_objects (:862-894).
			if noArchiveSetup {
				resp.NotFoundObjects = append(resp.NotFoundObjects, accessPoint)
			} else {
				resp.NotFoundObjects = append(resp.NotFoundObjects, strings.TrimSuffix(accessPoint, storageAPSuffix))
			}
			continue
		}
		if storage != nil && noArchiveSetup {
			// Ч3-2: NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:862-865 — без права точка доступа
			// хранилища в not_found_objects.
			resp.NotFoundObjects = append(resp.NotFoundObjects, accessPoint)
			continue
		}
		if storage != nil {
			// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:584-613 — по точке доступа вызывается обычный ListUnit.
			if s.unreachableUID(st, idx, storage.UID) {
				resp.UnreachableObjects = append(resp.UnreachableObjects, accessPoint)
				continue
			}
			resp.Units = append(resp.Units, storageFromStore(idx, *storage, req.GetDisplayMode()))
			continue
		}
		if noDeviceSetup {
			// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:175-178,
			// ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:1942-1945 — без права точка доступа в not_found_objects.
			resp.NotFoundObjects = append(resp.NotFoundObjects, accessPoint)
			continue
		}
		found := idx.byVideoAP[accessPoint]
		if found != nil && found.NodeUID == "" {
			found = nil
		}
		if found == nil {
			// Р1-1, Н-В1: точку видеоканала NGP переводит в uid VideoChannel.<канал>
			// (../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:1980-1993), и ненайденным идёт он
			// (IpintConfigurator.cpp:261-272, :520-538); стенд — stand_r1_limits.out.txt:25.
			// Точку не того вида NGP не переводит и отклоняет как есть (IpintConfigurator.cpp:180-192).
			if uid := videoChannelUIDFromAP(accessPoint); uid != "" {
				resp.NotFoundObjects = append(resp.NotFoundObjects, uid)
			} else {
				resp.NotFoundObjects = append(resp.NotFoundObjects, accessPoint)
			}
			continue
		}
		if s.unreachableUID(st, idx, found.DeviceUID) {
			resp.UnreachableObjects = append(resp.UnreachableObjects, accessPoint)
			continue
		}
		resp.Units = append(resp.Units, s.configVideoChannel(st, *found, false, req.GetDisplayMode(), caller))
	}
	return resp, nil
}

// ListUnitsByAccessPointsStream отдаёт ответы на порции входных AP, включая отказы.
// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:1974-2009 — порция входных AP, затем разбиение по размеру.
func (s *Server) ListUnitsByAccessPointsStream(req *configpb.ListUnitsByAccessPointsStreamRequest, stream configpb.ConfigurationService_ListUnitsByAccessPointsStreamServer) error {
	aps := req.GetAccessPoints()
	size := int(req.GetPortionSize())
	if size <= 0 {
		size = 100
	}
	s.control.mu.Lock()
	fault := s.control.apStream
	s.control.mu.Unlock()
	for start, portion := 0, 1; start < len(aps); start, portion = start+size, portion+1 {
		end := min(start+size, len(aps))
		batch := aps[start:end]
		var resp *configpb.ListUnitsResponse
		if portion == fault.UnreachablePortion {
			// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:1933-1938 — отказ узла отмечает AP как unreachable.
			resp = &configpb.ListUnitsResponse{UnreachableObjects: batch}
		} else {
			var err error
			resp, err = s.ListUnitsByAccessPoints(stream.Context(), &configpb.ListUnitsByAccessPointsRequest{
				AccessPoints: batch, DisplayMode: req.GetDisplayMode(),
			})
			if err != nil {
				return err
			}
		}
		chunks := splitListUnitsBySize(resp)
		for i, chunk := range chunks {
			chunk.MoreData = end < len(aps) || i < len(chunks)-1 || portion == fault.BreakAfterPortion
			if err := stream.Send(chunk); err != nil {
				return err
			}
		}
		if portion == fault.BreakAfterPortion {
			// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:1955-1963 — сбой чтения может завершить RPC ошибкой.
			return status.Error(codes.Unavailable, "поддельный NGP: обрыв потока AP")
		}
	}
	return nil
}

func withProperties(mode int32) bool {
	// NGP: ../ngp.axxon/BL/NativeBL/UnitConfigurator.cpp:29-43
	return mode == 0 || mode&int32(configpb.EUnitDisplayMode_VM_WITH_PROPERTIES) != 0 ||
		mode&int32(configpb.EUnitDisplayMode_VM_WITH_PROPERTY_RANGES) != 0
}

func withSubunits(mode int32) bool {
	// NGP: ../ngp.axxon/BL/NativeBL/UnitConfigurator.cpp:45-51
	return mode == 0 || mode&int32(configpb.EUnitDisplayMode_VM_WITH_SUB_UNITS) != 0
}

func (s *Server) unreachableUID(st *Store, idx *configStoreIndex, uid string) bool {
	if st != nil {
		if unit, ok := st.byUID[uid]; ok && unit.Kind == "server" && unit.Props["allocated"] != true {
			// Ч2-2: свободный узел по uid NGP отдаёт в unreachable_objects, как узел вне домена
			// (docs/dev-notes/работа/stand_ch2_read.out.txt:23-24); ветка hosts/<имя> ниже — так же.
			return true
		}
	}
	if node, ok := idx.nodeForUID(st, uid); ok {
		return node != "" && s.nodeUnavailable(node)
	}

	// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:519-544 — неизвестный узел маршрутизации даёт unreachable.
	rest, ok := strings.CutPrefix(uid, "hosts/")
	if !ok {
		return false
	}
	node, _, _ := strings.Cut(rest, "/")
	if node == "" {
		return false
	}
	if s.nodeUnavailable(node) {
		return true
	}
	if st == nil {
		for _, known := range s.opts.Nodes {
			if node == known {
				return false
			}
		}
		return true
	}
	for _, unit := range st.Units {
		if unit.Kind == "server" && unit.UID == node && unit.Props["allocated"] == true {
			return false
		}
	}
	return true
}

func (s *Server) nodeUnavailable(nodeUID string) bool {
	for _, unavailable := range s.opts.UnavailableNodes {
		if nodeUID == unavailable {
			return true
		}
	}
	s.control.mu.Lock()
	offline := s.control.offlineNodes[nodeUID]
	s.control.mu.Unlock()
	return offline
}

// configStoreIndex строится на один RPC: большой набор нельзя обходить заново для каждого uid.
type configStoreIndex struct {
	byDevice              map[string]*Camera
	channelsByDevice      map[string][]*Camera
	byVideoAP             map[string]*Camera
	byChannel             map[string]*Camera
	byMicrophone          map[string]*Camera
	camerasByNode         map[string][]*Camera
	byStorage             map[string]*Storage
	storageByAP           map[string]*Storage
	storagesByNode        map[string][]*Storage
	embeddedByUID         map[string]*EmbeddedStorage
	embeddedByAP          map[string]*EmbeddedStorage
	embeddedByDevice      map[string]*EmbeddedStorage
	byVolume              map[string]*Volume
	volumesByStorage      map[string][]*Volume
	byBinding             map[string]*Binding
	bindingsByStorage     map[string][]*Binding
	byReplication         map[string]*Replication
	replicationsByStorage map[string][]*Replication
	cameraHasNode         map[string]bool
	byDetector            map[string]*Detector
	detectorsByNode       map[string][]*Detector
}

// configIndex — индекс набора для RPC, построенный заново, только если набор изменился. Вызывается под s.mu.
// На 250 000 камер newConfigStoreIndex идёт ~1,4 с и делал точечное чтение одной камеры дороже
// пересборки (замер БД-4); настоящий NGP читает объект по uid без обхода всего домена.
// Правок набора много и в разных местах, поэтому изменение ловит отпечаток: срезы набора
// (длина и начало массива — индекс держит указатели в них) и все ключи, по которым строится индекс.
func (s *Server) configIndex(st *Store) *configStoreIndex {
	fp := configFingerprint(st)
	if s.configIdx != nil && s.configIdxFP == fp {
		return s.configIdx
	}
	s.configIdx, s.configIdxFP = newConfigStoreIndex(st), fp
	return s.configIdx
}

func configFingerprint(st *Store) uint64 {
	if st == nil {
		return 0
	}
	var h maphash.Hash
	h.SetSeed(configSeed)
	sep := func(parts ...string) {
		for _, part := range parts {
			h.WriteString(part)
			h.WriteByte(0)
		}
	}
	slice := func(n int, first unsafe.Pointer) {
		sep(strconv.Itoa(n), strconv.FormatUint(uint64(uintptr(first)), 16))
	}
	sep(strconv.FormatUint(uint64(uintptr(unsafe.Pointer(st))), 16))
	slice(len(st.Cameras), unsafe.Pointer(unsafe.SliceData(st.Cameras)))
	for i := range st.Cameras {
		c := &st.Cameras[i]
		sep(c.DeviceUID, strconv.Itoa(c.ChannelNumber), c.VideoAP, c.NodeUID, strconv.FormatBool(c.MicrophoneName != ""))
	}
	slice(len(st.Storages), unsafe.Pointer(unsafe.SliceData(st.Storages)))
	for i := range st.Storages {
		sep(st.Storages[i].UID, st.Storages[i].NodeUID)
	}
	slice(len(st.EmbeddedStorages), unsafe.Pointer(unsafe.SliceData(st.EmbeddedStorages)))
	for i := range st.EmbeddedStorages {
		sep(st.EmbeddedStorages[i].UID, st.EmbeddedStorages[i].AccessPoint, st.EmbeddedStorages[i].DeviceUID, st.EmbeddedStorages[i].NodeUID)
	}
	slice(len(st.Volumes), unsafe.Pointer(unsafe.SliceData(st.Volumes)))
	for i := range st.Volumes {
		sep(st.Volumes[i].UID, st.Volumes[i].StorageUID)
	}
	slice(len(st.Bindings), unsafe.Pointer(unsafe.SliceData(st.Bindings)))
	for i := range st.Bindings {
		sep(st.Bindings[i].StorageUID, st.Bindings[i].CameraRef)
	}
	slice(len(st.Replications), unsafe.Pointer(unsafe.SliceData(st.Replications)))
	for i := range st.Replications {
		sep(st.Replications[i].UID, st.Replications[i].StorageUID, st.Replications[i].CameraRef)
	}
	slice(len(st.Detectors), unsafe.Pointer(unsafe.SliceData(st.Detectors)))
	for i := range st.Detectors {
		sep(st.Detectors[i].UID, st.Detectors[i].NodeUID)
	}
	return h.Sum64()
}

var configSeed = maphash.MakeSeed()

func newConfigStoreIndex(st *Store) *configStoreIndex {
	idx := &configStoreIndex{
		byDevice: map[string]*Camera{}, channelsByDevice: map[string][]*Camera{},
		byVideoAP: map[string]*Camera{}, byChannel: map[string]*Camera{}, byMicrophone: map[string]*Camera{},
		camerasByNode: map[string][]*Camera{}, byStorage: map[string]*Storage{}, storageByAP: map[string]*Storage{},
		storagesByNode: map[string][]*Storage{}, embeddedByUID: map[string]*EmbeddedStorage{},
		embeddedByAP: map[string]*EmbeddedStorage{}, embeddedByDevice: map[string]*EmbeddedStorage{}, byVolume: map[string]*Volume{},
		volumesByStorage: map[string][]*Volume{}, byBinding: map[string]*Binding{},
		bindingsByStorage: map[string][]*Binding{}, byReplication: map[string]*Replication{},
		replicationsByStorage: map[string][]*Replication{}, cameraHasNode: map[string]bool{},
		byDetector: map[string]*Detector{}, detectorsByNode: map[string][]*Detector{},
	}
	if st == nil {
		return idx
	}
	for i := range st.Cameras {
		camera := &st.Cameras[i]
		if idx.byDevice[camera.DeviceUID] == nil {
			idx.byDevice[camera.DeviceUID] = camera
		}
		idx.channelsByDevice[camera.DeviceUID] = append(idx.channelsByDevice[camera.DeviceUID], camera)
		idx.byVideoAP[camera.VideoAP] = camera
		idx.byChannel[videoChannelUID(*camera)] = camera
		if camera.MicrophoneName != "" {
			idx.byMicrophone[microphoneUID(*camera)] = camera
		}
		idx.camerasByNode[camera.NodeUID] = append(idx.camerasByNode[camera.NodeUID], camera)
		idx.cameraHasNode[camera.VideoAP] = camera.NodeUID != ""
	}
	for i := range st.Storages {
		storage := &st.Storages[i]
		idx.byStorage[storage.UID] = storage
		idx.storageByAP[storage.UID+"/MultimediaStorage"] = storage
		idx.storagesByNode[storage.NodeUID] = append(idx.storagesByNode[storage.NodeUID], storage)
	}
	for i := range st.EmbeddedStorages {
		storage := &st.EmbeddedStorages[i]
		idx.embeddedByUID[storage.UID] = storage
		idx.embeddedByAP[storage.AccessPoint] = storage
		idx.embeddedByDevice[storage.DeviceUID] = storage
	}
	for i := range st.Volumes {
		volume := &st.Volumes[i]
		idx.byVolume[volume.UID] = volume
		idx.volumesByStorage[volume.StorageUID] = append(idx.volumesByStorage[volume.StorageUID], volume)
	}
	for i := range st.Bindings {
		binding := &st.Bindings[i]
		idx.byBinding[archiveContextUID(binding.StorageUID, binding.CameraRef)] = binding
		idx.bindingsByStorage[binding.StorageUID] = append(idx.bindingsByStorage[binding.StorageUID], binding)
	}
	for i := range st.Replications {
		replication := &st.Replications[i]
		idx.byReplication[replication.UID] = replication
		idx.replicationsByStorage[replication.StorageUID] = append(idx.replicationsByStorage[replication.StorageUID], replication)
	}
	for i := range st.Detectors {
		detector := &st.Detectors[i]
		idx.byDetector[detector.UID] = detector
		idx.detectorsByNode[detector.NodeUID] = append(idx.detectorsByNode[detector.NodeUID], detector)
	}
	return idx
}

func (idx *configStoreIndex) addCamera(camera *Camera) {
	if idx.byDevice[camera.DeviceUID] == nil {
		idx.byDevice[camera.DeviceUID] = camera
	}
	idx.channelsByDevice[camera.DeviceUID] = append(idx.channelsByDevice[camera.DeviceUID], camera)
	idx.byVideoAP[camera.VideoAP] = camera
	idx.byChannel[videoChannelUID(*camera)] = camera
	if camera.MicrophoneName != "" {
		idx.byMicrophone[microphoneUID(*camera)] = camera
	}
	idx.camerasByNode[camera.NodeUID] = append(idx.camerasByNode[camera.NodeUID], camera)
	idx.cameraHasNode[camera.VideoAP] = camera.NodeUID != ""
}

func (idx *configStoreIndex) addEmbeddedStorage(storage *EmbeddedStorage) {
	idx.embeddedByUID[storage.UID] = storage
	idx.embeddedByAP[storage.AccessPoint] = storage
	idx.embeddedByDevice[storage.DeviceUID] = storage
}

func (idx *configStoreIndex) addBinding(binding *Binding) {
	idx.byBinding[archiveContextUID(binding.StorageUID, binding.CameraRef)] = binding
	idx.bindingsByStorage[binding.StorageUID] = append(idx.bindingsByStorage[binding.StorageUID], binding)
}

// deviceUID — uid пути DeviceIpint: устройство, видеоканал, микрофон и встроенное хранилище.
func (idx *configStoreIndex) deviceUID(uid string) bool {
	return idx.byDevice[uid] != nil || idx.byChannel[uid] != nil || idx.byMicrophone[uid] != nil || idx.embeddedByUID[uid] != nil
}

// archiveUID — uid пути MultimediaStorage: хранилище, том, привязка.
func (idx *configStoreIndex) archiveUID(uid string) bool {
	return idx.byStorage[uid] != nil || idx.byVolume[uid] != nil || idx.byBinding[uid] != nil || idx.byReplication[uid] != nil
}

func (idx *configStoreIndex) nodeForUID(st *Store, uid string) (string, bool) {
	if st == nil {
		return "", false
	}
	if unit, ok := st.byUID[uid]; ok && unit.Kind == "server" {
		return unit.UID, true
	}
	for _, byUID := range []map[string]*Camera{idx.byDevice, idx.byVideoAP, idx.byChannel, idx.byMicrophone} {
		if camera := byUID[uid]; camera != nil {
			return camera.NodeUID, true
		}
	}
	if storage := idx.embeddedByUID[uid]; storage != nil {
		return storage.NodeUID, true
	}
	if storage := idx.byStorage[uid]; storage != nil {
		return storage.NodeUID, true
	}
	if volume := idx.byVolume[uid]; volume != nil {
		if storage := idx.byStorage[volume.StorageUID]; storage != nil {
			return storage.NodeUID, true
		}
		return "", false
	}
	if binding := idx.byBinding[uid]; binding != nil {
		if storage := idx.byStorage[binding.StorageUID]; storage != nil {
			return storage.NodeUID, true
		}
		return "", false
	}
	if replication := idx.byReplication[uid]; replication != nil {
		if storage := idx.byStorage[replication.StorageUID]; storage != nil {
			return storage.NodeUID, true
		}
		return "", false
	}
	if detector := idx.byDetector[uid]; detector != nil {
		return detector.NodeUID, true
	}
	return "", false
}

// rootUnit собирает root → домен → узлы. Маска display_mode на корень не действует (Н-1).
// domainNames — имя и uid домена корня: uid из набора или domains/<GUID> из Options.DomainGUID.
// Стенд: uid домена — domains/<GUID>, имя — только в display_name (Ч2-1,
// docs/dev-notes/стенд-проверки-находки.md:13).
func (s *Server) domainNames(st *Store) (name, domainUID string) {
	name = s.opts.DomainName
	if st != nil {
		if st.DomainDisplayName != "" {
			name = st.DomainDisplayName
		} else if st.Domain != "" {
			name = st.Domain
		}
		for _, unit := range st.Units {
			if unit.Kind == "domain" {
				domainUID = unit.UID
				break
			}
		}
	}
	if domainUID == "" {
		domainUID = "domains/" + s.opts.DomainGUID
	}
	return name, domainUID
}

func (s *Server) rootUnit(st *Store) *configpb.UnitDescriptor {
	// NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:81-98 (поля корня)
	root := &configpb.UnitDescriptor{Uid: rootUID, DisplayId: rootUID, Type: rootUID}

	// NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:208-239 (домен и узлы)
	name, domainUID := s.domainNames(st)
	// Ч2-1: display_id домена — его GUID, как на стенде; uid из набора по-прежнему главнее.
	dom := &configpb.UnitDescriptor{
		Type:        "Domain", // NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:26
		DisplayId:   strings.TrimPrefix(domainUID, "domains/"),
		Uid:         domainUID,
		DisplayName: name,
		Status:      configpb.EUnitStatus_UNIT_STATUS_ACTIVE,
		// UNVERIFIED: тип свойства display_name — "string"; в C++ его даёт addStringPropLocalized, тело не читали.
		Properties: []*configpb.PropertyDescriptor{{
			Id:    "display_name",
			Type:  "string",
			Value: &configpb.PropertyDescriptor_ValueString{ValueString: name},
		}},
	}
	if st != nil {
		for _, unit := range st.Units {
			if unit.Kind == "server" && unit.Props["allocated"] == true && !s.nodeInTransitionLocked(unit.UID) {
				// NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:233 — uid узла домена hosts/<имя>.
				node := nodeUnit("hosts/"+unit.UID, unit.Name, true)
				if s.nodeUnavailable(unit.UID) {
					// NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:227-239 — узел остаётся в домене со статусом INACTIVE.
					node.Status = configpb.EUnitStatus_UNIT_STATUS_INACTIVE
				}
				dom.Units = append(dom.Units, node)
			}
		}
	} else {
		for _, n := range s.opts.Nodes {
			node := nodeUnit("hosts/"+n, n, true)
			if s.nodeUnavailable(n) {
				node.Status = configpb.EUnitStatus_UNIT_STATUS_INACTIVE
			}
			dom.Units = append(dom.Units, node)
		}
	}
	root.Units = []*configpb.UnitDescriptor{dom}
	return root
}

func (s *Server) lookup(st *Store, idx *configStoreIndex, uid string, mode int32, caller token) *configpb.UnitDescriptor {
	roles := caller.roleIDs
	noDeviceSetup := !s.hasFeatureRoles(roles, securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP)
	noArchiveSetup := !s.hasFeatureRoles(roles, securitypb.EFeatureAccess_FEATURE_ACCESS_ARCHIVES_SETUP)
	if st == nil {
		for _, n := range s.opts.Nodes {
			if uid == "hosts/"+n {
				node := nodeUnit(uid, n, false)
				if withProperties(mode) {
					node.Properties = []*configpb.PropertyDescriptor{stringProperty("display_name", n)}
				}
				return node
			}
		}
		return nil
	}
	if unit, ok := st.byUID[uid]; ok && unit.Kind == "server" {
		return nodeFromStore(st, idx, unit, mode)
	}
	if device := st.posDevice(uid); device != nil {
		return posDeviceUnit(*device, false, withProperties(mode), withSubunits(mode))
	}
	if nodeName, ok := strings.CutPrefix(uid, "hosts/"); ok && !strings.Contains(nodeName, "/") {
		if unit, exists := st.byUID[nodeName]; exists && unit.Kind == "server" {
			return nodeFromStore(st, idx, unit, mode)
		}
	}
	// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:155-172, :466-493 — вложенный поток проходит тот же барьер.
	streamChannel, streamSuffix, isStream := strings.Cut(uid, "/Streaming.")
	isStream = isStream && streamSuffix != "" && idx.byChannel[streamChannel] != nil
	if noDeviceSetup && (idx.deviceUID(uid) || isStream) {
		// Ч3-1: без права DeviceIpintConfigurator не принимает uid всего пути DeviceIpint (устройство,
		// канал, микрофон), и uid уходит в not_found_objects. Среди детей узла устройство остаётся:
		// NodeConfigurator право не проверяет (nodeFromStore).
		// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:125-131, :155-172; ConfigurationService.cpp:584-613.
		// Стенд: docs/dev-notes/работа/stand_ch3_rights.out.txt:89-102.
		return nil
	}
	if noArchiveSetup && idx.archiveUID(uid) {
		// Ч3-2: без права ArchiveConfigurator не принимает uid пути MultimediaStorage (хранилище, том,
		// привязка). NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:837-858.
		return nil
	}
	if storage := idx.embeddedByUID[uid]; storage != nil {
		if camera := idx.byDevice[storage.DeviceUID]; camera != nil && camera.NodeUID != "" {
			return embeddedStorageUnit(*storage, *camera, withProperties(mode), s.cameraAccessRoles(roles, *camera) < securitypb.ECameraAccess_CAMERA_ACCESS_FULL, st.Hidden[camera.VideoAP])
		}
		return nil
	}
	if camera := idx.byDevice[uid]; camera != nil && camera.NodeUID != "" {
		// NGP: ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:3316-3338 — для устройства
		// учитываются все его каналы, для каждого дочернего канала право вычисляется отдельно.
		access := securitypb.ECameraAccess_CAMERA_ACCESS_FORBID
		for _, channel := range idx.channelsByDevice[uid] {
			access = max(access, s.configCameraAccess(st, *channel, caller))
		}
		unit := cameraUnit(*camera, false, withProperties(mode), false)
		if withProperties(mode) && !unit.Stripped && len(unit.Properties) > 0 {
			// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:338-351 — параметры драйвера устройства.
			unit.Properties = append(unit.Properties, driverProperties(cameraDriverParams(*camera, drvDevice), camera.DriverValues, drvDevice+"/", withRanges(mode))...)
		}
		if mode&int32(configpb.EUnitDisplayMode_VM_WITH_FACTORY) != 0 && idx.embeddedByDevice[uid] == nil && hasEmbeddedStorageModel(*camera) {
			unit.Factory = append(unit.Factory, embeddedStorageFactory())
		}
		// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:311-320 — форма устройства
		// применяется только к самому дескриптору. У дочерних каналов своя проверка.
		applyCameraAccess(unit, access)
		if withSubunits(mode) {
			if storage := idx.embeddedByDevice[uid]; storage != nil {
				// Стенд: docs/dev-notes/работа/stand_edge.out.txt:24-26 — EmbeddedStorage идёт перед VideoChannel.
				unit.Units = append(unit.Units, embeddedStorageUnit(*storage, *camera, withProperties(mode), s.cameraAccessRoles(roles, *camera) < securitypb.ECameraAccess_CAMERA_ACCESS_FULL, false))
			}
			for _, channel := range idx.channelsByDevice[uid] {
				if channel.NodeUID != "" {
					// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:620-621, :839-853 — канал устройства укорочен.
					unit.Units = append(unit.Units, s.configVideoChannel(st, *channel, true, mode, caller))
				}
			}
		}
		return unit
	}
	if camera := idx.byChannel[uid]; camera != nil && camera.NodeUID != "" {
		return s.configVideoChannel(st, *camera, false, mode, caller)
	}
	if isStream {
		camera := idx.byChannel[streamChannel]
		for _, stream := range camera.Streams {
			if camera.NodeUID != "" && strconv.Itoa(stream.Number-1) == streamSuffix {
				unit := streamingUnit(*camera, stream, mode)
				applyCameraAccess(unit, s.configCameraAccess(st, *camera, caller))
				return unit
			}
		}
	}
	if camera := idx.byMicrophone[uid]; camera != nil && camera.NodeUID != "" {
		unit := microphoneUnit(*camera)
		s.applyMicrophoneAccess(unit, *camera, roles)
		applyCameraAccess(unit, s.configCameraAccess(st, *camera, caller))
		return unit
	}
	if storage := idx.byStorage[uid]; storage != nil {
		return storageFromStore(idx, *storage, mode)
	}
	if binding := idx.byBinding[uid]; binding != nil && idx.cameraHasNode[binding.CameraRef] {
		if storage := idx.byStorage[binding.StorageUID]; storage != nil {
			// З1-4: привязку по прямому uid NGP отдаёт, как ребёнка хранилища: ArchiveConfigurator
			// принимает uid MultimediaStorage.<id>/ArchiveContext.<id> (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:837-858;
			// стенд — docs/dev-notes/работа/stand_z1.out.txt:474-476).
			unit := archiveContextUnit(storageUnit(*storage, false), *binding, withProperties(mode), true)
			unit.Stripped = false
			return unit
		}
	}
	if replication := idx.byReplication[uid]; replication != nil {
		return replicationUnit(*replication, withProperties(mode))
	}
	if volume := idx.byVolume[uid]; volume != nil {
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:880-891, :2018-2042 — ArchiveConfigurator обслуживает uid тома.
		return volumeUnit(*volume, withProperties(mode))
	}
	if detector := idx.byDetector[uid]; detector != nil {
		// NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:689-704, :736-810 — DetectorConfigurator обслуживает uid детектора.
		unit := detectorUnit(*detector, withProperties(mode))
		unit.Stripped = false
		if withSubunits(mode) {
			// Стенд П-С-137: у трекера в детях — его поддетекторы AppDataDetector.
			for _, child := range idx.detectorsByNode[detector.NodeUID] {
				if child.ParentID == detector.UID {
					unit.Units = append(unit.Units, detectorUnit(*child, withProperties(mode)))
				}
			}
		}
		return unit
	}
	return nil
}

// nodeUnit — узел. NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:228-239
func nodeUnit(uid, name string, stripped bool) *configpb.UnitDescriptor {
	return &configpb.UnitDescriptor{
		Type:        "Node", // NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:27
		DisplayId:   name,
		Uid:         uid,
		DisplayName: name,
		Status:      configpb.EUnitStatus_UNIT_STATUS_ACTIVE,
		Stripped:    stripped,
	}
}

func nodeFromStore(st *Store, idx *configStoreIndex, unit Unit, mode int32) *configpb.UnitDescriptor {
	// NGP: ../ngp.axxon/BL/NativeBL/NodesConfigurator.cpp:130-166
	node := nodeUnit("hosts/"+unit.UID, unit.Name, false)
	if withProperties(mode) {
		node.Properties = []*configpb.PropertyDescriptor{stringProperty("display_name", unit.Name)}
	}
	if mode&int32(configpb.EUnitDisplayMode_VM_WITH_FACTORY) != 0 {
		// NGP: ../ngp.axxon/BL/NativeBL/NodesConfigurator.cpp:263-273,
		// ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:1558-1572 и
		// ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:3811-3829 — factory создания читается у узла.
		node.Factory = append(node.Factory,
			&configpb.UnitDescriptor{Type: "DeviceIpint"},
			&configpb.UnitDescriptor{Type: "MultimediaStorage", Properties: []*configpb.PropertyDescriptor{
				stringProperty("color", ""), stringProperty("storage_type", "block"),
			}},
		)
	}
	if !withSubunits(mode) {
		return node
	}
	seenDevices := map[string]bool{}
	for _, camera := range idx.camerasByNode[unit.UID] {
		if camera.NodeUID != "" && !seenDevices[camera.DeviceUID] {
			node.Units = append(node.Units, cameraUnit(*camera, true, withProperties(mode), st.Hidden[camera.VideoAP]))
			seenDevices[camera.DeviceUID] = true
		}
	}
	for _, storage := range idx.storagesByNode[unit.UID] {
		if storage.NodeUID != "" {
			node.Units = append(node.Units, storageUnit(*storage, true))
		}
	}
	for _, detector := range idx.detectorsByNode[unit.UID] {
		if detector.NodeUID != "" {
			node.Units = append(node.Units, detectorUnit(*detector, withProperties(mode)))
		}
	}
	for _, device := range st.PosDevices {
		if device.NodeUID == unit.UID {
			node.Units = append(node.Units, posDeviceUnit(device, true, withProperties(mode), false))
		}
	}
	return node
}

// cameraUnit — устройство DeviceIpint, а не видеоканал камеры из набора.
// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:2450-2496, :303-329
func cameraUnit(camera Camera, stripped, properties, hidden bool) *configpb.UnitDescriptor {
	unit := &configpb.UnitDescriptor{
		Uid:         camera.DeviceUID,
		AccessPoint: camera.DeviceUID,
		Type:        "DeviceIpint",
		Stripped:    stripped,
		ConfigEtag:  camera.ConfigETag,
	}
	// UNVERIFIED: укороченное (stripped) устройство скрытой камеры остаётся обычным; на стенде не проверено.
	if hidden && !stripped {
		// NGP: ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:2092-2101
		return unit
	}
	id, _ := camera.Props["identifier"].(string)
	unit.DisplayId = id
	unit.DisplayName = deviceDisplayName(camera)
	unit.Status = enabledStatus(camera.Props)
	if !properties {
		return unit
	}
	vendor, _ := camera.Props["vendor"].(string)
	model, _ := camera.Props["model"].(string)
	address, _ := camera.Props["ip"].(string)
	unit.Properties = []*configpb.PropertyDescriptor{
		stringProperty("vendor", vendor),
		stringProperty("model", model),
		// UNVERIFIED: в наборе нет отдельного отображаемого имени модели, используем model.
		stringProperty("model_display_name", model),
		stringProperty("address", address),
		intProperty("port", port(camera.Props)),
		stringProperty("display_id", id),
		stringProperty("display_name", deviceDisplayName(camera)),
	}
	if mac, ok := camera.DeviceProps["mac_address"].(string); ok {
		// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator_DeviceProperties.cpp:113.
		unit.Properties = append(unit.Properties, stringProperty("mac_address", mac))
	}
	if !stripped {
		user, ok := camera.DeviceProps["user"].(string)
		if !ok {
			// UNVERIFIED: фиксированные учётные данные по умолчанию сохранены для прежних тестов набора.
			user = "fake-camera-login"
		}
		password, ok := camera.DeviceProps["password"].(string)
		if !ok {
			password = "fake-camera-secret"
		}
		unit.Properties = append(unit.Properties,
			boolProperty("enabled", enabled(camera.Props)),
			stringProperty("user", user),
			secretStringProperty("password", password),
			// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator_DeviceProperties.cpp:40-46,110-118 — пустой пароль включает вход по умолчанию, свойство остаётся.
			boolProperty("useDefaultAuthentication", password == ""),
		)
	}
	return unit
}

func videoChannelUID(camera Camera) string {
	// UNVERIFIED: у обычной камеры набора канал 0; второй канал нужен только fixturePatch T-01б.
	return fmt.Sprintf("%s/VideoChannel.%d", camera.DeviceUID, camera.ChannelNumber)
}

func microphoneUID(camera Camera) string {
	// UNVERIFIED: тестовый микрофон имеет индекс 0 в пакете устройства.
	return camera.DeviceUID + "/Microphone.0"
}

// rawChannelDisplayID — сырое свойство display_id видеоканала; "" — свойства нет.
// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:644-658 — у многоканального устройства свойство есть всегда,
// пустое сохранённое значение заменяет номер канала; у одноканального — только непустое сохранённое.
func rawChannelDisplayID(camera Camera) string {
	value, _ := camera.ChannelProps["display_id"].(string)
	if value == "" && camera.MultiChannel {
		return strconv.Itoa(camera.ChannelNumber)
	}
	return value
}

// decoratedCameraDisplayID — display_id камеры, как его собирает DisplayIdDecoratorImpl (З2-1):
// одноканальное устройство с каналом "0" — номер устройства, иначе <номер устройства>.<номер канала>.
// NGP: ../ngp.axxon/BL/NativeBL/FriendlyNameDecorator.cpp:30-40; стенд —
// docs/dev-notes/работа/stand_z2_multi.out.txt:9-17, docs/dev-notes/работа/stand_z1.out.txt:1200.
func decoratedCameraDisplayID(camera Camera) string {
	device := camera.DeviceDisplayID
	if device == "" {
		device, _ = camera.Props["identifier"].(string)
	}
	channel := rawChannelDisplayID(camera)
	if channel == "" {
		// UNVERIFIED: без сохранённого display_id топология даёт каналу его номер; тело Camera::DisplayId не читали.
		channel = strconv.Itoa(camera.ChannelNumber)
	}
	if channel == "0" && !camera.MultiChannel {
		return device
	}
	return device + "." + channel
}

func microphoneUnit(camera Camera) *configpb.UnitDescriptor {
	return &configpb.UnitDescriptor{
		Uid:         microphoneUID(camera),
		AccessPoint: microphoneAP(camera),
		Status:      configpb.EUnitStatus_UNIT_STATUS_ACTIVE,
		Type:        "Microphone",
		DisplayId:   "0",
		DisplayName: camera.MicrophoneName,
		ConfigEtag:  camera.ConfigETag,
		Properties:  []*configpb.PropertyDescriptor{stringProperty("display_name", camera.MicrophoneName)},
	}
}

func streamAccessPoint(camera Camera, stream Stream) string {
	// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:712-714 — канал и поток в точке доступа начинаются с 0.
	return fmt.Sprintf("%s/SourceEndpoint.video:%d:%d", camera.DeviceUID, camera.ChannelNumber, stream.Number-1)
}

func videoChannelUnit(camera Camera, stripped bool, mode int32) *configpb.UnitDescriptor {
	unit := &configpb.UnitDescriptor{
		Uid: videoChannelUID(camera),
		// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:604-605 — access_point канала равен точке доступа камеры.
		AccessPoint: camera.VideoAP,
		Type:        "VideoChannel",
		DisplayId:   decoratedCameraDisplayID(camera),
		// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:591-603 — сырое сохранённое имя канала,
		// без подстановки имени устройства.
		DisplayName: channelDisplayName(camera),
		Status:      enabledStatus(camera.Props),
		Stripped:    stripped,
		ConfigEtag:  camera.ConfigETag,
	}
	if stripped {
		return unit
	}
	if withProperties(mode) {
		// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:682 — включённость видеоканала.
		unit.Properties = append(unit.Properties,
			boolProperty("enabled", enabled(camera.Props)),
			stringProperty("display_name", channelDisplayName(camera)),
		)
		if value, ok := camera.ChannelProps["default_archive"].(string); ok {
			// Стенд: docs/dev-notes/работа/stand_p21_bind_default.out.txt:77 — точка основного архива читается каналом.
			unit.Properties = append(unit.Properties, stringProperty("default_archive", value))
		}
		// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:644-658 — пустой сохранённый display_id не добавляется.
		if value := rawChannelDisplayID(camera); value != "" {
			unit.Properties = append(unit.Properties, stringProperty("display_id", value))
		}
		// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:686-699 — параметры драйвера видеоканала.
		unit.Properties = append(unit.Properties, driverProperties(cameraDriverParams(camera, drvChannel), camera.DriverValues, drvChannel+"/", withRanges(mode))...)
	}
	if !withSubunits(mode) {
		return unit
	}
	for _, stream := range camera.Streams {
		unit.Units = append(unit.Units, streamingUnit(camera, stream, mode))
	}
	if withRanges(mode) {
		// Микрофон, динамик, PTZ и входы-выходы стенд отдаёт детьми видеоканала при любой маске с детьми
		// (.run/drvparams/out.txt, камера 6). Подделка отдаёт их только с флагом ограничений: их читает лишь
		// схема объекта камеры, а прежние чтения индекса (маски 1 и 5) остаются как были.
		unit.Units = append(unit.Units, driverChildUnits(camera, mode)...)
	}
	for _, mask := range camera.PrivacyMasks {
		// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:533-560,759-760 — маски читаются как дети канала.
		polygon := &primitivepb.SimplePolygon{}
		for _, point := range mask.Points {
			polygon.Points = append(polygon.Points, &primitivepb.Point{X: point[0], Y: point[1]})
		}
		unit.Units = append(unit.Units, &configpb.UnitDescriptor{
			Uid: mask.UID, Type: "PrivacyMask", ConfigEtag: camera.ConfigETag,
			Properties: []*configpb.PropertyDescriptor{
				{Id: "privacy_mask", Type: "simple_polygon", Value: &configpb.PropertyDescriptor_ValueSimplePolygon{ValueSimplePolygon: polygon}},
				intProperty("privacy_mask_type", mask.Type),
			},
		})
	}
	return unit
}

func streamingUnit(camera Camera, stream Stream, mode int32) *configpb.UnitDescriptor {
	index := stream.Number - 1
	displayID, _ := stream.Props["streamId"].(string)
	status := configpb.EUnitStatus_UNIT_STATUS_ACTIVE
	if !stream.Enabled {
		status = configpb.EUnitStatus_UNIT_STATUS_INACTIVE
	}
	child := &configpb.UnitDescriptor{
		Uid:         fmt.Sprintf("%s/Streaming.%d", videoChannelUID(camera), index),
		AccessPoint: streamAccessPoint(camera, stream),
		Type:        "Streaming",
		DisplayId:   displayID,
		DisplayName: stream.Name,
		Status:      status,
	}
	if withProperties(mode) {
		// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:54-65, :87-105, :236-242 — fps, resolution, videoCodec;
		// :201-206 — stream_index строкой и streaming_id целым (стенд: docs/dev-notes/работа/stand_streambind.out.txt:7, :9).
		// stream_index подделки — DisplayId потока набора, как stream_index привязки (ArchiveConfigurator.cpp:650-660).
		child.Properties = []*configpb.PropertyDescriptor{
			stringProperty("stream_index", displayID),
			intProperty("streaming_id", int32(index)),
			intProperty("fps", stream.FPS),
			stringProperty("resolution", stream.Res),
			stringProperty("videoCodec", stream.Codec),
		}
		if params := cameraDriverParams(camera, drvStream); params != nil {
			// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:227-239 — параметры драйвера потока; путь
			// к ролику (folder) подделка хранит в свойстве потока набора.
			values := map[string]any{}
			prefix := fmt.Sprintf("Streaming.%d/", index)
			for key, value := range camera.DriverValues {
				if rest, ok := strings.CutPrefix(key, prefix); ok {
					values[rest] = value
				}
			}
			if folder, ok := stream.Props["folder"].(string); ok {
				values["folder"] = folder
			}
			child.Properties = append(child.Properties, driverProperties(params, values, "", withRanges(mode))...)
		} else if folder, ok := stream.Props["folder"].(string); ok {
			child.Properties = append(child.Properties, stringProperty("folder", folder))
		}
	}
	return child
}

// storageUnit — укороченное или полное хранилище MultimediaStorage.
// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:3801-3808, :909-929
func storageUnit(storage Storage, stripped bool) *configpb.UnitDescriptor {
	return &configpb.UnitDescriptor{
		Uid: storage.UID,
		// UNVERIFIED: точка доступа строится из uid хранилища набора.
		AccessPoint: storage.UID + "/MultimediaStorage",
		Type:        "MultimediaStorage",
		DisplayId:   storage.UID,
		DisplayName: storage.Name,
		Status:      enabledStatus(storage.Props),
		Stripped:    stripped,
		ConfigEtag:  storage.ConfigETag,
	}
}

func storageFromStore(idx *configStoreIndex, storage Storage, mode int32) *configpb.UnitDescriptor {
	unit := storageUnit(storage, false)
	if withProperties(mode) {
		storageType, _ := storage.Props["storage_type"].(string)
		unit.Properties = []*configpb.PropertyDescriptor{
			stringProperty("display_name", storage.Name),
			boolProperty("enabled", enabled(storage.Props)),
			stringProperty("storage_type", storageType),
			intProperty("day_depth", int32Value("day_depth", storage.Props["day_depth"])),
		}
		// color свойством не отдаётся: NGP делает его id хранилища при создании
		// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:3766), стенд в списке свойств его не
		// показывает (волна С2). Цвет читают из uid — ngp.StorageColor.
	}
	if mode&int32(configpb.EUnitDisplayMode_VM_WITH_FACTORY) != 0 {
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:2060-2082 — factory тома читается у хранилища.
		unit.Factory = append(unit.Factory, &configpb.UnitDescriptor{Type: "ArchiveVolume"})
	}
	if !withSubunits(mode) {
		return unit
	}
	for _, volume := range idx.volumesByStorage[storage.UID] {
		unit.Units = append(unit.Units, volumeUnit(*volume, withProperties(mode)))
	}
	for _, binding := range idx.bindingsByStorage[storage.UID] {
		if !idx.cameraHasNode[binding.CameraRef] {
			// UNVERIFIED: у NGP устройства без узла нет, поэтому его ArchiveContext не создаём.
			continue
		}
		// СП-1: ребёнок хранилища — укороченная привязка (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:741-759;
		// стенд — docs/dev-notes/работа/stand_streambind.out.txt:11-13), полная — только по uid привязки.
		unit.Units = append(unit.Units, archiveContextUnit(unit, *binding, withProperties(mode), false))
	}
	for _, replication := range idx.replicationsByStorage[storage.UID] {
		unit.Units = append(unit.Units, replicationUnit(*replication, withProperties(mode)))
	}
	return unit
}

// volumeUnit — том внутри полного хранилища.
// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1913-1934
func volumeUnit(volume Volume, properties bool) *configpb.UnitDescriptor {
	unit := &configpb.UnitDescriptor{
		Uid:       volume.UID,
		Type:      "ArchiveVolume",
		DisplayId: volume.Name,
		Status:    volumeStatus(volume.Props),
	}
	// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1984-1990 — у block-тома volume_id — путь
	// (stand_t1_volumes.out.txt:41-43), у object-тома — сохранённый UUID (:77).
	path, _ := volume.Props[volumePathProp].(string)
	volumeType, _ := volume.Props[volumeTypeProp].(string)
	volumeID := fakeVolumeID(volume)
	if volumeType == "block" {
		unit.DisplayId = path
	}
	if !properties {
		unit.Properties = append(unit.Properties, stringProperty("volume_id", volumeID))
		return unit
	}
	if volumeType != "block" {
		label, _ := volume.Props["label"].(string)
		if label == "" {
			label = volume.Name
		}
		unit.DisplayId = label
		unit.Properties = append(unit.Properties, stringProperty("label", label))
	}
	unit.Properties = append(unit.Properties, stringProperty("volume_id", volumeID))
	unit.Properties = append(unit.Properties, boolProperty("readonly", boolValue("readonly", volume.Props["readonly"])))
	user, hasUser := volume.Props["user"].(string)
	password, hasPassword := volume.Props["password"].(string)
	if volumeType != "block" {
		// Путь object-тома NGP отдаёт только в группе connection_params (stand_t1_volumes.out.txt:77).
		params := []*configpb.PropertyDescriptor{stringProperty("schema", "file"), stringProperty("path", path)}
		if hasUser {
			// Т1и-2: том SMB — схема smb, сервер, общая папка, путь внутри неё и учётная запись
			// в той же группе (стенд, том AntiqueWhite; ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1991-2016).
			host, share, rest := splitUNC(path)
			params = []*configpb.PropertyDescriptor{
				stringProperty("schema", "smb"), stringProperty("host", host), stringProperty("smb_share", share),
				stringProperty("path", rest), stringProperty("user", user), secretStringProperty("password", password),
			}
			hasUser, hasPassword = false, false
		}
		unit.Properties = append(unit.Properties, &configpb.PropertyDescriptor{
			Id:    "connection_params",
			Value: &configpb.PropertyDescriptor_ValueProperties{ValueProperties: &configpb.PropertyDescriptorGroup{Properties: params}},
		})
	}
	if hasUser {
		unit.Properties = append(unit.Properties, stringProperty("user", user))
	}
	if hasPassword {
		unit.Properties = append(unit.Properties, secretStringProperty("password", password))
	}
	if key, _ := volume.Props["aes_key_hex"].(string); key != "" {
		// Стенд: docs/dev-notes/стенд-2.1-пробы.md:150 — чтение отдаёт другое значение, не заданный ключ.
		unit.Properties = append(unit.Properties, stringProperty("aes_key_hex", fmt.Sprintf("%x", sha256.Sum256([]byte(key)))))
	}
	return unit
}

// archiveContextUnit — привязка видеоканала к хранилищу.
// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:694-723
// full=false — привязка ребёнком хранилища: только archive_ref, archive_name и camera_ref
// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:751-759).
func archiveContextUnit(storage *configpb.UnitDescriptor, binding Binding, properties, full bool) *configpb.UnitDescriptor {
	unit := &configpb.UnitDescriptor{
		Uid:       archiveContextUID(storage.Uid, binding.CameraRef),
		Type:      "ArchiveContext",
		DisplayId: binding.CameraRef,
		Stripped:  true,
	}
	if properties {
		unit.Properties = []*configpb.PropertyDescriptor{
			stringProperty("archive_ref", storage.AccessPoint),
			stringProperty("archive_name", storage.DisplayName),
			stringProperty("camera_ref", binding.CameraRef),
		}
		if !full {
			return unit
		}
		unit.Properties = append(unit.Properties,
			// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:582-586 — признак постоянной записи возвращается всегда.
			boolProperty("constant_recording", boolValue("constant_recording", binding.Props["constant_recording"])),
		)
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:587, :593 — prerecord_sec и day_depth целые;
		// :621 — streaming_id строкой. Целые NGP отдаёт всегда (:625, :631): нет значения в наборе — 0.
		for _, name := range []string{"day_depth", "prerecord_sec"} {
			// Набор кладёт числа float64 (JSON), правка ChangeConfig — int32 (creationProps).
			switch value := binding.Props[name].(type) {
			case float64:
				unit.Properties = append(unit.Properties, intProperty(name, int32(value)))
			case int32:
				unit.Properties = append(unit.Properties, intProperty(name, value))
			default:
				unit.Properties = append(unit.Properties, intProperty(name, 0))
			}
		}
		if value, ok := binding.Props["specific_fps"].(float64); ok {
			// Стенд: docs/dev-notes/стенд-2.1-пробы.md:74-75 — specific_fps хранится без проверки диапазона.
			unit.Properties = append(unit.Properties, doubleProperty("specific_fps", value))
		}
		if value, ok := binding.Props["streaming_id"].(string); ok {
			unit.Properties = append(unit.Properties, stringProperty("streaming_id", value))
		}
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:622 — stream_index отдаёт DisplayId потока.
		if value, ok := binding.Props["stream_index"].(string); ok {
			unit.Properties = append(unit.Properties, stringProperty("stream_index", value))
		}
	}
	return unit
}

// archiveContextUID — uid привязки, как у NGP: base32 без «=» от точки камеры без hosts/<узел>/
// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:433-436, :745; стенд — docs/dev-notes/работа/stand_actx_uid.out.txt).
func archiveContextUID(storageUID, cameraRef string) string {
	short := cameraRef
	if rest, ok := strings.CutPrefix(cameraRef, "hosts/"); ok {
		if _, tail, found := strings.Cut(rest, "/"); found {
			short = tail
		}
	}
	return storageUID + "/ArchiveContext." + base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte(short))
}

func detectorType(detector Detector) string {
	if detector.UnitType != "" {
		return detector.UnitType
	}
	return "AVDetector"
}

func detectorAccessPoint(detector Detector) string {
	return detector.UID + "/EventSupplier"
}

// detectorUnit — укороченный серверный детектор.
// NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:3066-3091, :3138-3139
func addDetectorUnits(st *Store, channel *configpb.UnitDescriptor, camera Camera, mode int32) {
	if !withSubunits(mode) {
		return
	}
	// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:801-805 — серверные детекторы входят в детей видеоканала.
	for _, detector := range st.Detectors {
		// Поддетектор AppDataDetector — ребёнок трекера, а не видеоканала (П-С-137).
		if _, createdByChange := detector.Props["detector"]; createdByChange && detector.CameraRef == camera.VideoAP && detector.UnitType == "" {
			channel.Units = append(channel.Units, detectorUnit(detector, withProperties(mode)))
		}
	}
}

func detectorUnit(detector Detector, properties bool) *configpb.UnitDescriptor {
	unit := &configpb.UnitDescriptor{
		Uid: detector.UID,
		// NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:3073-3078 — access_point оканчивается на /EventSupplier.
		AccessPoint: detectorAccessPoint(detector),
		Type:        detectorType(detector),
		DisplayId:   detector.UID,
		DisplayName: detector.Name,
		Status:      enabledStatus(detector.Props),
		Stripped:    true,
		ConfigEtag:  detector.ConfigETag,
	}
	if properties {
		kind, _ := detector.Props["detectorKind"].(string)
		// NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:3114 — detector_type содержит идентификатор детектора.
		// UNVERIFIED: поддельный NGP использует коды detectorKind консоли как идентификаторы NGP.
		unit.Properties = []*configpb.PropertyDescriptor{stringProperty("detector_type", kind)}
		if factory, ok := detector.Props["detector"].(string); ok {
			// NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:2287-2291,2531-2537 — имя и свойства factory.
			unit.Properties = append(unit.Properties,
				stringProperty("detector", factory),
				stringProperty("display_name", detector.Name),
			)
			if known, ok := detectorFactories[factory]; ok {
				if value, ok := detector.Props[known.sensitivity]; ok {
					unit.Properties = append(unit.Properties, intProperty(known.sensitivity, int32Value(known.sensitivity, value)))
				}
			}
		}
		unit.Traits = []*configpb.PropertyDescriptor{stringProperty("camera_ref", detector.CameraRef)}
	}
	return unit
}

func enabled(props map[string]any) bool {
	value, exists := props["enabled"]
	if !exists {
		// UNVERIFIED: отсутствующее enabled в тестовом наборе означает включённый объект.
		return true
	}
	result, ok := value.(bool)
	if !ok {
		panic(fmt.Sprintf("fakengp: свойство enabled должно быть bool, получено %T", value))
	}
	return result
}

func enabledStatus(props map[string]any) configpb.EUnitStatus {
	if enabled(props) {
		return configpb.EUnitStatus_UNIT_STATUS_ACTIVE
	}
	return configpb.EUnitStatus_UNIT_STATUS_INACTIVE
}

func boolValue(property string, value any) bool {
	if value == nil {
		// UNVERIFIED: отсутствующее readonly в наборе означает false.
		return false
	}
	result, ok := value.(bool)
	if !ok {
		panic(fmt.Sprintf("fakengp: свойство %s должно быть bool, получено %T", property, value))
	}
	return result
}

func port(props map[string]any) int32 {
	value, exists := props["port"]
	if !exists || value == nil {
		// UNVERIFIED: отсутствующий port в наборе означает 0.
		return 0
	}
	return int32Value("port", value)
}

func int32Value(property string, value any) int32 {
	invalid := func() {
		panic(fmt.Sprintf("fakengp: свойство %s должно быть целым int32, получено %T", property, value))
	}
	var number int64
	switch value := value.(type) {
	case int:
		number = int64(value)
	case int32:
		return value
	case int64:
		number = value
	case float32:
		if float32(math.Trunc(float64(value))) != value {
			invalid()
		}
		if value < math.MinInt32 || value > math.MaxInt32 {
			panic(fmt.Sprintf("fakengp: свойство %s вне диапазона int32", property))
		}
		return int32(value)
	case float64:
		if math.Trunc(value) != value {
			invalid()
		}
		if value < math.MinInt32 || value > math.MaxInt32 {
			panic(fmt.Sprintf("fakengp: свойство %s вне диапазона int32", property))
		}
		return int32(value)
	default:
		invalid()
	}
	if number < math.MinInt32 || number > math.MaxInt32 {
		panic(fmt.Sprintf("fakengp: свойство %s вне диапазона int32", property))
	}
	return int32(number)
}

func stringProperty(id, value string) *configpb.PropertyDescriptor {
	return &configpb.PropertyDescriptor{
		Id:    id,
		Type:  "string",
		Value: &configpb.PropertyDescriptor_ValueString{ValueString: value},
	}
}

func secretStringProperty(id, value string) *configpb.PropertyDescriptor {
	prop := stringProperty(id, value)
	// NGP: ../ngp.axxon/BL/NativeBL/PropertyHelper.h:189-205 — атрибут secret не скрывает значение.
	prop.Attributes = []*configpb.PropertyAttribute{{
		Attribute: &configpb.PropertyAttribute_Secret{Secret: &configpb.SecretPropertyAttribute{}},
	}}
	return prop
}

func intProperty(id string, value int32) *configpb.PropertyDescriptor {
	return &configpb.PropertyDescriptor{
		Id:    id,
		Type:  "int32",
		Value: &configpb.PropertyDescriptor_ValueInt32{ValueInt32: value},
	}
}

func boolProperty(id string, value bool) *configpb.PropertyDescriptor {
	return &configpb.PropertyDescriptor{
		Id:    id,
		Type:  "bool",
		Value: &configpb.PropertyDescriptor_ValueBool{ValueBool: value},
	}
}

func doubleProperty(id string, value float64) *configpb.PropertyDescriptor {
	return &configpb.PropertyDescriptor{
		Id:    id,
		Type:  "double",
		Value: &configpb.PropertyDescriptor_ValueDouble{ValueDouble: value},
	}
}

// storageAPSuffix — хвост точки доступа хранилища «hosts/<узел>/MultimediaStorage.<color>/MultimediaStorage».
const storageAPSuffix = "/MultimediaStorage"

// videoChannelUIDFromAP — uid видеоканала по точке «<устройство>/SourceEndpoint.video:<канал>:<поток>»;
// не тот вид — пустая строка. NGP: ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:1980-1993.
func videoChannelUIDFromAP(accessPoint string) string {
	device, endpoint, ok := strings.Cut(accessPoint, "/SourceEndpoint.video:")
	if !ok || device == "" {
		return ""
	}
	channel, _, ok := strings.Cut(endpoint, ":")
	if !ok || channel == "" || strings.Contains(channel, "/") {
		return ""
	}
	return device + "/VideoChannel." + channel
}

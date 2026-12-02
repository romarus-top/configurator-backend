package ngp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
)

// ArchiveSource — дорожка привязки без типов protobuf.
type ArchiveSource struct {
	AccessPoint         string
	Binding             string
	OriginStorageSource string
}

// ArchiveContext — привязка камеры к архиву и её настройки записи.
type ArchiveContext struct {
	UID               string
	StorageUID        string
	CameraRef         string
	IsDefault         bool
	PrerecordSec      int32
	DayDepth          int32
	SpecificFPS       float64
	StreamIndex       string
	ConstantRecording bool
	ReplicaSrc        bool
	Origin            string
	Sources           []ArchiveSource
}

// Replication — on-demand репликация камеры и точка её BackupSource.
type Replication struct {
	UID                 string
	StorageUID          string
	CameraRef           string
	Origin              string
	SpecificFPS         float64
	ConstantReplication bool
	BackupSource        string
	OriginStorageSource string
}

// DefaultArchive — явный выбор основного архива камеры. ChannelUID — видеоканал из чтения камеры;
// пустой выводится из точки доступа.
type DefaultArchive struct {
	ChannelUID         string
	CameraAccessPoint  string
	ArchiveAccessPoint string
}

// ArchiveContextPlan — добавления, правки, удаления и выбор основного архива одним ChangeConfig.
type ArchiveContextPlan struct {
	Added          []UnitAdd
	Changed        []UnitChange
	Removed        []UnitRemove
	DefaultArchive *DefaultArchive
}

// ReplicationPlan — добавления, правки и удаления репликаций одним ChangeConfig.
type ReplicationPlan struct {
	Added   []UnitAdd
	Changed []UnitChange
	Removed []UnitRemove
}

func (c *Conn) archiveCamera(ctx context.Context, cameraUID string) (*domainpb.Camera, error) {
	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	stream, err := domainpb.NewDomainServiceClient(c.cc).BatchGetCameras(callCtx, &domainpb.BatchGetCamerasRequest{
		Items: []*domainpb.ResourceLocator{{AccessPoint: cameraUID}},
	})
	if err != nil {
		return nil, err
	}
	for {
		resp, recvErr := stream.Recv()
		if errors.Is(recvErr, io.EOF) {
			return nil, status.Error(codes.NotFound, "camera not found")
		}
		if recvErr != nil {
			return nil, recvErr
		}
		if len(resp.GetUnreachableObjects()) > 0 {
			return nil, status.Error(codes.Unavailable, "camera node unavailable")
		}
		for _, camera := range resp.GetItems() {
			if camera.GetAccessPoint() == cameraUID {
				return camera, nil
			}
		}
	}
}

func (c *Conn) archiveUnits(ctx context.Context, uids []string) (map[string]Unit, error) {
	result := make(map[string]Unit, len(uids))
	if len(uids) == 0 {
		return result, nil
	}
	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	stream, err := configpb.NewConfigurationServiceClient(c.cc).ListUnitsStream(callCtx, &configpb.ListUnitsStreamRequest{UnitUids: uids})
	if err != nil {
		return nil, err
	}
	for {
		resp, recvErr := stream.Recv()
		if errors.Is(recvErr, io.EOF) {
			return result, nil
		}
		if recvErr != nil {
			return nil, recvErr
		}
		for _, descriptor := range resp.GetUnits() {
			unit := convertUnit(descriptor)
			result[unit.UID] = unit
		}
	}
}

// ArchiveSources читает источники записи камеры по хранилищам одним чтением топологии: живые дорожки и реплики.
func (c *Conn) ArchiveSources(ctx context.Context, cameraUID string) (map[string][]string, error) {
	camera, err := c.archiveCamera(ctx, cameraUID)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, binding := range camera.GetArchiveBindings() {
		storage := strings.TrimSuffix(binding.GetStorage(), "/MultimediaStorage")
		for _, source := range binding.GetSources() {
			if source.GetMediaSource() == cameraUID {
				out[storage] = append(out[storage], source.GetAccessPoint())
			}
		}
	}
	return out, nil
}

// bindingStorage — uid серверного хранилища привязки. Точка встроенного архива — <устройство>/MultimediaStorage.N:
// юнитов ArchiveContext и Replication у неё нет (docs/dev-notes/работа/stand_p21_edge.out.txt:22).
func bindingStorage(binding *domainpb.ArchiveBinding) (string, bool) {
	return strings.CutSuffix(binding.GetStorage(), "/MultimediaStorage")
}

// replicaSource — источник реплики (../ngp.axxon/BL/NativeBL/ComponentModel.h:744-747). Видеодорожку камеры
// среди источников отличает origin (NodeService.cpp:218-230): binding у всех — точка камеры.
func replicaSource(source *domainpb.StorageSource) bool {
	return source.GetOriginStorage() != "" || source.GetOriginStorageSource() != ""
}

// ArchiveContexts читает привязки камеры из FULL-топологии и их свойства потоковым ListUnitsStream.
func (c *Conn) ArchiveContexts(ctx context.Context, cameraUID string) ([]ArchiveContext, error) {
	camera, err := c.archiveCamera(ctx, cameraUID)
	if err != nil {
		return nil, err
	}
	bindings := map[string]*domainpb.ArchiveBinding{}
	sources := map[string][]ArchiveSource{}
	var uids []string
	for _, binding := range camera.GetArchiveBindings() {
		storageUID, ok := bindingStorage(binding)
		if !ok {
			continue
		}
		uid := ArchiveContextUID(storageUID, cameraUID)
		for _, source := range binding.GetSources() {
			if source.GetOrigin() != cameraUID || replicaSource(source) {
				continue
			}
			if _, exists := bindings[uid]; !exists {
				bindings[uid] = binding
				uids = append(uids, uid)
			}
			sources[uid] = append(sources[uid], ArchiveSource{AccessPoint: source.GetAccessPoint(), Binding: uid})
		}
	}
	units, err := c.archiveUnits(ctx, uids)
	if err != nil {
		return nil, err
	}
	result := make([]ArchiveContext, 0, len(uids))
	for _, uid := range uids {
		unit, ok := units[uid]
		if !ok {
			return nil, fmt.Errorf("ngp: ArchiveContext %s не прочитан", uid)
		}
		binding := bindings[uid]
		storageUID, _ := bindingStorage(binding)
		item := ArchiveContext{
			UID: uid, StorageUID: storageUID,
			CameraRef: cameraUID, IsDefault: binding.GetIsDefault(), ReplicaSrc: binding.GetHasReplicaSources(),
			Origin: binding.GetOriginStorage().GetValue(), Sources: sources[uid],
		}
		item.PrerecordSec, _ = unit.Properties["prerecord_sec"].(int32)
		item.DayDepth, _ = unit.Properties["day_depth"].(int32)
		item.SpecificFPS, _ = unit.Properties["specific_fps"].(float64)
		item.StreamIndex, _ = unit.Properties["stream_index"].(string)
		item.ConstantRecording, _ = unit.Properties["constant_recording"].(bool)
		result = append(result, item)
	}
	return result, nil
}

// Replications читает репликации камеры и фактические точки BackupSource из топологии.
func (c *Conn) Replications(ctx context.Context, cameraUID string) ([]Replication, error) {
	camera, err := c.archiveCamera(ctx, cameraUID)
	if err != nil {
		return nil, err
	}
	type replicaLocation struct {
		storageUID   string
		backupSource string
		originSource string
	}
	locations := map[string]replicaLocation{}
	var uids []string
	for _, binding := range camera.GetArchiveBindings() {
		storageUID, ok := bindingStorage(binding)
		if !ok {
			continue
		}
		uid := replicationUID(storageUID, cameraUID)
		for _, source := range binding.GetSources() {
			if source.GetOrigin() != cameraUID || !replicaSource(source) {
				continue
			}
			if _, exists := locations[uid]; !exists {
				uids = append(uids, uid)
			}
			location := replicaLocation{storageUID: storageUID, originSource: source.GetOriginStorageSource()}
			// Постоянная реплика из серверного архива — StorageSource, а не BackupSource: дозаписи у неё нет.
			if location.originSource != "" {
				location.backupSource = source.GetAccessPoint()
			}
			locations[uid] = location
		}
	}
	units, err := c.archiveUnits(ctx, uids)
	if err != nil {
		return nil, err
	}
	result := make([]Replication, 0, len(uids))
	for _, uid := range uids {
		unit, ok := units[uid]
		if !ok {
			return nil, fmt.Errorf("ngp: Replication %s не прочитана", uid)
		}
		location := locations[uid]
		item := Replication{UID: uid, StorageUID: location.storageUID, BackupSource: location.backupSource, OriginStorageSource: location.originSource}
		item.CameraRef, _ = unit.Properties["camera_ref"].(string)
		item.Origin, _ = unit.Properties["replication_archive"].(string)
		item.SpecificFPS, _ = unit.Properties["specific_fps"].(float64)
		item.ConstantReplication, _ = unit.Properties["constant_replication"].(bool)
		result = append(result, item)
	}
	return result, nil
}

// ChangeArchiveContexts применяет весь план одним ChangeConfig; failed сохраняется без перевода.
func (c *Conn) ChangeArchiveContexts(ctx context.Context, plan ArchiveContextPlan) (ChangeResult, error) {
	if err := ctx.Err(); err != nil {
		return ChangeResult{}, notSentError{err}
	}
	changed := append([]UnitChange(nil), plan.Changed...)
	if plan.DefaultArchive != nil {
		channel := plan.DefaultArchive.ChannelUID
		if channel == "" {
			channel = AccessPointCanonicalUID(plan.DefaultArchive.CameraAccessPoint)
		}
		if channel == "" {
			return ChangeResult{}, notSentError{fmt.Errorf("ngp: неизвестная точка камеры")}
		}
		changed = append(changed, UnitChange{UID: channel, Type: "VideoChannel", Props: map[string]any{
			"default_archive": plan.DefaultArchive.ArchiveAccessPoint,
		}})
	}
	return c.changeConfig(ctx, plan.Added, changed, plan.Removed, true)
}

// ChangeReplications применяет план репликаций одним ChangeConfig.
func (c *Conn) ChangeReplications(ctx context.Context, plan ReplicationPlan) (ChangeResult, error) {
	if err := ctx.Err(); err != nil {
		return ChangeResult{}, notSentError{err}
	}
	return c.changeConfig(ctx, plan.Added, plan.Changed, plan.Removed, true)
}

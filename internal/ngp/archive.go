package ngp

import (
	"context"
	"encoding/base32"
	"strings"

	archivepb "configurator-backend/gen/ngp/axxonsoft/bl/archive"
)

// ArchiveContextUID — uid привязки камеры к хранилищу (ArchiveContext): id контекста — base32 без «=» от точки
// доступа камеры без префикса hosts/<узел>/ (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:433-436, :745).
// Правку по uid с сырой точкой NGP отклоняет: декодирует id как base32 и не находит привязку (:2651-2660;
// стенд — docs/dev-notes/работа/stand_actx_uid.out.txt).
func ArchiveContextUID(storageUID, cameraAccessPoint string) string {
	return storageUID + "/ArchiveContext." + archiveUnitID(cameraAccessPoint)
}

// replicationUID — uid репликации камеры в хранилище; id тот же, что у контекста (docs/dev-notes/работа/stand_p21_edge.out.txt:59).
func replicationUID(storageUID, cameraAccessPoint string) string {
	return storageUID + "/Replication." + archiveUnitID(cameraAccessPoint)
}

func archiveUnitID(cameraAccessPoint string) string {
	short := cameraAccessPoint
	if rest, ok := strings.CutPrefix(cameraAccessPoint, "hosts/"); ok {
		if _, tail, found := strings.Cut(rest, "/"); found {
			short = tail
		}
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte(short))
}

// VolumeState — состояние тома без типов protobuf.
type VolumeState struct {
	State         string
	Readonly      bool
	Progress      uint32
	UsedBytes     uint64
	CapacityBytes uint64
}

// FormatVolumes ставит форматирование в очередь и возвращает статус по каждому id.
// DONE не означает MOUNTED: завершение проверяется через VolumesState.
func (c *Conn) FormatVolumes(ctx context.Context, storageAccessPoint string, volumeIDs []string) (map[string]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, ToProblem(err)
	}
	req := &archivepb.FormatVolumesRequest{AccessPoint: storageAccessPoint}
	for _, id := range volumeIDs {
		req.Volumes = append(req.Volumes, &archivepb.FormatVolumesRequest_Volume{Id: id})
	}
	client := archivepb.NewArchiveServiceClient(c.cc)
	resp, err := client.FormatVolumes(ctx, req)
	if err != nil {
		return nil, ToProblem(err)
	}
	result := make(map[string]string, len(resp.GetResults()))
	for _, item := range resp.GetResults() {
		result[item.GetVolumeId()] = item.GetStatusCode().String()
	}
	return result, nil
}

// VolumesState читает фактические состояния томов хранилища.
func (c *Conn) VolumesState(ctx context.Context, storageAccessPoint string, volumeIDs []string) (map[string]VolumeState, error) {
	if err := ctx.Err(); err != nil {
		return nil, ToProblem(err)
	}
	client := archivepb.NewArchiveServiceClient(c.cc)
	resp, err := client.GetVolumesState(ctx, &archivepb.GetVolumesStateRequest{
		AccessPoint: storageAccessPoint, VolumeIds: append([]string(nil), volumeIDs...),
	})
	if err != nil {
		return nil, ToProblem(err)
	}
	result := make(map[string]VolumeState, len(resp.GetVolumesState()))
	for id, state := range resp.GetVolumesState() {
		result[id] = VolumeState{
			State: state.GetState().String(), Readonly: state.GetReadonly(), Progress: state.GetProgress().GetValue(),
			UsedBytes: state.GetUsedBytes(), CapacityBytes: state.GetCapacityBytes(),
		}
	}
	return result, nil
}

// StorageColor — цвет хранилища из его uid «hosts/<узел>/MultimediaStorage.<color>». NGP делает
// color из запроса создания id хранилища и свойством color его не отдаёт
// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:3766; стенд: свойства AliceBlue — display_name,
// enabled, storage_type, day_depth, волна С2). Не тот вид uid — пустая строка.
func StorageColor(uid string) string {
	_, color, ok := strings.Cut(uid, "/MultimediaStorage.")
	if !ok || strings.Contains(color, "/") {
		return ""
	}
	return color
}

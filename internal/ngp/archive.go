package ngp

import (
	"context"
	"strings"

	archivepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/archive"
)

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

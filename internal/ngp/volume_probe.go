package ngp

import (
	"context"
	"time"

	archivepb "configurator-backend/gen/ngp/axxonsoft/bl/archive"
)

// VolumeProbe — метаданные object-тома из ProbeVolume. Ошибки NGP остаются в Status и ErrorDetails.
type VolumeProbe struct {
	Status        string
	ErrorDetails  string
	Label         string
	CreateTime    time.Time
	CapacityBytes uint64
	UsedBytes     uint64
}

// ProbeVolume проверяет object-том по узлу и пути. aes_key_hex передаётся только в RPC и не журналируется.
func (c *Conn) ProbeVolume(ctx context.Context, node, path, key string) (VolumeProbe, error) {
	if err := ctx.Err(); err != nil {
		return VolumeProbe{}, notSentError{err}
	}
	resp, err := archivepb.NewArchiveVolumeServiceClient(c.cc).ProbeVolume(ctx, &archivepb.ProbeVolumeRequest{
		VolumeType: "object", NodeName: node, AesKeyHex: key,
		ConnectionParams: map[string]string{"path": path},
	})
	if err != nil {
		return VolumeProbe{}, err
	}
	result := VolumeProbe{
		Status: resp.GetStatusCode().String(), ErrorDetails: resp.GetErrorDetails(), Label: resp.GetLabel(),
		CapacityBytes: resp.GetCapacityBytes(), UsedBytes: resp.GetUsedBytes(),
	}
	if resp.GetCreateTime() != nil {
		result.CreateTime = resp.GetCreateTime().AsTime()
	}
	return result, nil
}

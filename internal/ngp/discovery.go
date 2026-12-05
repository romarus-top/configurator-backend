package ngp

import (
	"context"
	"io"
	"strings"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	discoverypb "configurator-backend/gen/ngp/axxonsoft/bl/discovery"
)

// DeviceDescription — результат Probe без типов protobuf.
type DeviceDescription struct {
	Driver          string
	DriverVersion   string
	MACAddress      string
	IPAddress       string
	WANAddress      string
	IPPort          uint32
	Vendor          string
	Model           string
	FirmwareVersion string
	Description     string
	SupportMode     string
	Categories      []string
}

// Progress — один пакет GetNodeDiscoveryProgress без типов protobuf.
type Progress struct {
	State        string
	Promille     int32
	FinishedTime int64
	Devices      []DeviceDescription
	Err          error
}

// Probe опрашивает устройство по адресной строке.
func (c *Conn) Probe(ctx context.Context, connectionInfo, brand, node string) ([]DeviceDescription, error) {
	if err := ctx.Err(); err != nil {
		return nil, ToProblem(err)
	}
	client := discoverypb.NewDiscoveryServiceClient(c.cc)
	resp, err := client.Probe(ctx, &discoverypb.ProbeRequest{ConnectionInfo: connectionInfo, Brand: brand, Node: node})
	if err != nil {
		return nil, ToProblem(err)
	}
	result := make([]DeviceDescription, 0, len(resp.GetDeviceDescription()))
	for _, device := range resp.GetDeviceDescription() {
		result = append(result, convertDeviceDescription(device))
	}
	return result, nil
}

func convertDeviceDescription(device *discoverypb.DeviceDescription) DeviceDescription {
	result := DeviceDescription{
		Driver: device.GetDriver(), DriverVersion: device.GetDriverVersion(), MACAddress: device.GetMacAddress(),
		IPAddress: device.GetIpAddress(), WANAddress: device.GetWanAddress(), IPPort: device.GetIpPort(),
		Vendor: device.GetVendor(), Model: device.GetModel(), FirmwareVersion: device.GetFirmwareVersion(),
		Description: device.GetDeviceDescription(), SupportMode: device.GetSupportMode().String(),
	}
	for _, category := range device.GetCategories() {
		result.Categories = append(result.Categories, category.String())
	}
	return result
}

// DiscoverNode запускает или разделяет поиск прямым соединением с выбранным узлом.
func (c *Conn) DiscoverNode(ctx context.Context, node string) error {
	if err := ctx.Err(); err != nil {
		return ToProblem(err)
	}
	conn, err := c.connForNode(ctx, node)
	if err != nil {
		return ToProblem(err)
	}
	_, err = discoverypb.NewDiscoveryServiceClient(conn.cc).DiscoverNode(ctx, &discoverypb.DiscoveryRequest{Node: node})
	if err != nil {
		return ToProblem(err)
	}
	return nil
}

// DiscoveryProgress читает ход выбранного узла. Канал закрывается по концу потока или отмене ctx.
func (c *Conn) DiscoveryProgress(ctx context.Context, node string) (<-chan Progress, error) {
	if err := ctx.Err(); err != nil {
		return nil, ToProblem(err)
	}
	conn, err := c.connForNode(ctx, node)
	if err != nil {
		return nil, ToProblem(err)
	}
	stream, err := discoverypb.NewDiscoveryServiceClient(conn.cc).GetNodeDiscoveryProgress(ctx, &discoverypb.DiscoveryRequest{Node: node})
	if err != nil {
		return nil, ToProblem(err)
	}
	result := make(chan Progress, 1)
	go func() {
		defer close(result)
		for {
			packet, err := stream.Recv()
			if err == io.EOF || ctx.Err() != nil {
				return
			}
			progress := Progress{}
			if err != nil {
				progress.Err = ToProblem(err)
			} else {
				progress.State = strings.TrimPrefix(packet.GetState().String(), "PROGRESS_STATE_")
				progress.Promille = packet.GetPromille()
				progress.FinishedTime = packet.GetFinishedTime()
				for _, device := range packet.GetDeviceDescription() {
					progress.Devices = append(progress.Devices, convertDeviceDescription(device))
				}
			}
			select {
			case result <- progress:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	return result, nil
}

// DeviceModel возвращает число видеоканалов модели; неизвестная модель NGP даёт 0 без ошибки RPC.
// NGP: ../ngp.axxon/BL/NativeBL/DevicesCatalog.cpp:423-451.
func (c *Conn) DeviceModel(ctx context.Context, vendor, model string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, ToProblem(err)
	}
	resp, err := configpb.NewDevicesCatalogClient(c.cc).GetDevice(ctx, &configpb.GetDeviceRequest{Vendor: vendor, Model: model})
	if err != nil {
		return 0, ToProblem(err)
	}
	return int(resp.GetDevice().GetTraits().GetVideoChannelsCount()), nil
}

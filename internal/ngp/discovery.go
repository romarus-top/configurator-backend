package ngp

import (
	"context"

	discoverypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/discovery"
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
		result = append(result, DeviceDescription{
			Driver: device.GetDriver(), DriverVersion: device.GetDriverVersion(), MACAddress: device.GetMacAddress(),
			IPAddress: device.GetIpAddress(), WANAddress: device.GetWanAddress(), IPPort: device.GetIpPort(),
			Vendor: device.GetVendor(), Model: device.GetModel(), FirmwareVersion: device.GetFirmwareVersion(),
			Description: device.GetDeviceDescription(), SupportMode: device.GetSupportMode().String(),
		})
	}
	return result, nil
}

package fakengp

import (
	"context"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
)

// GetDevice возвращает модель, известную по строкам network набора.
// NGP: ../ngp.axxon/BL/NativeBL/DevicesCatalog.cpp:423-451 — неизвестная пара даёт пустой ответ,
// а traits.video_channels_count заполняется из описания модели (:71-79).
func (s *Server) GetDevice(_ context.Context, req *configpb.GetDeviceRequest) (*configpb.GetDeviceResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store == nil {
		return &configpb.GetDeviceResponse{}, nil
	}
	for _, found := range s.store.Network {
		if found.Vendor != req.GetVendor() || found.Model != req.GetModel() {
			continue
		}
		channels := int32(0)
		switch found.Type {
		case "camera":
			channels = 1
		case "ipsrv":
			// UNVERIFIED: четыре канала — тестовое значение для отличия ipsrv от одноканальной камеры, П-С-91.
			channels = 4
		}
		device := &configpb.Device{
			Vendor: found.Vendor, Model: found.Model,
			Traits: &configpb.ModelTraits{VideoChannelsCount: channels, HasTextEventSources: found.Category == "textEvent"},
		}
		for _, category := range found.deviceCategories() {
			device.Categories = append(device.Categories, category)
		}
		return &configpb.GetDeviceResponse{Device: device}, nil
	}
	return &configpb.GetDeviceResponse{}, nil
}

// NGP: ../ngp.axxon/BL/NativeBL/DeviceCategoryHelper.cpp:48-60 — категории выбранной модели.
func (d NetworkDevice) deviceCategories() []configpb.EDeviceCategory {
	if d.Support == "bad" {
		return nil
	}
	categories := []configpb.EDeviceCategory{configpb.EDeviceCategory_IP_DEVICE}
	switch d.Category {
	case "acfa":
		categories = append(categories, configpb.EDeviceCategory_ACFA_DEVICE)
	case "textEvent":
		categories = append(categories, configpb.EDeviceCategory_TEXT_EVENT_DEVICE)
	}
	return categories
}

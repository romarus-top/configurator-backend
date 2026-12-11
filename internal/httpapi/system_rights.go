package httpapi

import (
	"context"
	"log/slog"

	"configurator-backend/internal/ngp"
)

type setupRightsReader interface {
	SetupRights(ctx context.Context) (ngp.SetupRights, error)
}

// CheckSystemRights читает права системной учётки и пишет в журнал предупреждение о каждом
// отсутствующем праве (В-Б2). Старт не прерывается: без права это ошибка развёртывания, а бакенд
// продолжает с тем, что NGP отдаёт. Без права архивов снимок молча теряет хранилища (not_found
// чтения хранилищ, internal/index/load.go), без права устройств устройства остаются неполными
// (loadFullDevices), а правки камер получают отказ (Б2-1). Возвращает имена отсутствующих прав.
func CheckSystemRights(ctx context.Context, log *slog.Logger, system Sessions, reader setupRightsReader) ([]string, error) {
	var rights ngp.SetupRights
	err := system.Do(ctx, func(ctx context.Context, _ ngp.Session) error {
		var err error
		rights, err = reader.SetupRights(ctx)
		return err
	})
	if err != nil {
		log.Warn("права системной учётки не прочитаны", "error", err)
		return nil, err
	}
	var missing []string
	if !rights.Devices {
		missing = append(missing, "FEATURE_ACCESS_DEVICES_SETUP")
		log.Warn("у системной учётки нет права настройки устройств FEATURE_ACCESS_DEVICES_SETUP: устройства в индексе неполные, правки камер получат отказ; выдайте право роли учётки в NGP",
			"right", "FEATURE_ACCESS_DEVICES_SETUP")
	}
	if !rights.Archives {
		missing = append(missing, "FEATURE_ACCESS_ARCHIVES_SETUP")
		log.Warn("у системной учётки нет права настройки архивов FEATURE_ACCESS_ARCHIVES_SETUP: хранилищ в индексе не будет; выдайте право роли учётки в NGP",
			"right", "FEATURE_ACCESS_ARCHIVES_SETUP")
	}
	if !rights.Settings {
		missing = append(missing, "FEATURE_ACCESS_SETTINGS_SETUP")
		log.Warn("у системной учётки нет права настройки параметров FEATURE_ACCESS_SETTINGS_SETUP: исполнитель расписаний не сможет обновлять временные зоны; выдайте право роли учётки в NGP",
			"right", "FEATURE_ACCESS_SETTINGS_SETUP")
	}
	if len(missing) == 0 {
		log.Info("права системной учётки: настройка устройств, архивов и параметров есть")
	}
	return missing, nil
}

type serviceRoleEnsurer interface {
	EnsureServiceRole(ctx context.Context) error
}

// EnsureServiceRole заводит служебную роль бакенда под системной учёткой (ПС-1 приёмки 3.2, П-32-9):
// ею бакенд выводит SecurityManager NGP из застревания (internal/ngp/security_recover.go). Заводить
// её надо заранее: при застревании ChangeConfig не проходит. Ошибка — предупреждение, старт не прерывается.
func EnsureServiceRole(ctx context.Context, log *slog.Logger, system Sessions, ensurer serviceRoleEnsurer) error {
	err := system.Do(ctx, func(ctx context.Context, _ ngp.Session) error { return ensurer.EnsureServiceRole(ctx) })
	if err != nil {
		log.Warn("служебная роль бакенда в NGP не заведена: застревание SecurityManager снять будет нечем", "error", err)
	}
	return err
}

package index

import (
	"strings"

	"github.com/romarus-top/configurator-backend/internal/ngp"
)

// Disk — корень узла NGP: смонтированный раздел (DIRECTORY) или несмонтированное блочное
// устройство (BLOCK_DEVICE), ../ngp.axxon/CIS/InfraServer/FileBrowser.cpp:2491-2507.
// Это disks[] сервера контракта: «диски сервера: на них ставятся тома локальных хранилищ»
// (../consolem/api/profiles/vms.server.json:350-373).
type Disk struct {
	Path      string
	Type      string
	SizeBytes uint64
}

// Типы корня — имена EFileType NGP.
const (
	DiskDirectory   = "DIRECTORY"
	DiskBlockDevice = "BLOCK_DEVICE"
)

// MinBlockDeviceBytes — наименьшее блочное устройство под том: 1 ГиБ (решение владельца 2026-11-26).
const MinBlockDeviceBytes = 1 << 30

// diskProperty — служебное свойство сервера в индексе: его корни. В ответ уходит
// status.observed.disks (httpapi), в properties оно не попадает: kinds его не разрешает.
const diskProperty = "disks"

// volumePathProperty и volumeTypeProperty — служебные свойства тома в снимке: путь и вид тома NGP.
const (
	volumePathProperty = "path"
	volumeTypeProperty = "volume_type"
)

// UsableDisks отбирает корни, пригодные для архива, как клиент AxxonNext: блочное устройство —
// только с правом записи и ненулевым размером, каталог — всегда (права корня NGP проверяет по
// имени и пишет NONE, ../ngp.axxon/CIS/InfraServer/FileBrowser.cpp:2466-2467).
// ../axxonnext.ui/Src/System/ITV.System.Configuration.Controllers/Archives/Descriptors/BaseArchiveDescriptor.cs:326-335.
// Блочное устройство меньше MinBlockDeviceBytes отсеивается: том на нём не создать (решение
// владельца 2026-11-26; в коде NGP и клиента предел не найден). Системный диск не ограничен.
func UsableDisks(roots []ngp.Disk) []Disk {
	var result []Disk
	for _, root := range roots {
		switch root.Type {
		case DiskDirectory:
		case DiskBlockDevice:
			if root.SizeBytes < MinBlockDeviceBytes || (root.Permissions != "READ_WRITE" && root.Permissions != "WRITE") {
				continue
			}
		default:
			continue
		}
		result = append(result, Disk{Path: root.Path, Type: root.Type, SizeBytes: root.SizeBytes})
	}
	return result
}

// DisksOf читает корни сервера из записи индекса.
func DisksOf(entry Entry) []Disk {
	disks, _ := entry.Properties[diskProperty].([]Disk)
	return disks
}

// volumeLayout раскладывает путь тома NGP на поля контракта (решение В-mode, находка Т1-2):
// disk — корень узла с самым длинным совпавшим префиксом пути; object-том — mode dir и dir;
// block-том на всём блочном устройстве — mode part; иначе — файл: mode file, dir и file.
// Путь вне известных корней (том NAS, корни узла не прочитаны) остаётся в disk целиком, без mode.
func volumeLayout(path, volumeType string, disks []Disk) map[string]any {
	if path == "" {
		return nil
	}
	root, found := Disk{}, false
	for _, disk := range disks {
		if disk.Path != "" && underRoot(path, disk.Path) && len(disk.Path) > len(root.Path) {
			root, found = disk, true
		}
	}
	if !found {
		return map[string]any{"disk": path}
	}
	disk := root.Path
	if volumeType == "object" {
		return map[string]any{"disk": disk, "mode": "dir", "dir": path}
	}
	if path == root.Path && root.Type == DiskBlockDevice {
		return map[string]any{"disk": disk, "mode": "part"}
	}
	cut := strings.LastIndexAny(path, `/\`)
	if cut < 0 {
		return map[string]any{"disk": disk, "mode": "file", "file": path}
	}
	dir := path[:cut]
	if dir == "" {
		dir = path[:1]
	}
	return map[string]any{"disk": disk, "mode": "file", "dir": dir, "file": path[cut+1:]}
}

func underRoot(path, root string) bool {
	if path == root {
		return true
	}
	if !strings.HasPrefix(path, root) {
		return false
	}
	if strings.HasSuffix(root, "/") || strings.HasSuffix(root, `\`) {
		return true
	}
	next := path[len(root)]
	return next == '/' || next == '\\'
}

// volumePath — путь тома из свойств NGP: у object-тома — connection_params.path
// (stand_t1_volumes.out.txt:77), у block-тома — volume_id, равный пути (:41-43).
func volumePath(properties map[string]any, volumeType string) string {
	if params, ok := properties[ngp.ConnectionParams].(map[string]any); ok {
		path, _ := params["path"].(string)
		if params["schema"] == "smb" {
			// Т1и-2: у тома SMB path — внутри общей папки smb_share на host (стенд, том AntiqueWhite).
			host, _ := params["host"].(string)
			share, _ := params["smb_share"].(string)
			unc := `\\` + host + `\` + share
			if path != "" {
				unc += `\` + path
			}
			return unc
		}
		if path != "" {
			return path
		}
	}
	if volumeType == "object" {
		return ""
	}
	path, _ := properties["volume_id"].(string)
	return path
}

// volumeLogin — логин тома NAS (ADR-018, правка Т1и): user на верхнем уровне у block-тома,
// connection_params.user у object-тома SMB.
func volumeLogin(properties map[string]any) string {
	if user, _ := properties["user"].(string); user != "" {
		return user
	}
	params, _ := properties[ngp.ConnectionParams].(map[string]any)
	user, _ := params["user"].(string)
	return user
}

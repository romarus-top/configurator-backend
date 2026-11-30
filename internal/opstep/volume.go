package opstep

import (
	"strings"

	"github.com/romarus-top/configurator-backend/internal/ngp"
)

// volumePath собирает путь тома NGP из полей контракта (решение владельца В-mode, находка Т1-2):
// part — раздел disk целиком, file — файл file в папке dir (по умолчанию корень disk),
// dir и object-хранилище — каталог dir (по умолчанию disk). Так путь собирает WebUI
// (../consolem/index.html:8369-8372).
// Имя файла по умолчанию — axxon-<цвет хранилища>.afs (предложено): два block-хранилища на одном
// диске не должны делить один файл, а NGP сверяет путь только внутри хранилища
// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1396-1406).
func volumePath(props map[string]any, storageType, storageUID string) string {
	disk, _ := props["disk"].(string)
	dir, _ := props["dir"].(string)
	file, _ := props["file"].(string)
	mode, _ := props["mode"].(string)
	if storageType == "object" || mode == "dir" {
		if dir != "" {
			return dir
		}
		return disk
	}
	if mode == "part" {
		return disk
	}
	if dir == "" {
		dir = disk
	}
	if file == "" {
		color := storageUID[strings.LastIndex(storageUID, ".")+1:]
		file = "axxon-" + color + ".afs"
	}
	sep := "/"
	if strings.Contains(dir, `\`) || (len(dir) == 2 && dir[1] == ':') {
		sep = `\`
	}
	return strings.TrimRight(dir, `/\`) + sep + file
}

// ngpVolumePath — путь существующего тома NGP: connection_params.path, иначе volume_id
// (у block-тома он равен пути, stand_t1_volumes.out.txt:41-43).
func ngpVolumePath(unit ngp.Unit) string {
	if params, ok := unit.Properties[ngp.ConnectionParams].(map[string]any); ok {
		if path, _ := params["path"].(string); path != "" {
			return path
		}
	}
	path, _ := unit.Properties["volume_id"].(string)
	return path
}

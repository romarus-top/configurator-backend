package fakengp

import (
	"encoding/base32"
	"strings"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
)

// serverDisksProp — служебное свойство сервера набора: его диски status.observed.disks.
const serverDisksProp = "_disks"

// volumePathProp и volumeTypeProp — служебные свойства тома подделки: путь и вид тома NGP.
// NGP их не отдаёт (docs/dev-notes/работа/stand_t1_volumes.out.txt:41-43, :77).
const (
	volumePathProp = "path"
	volumeTypeProp = "volume_type"
	// volumeAutoMountProp — auto_mount тома NGP: от него зависят статус тома в ListUnits и монтирование.
	volumeAutoMountProp = "auto_mount"
)

// volumeAutoMount — монтирует ли NGP том. Том набора без auto_mount берёт enabled, как раньше.
func volumeAutoMount(props map[string]any) bool {
	if value, ok := props[volumeAutoMountProp].(bool); ok {
		return value
	}
	return enabled(props)
}

// volumeStatus — статус тома в ListUnits: ACTIVE при auto_mount=true
// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1958 у block-тома, :1982 у object-тома; Т2-2).
func volumeStatus(props map[string]any) configpb.EUnitStatus {
	if volumeAutoMount(props) {
		return configpb.EUnitStatus_UNIT_STATUS_ACTIVE
	}
	return configpb.EUnitStatus_UNIT_STATUS_INACTIVE
}

// fixtureVolumeProps переводит том набора consolem (disk, mode, dir, file) в путь NGP — так,
// как это делает бакенд при создании (решение В-mode): part — раздел целиком, file — файл в
// папке, dir — каталог object-тома; у тома NAS путь — сам disk.
func fixtureVolumeProps(props, storageProps map[string]any) map[string]any {
	out := make(map[string]any, len(props)+2)
	for k, v := range props {
		out[k] = v
	}
	disk, _ := props["disk"].(string)
	dir, _ := props["dir"].(string)
	file, _ := props["file"].(string)
	mode, _ := props["mode"].(string)
	path := disk
	switch mode {
	case "file":
		if dir == "" {
			dir = disk
		}
		if file == "" {
			file = "axxon.afs"
		}
		path = joinVolumePath(dir, file)
	case "dir":
		if dir != "" {
			path = dir
		}
	}
	volumeType, _ := storageProps["storage_type"].(string)
	if volumeType == "" {
		volumeType = "block"
	}
	out[volumePathProp] = path
	out[volumeTypeProp] = volumeType
	return out
}

func normalizeVolumePath(path string) string {
	if path == "/" || strings.HasSuffix(path, `:\`) {
		return path
	}
	return strings.TrimRight(path, `/\`)
}

func joinVolumePath(dir, file string) string {
	sep := "/"
	if strings.Contains(dir, `\`) || (len(dir) == 2 && dir[1] == ':') {
		sep = `\`
	}
	return strings.TrimRight(dir, `/\`) + sep + file
}

// blockVolumeID — id block-тома NGP: base32 пути без «=»
// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:443-446; stand_t1_volumes.out.txt:33).
func blockVolumeID(path string) string {
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte(path))
}

// volumeSettings — параметры тома из запроса ChangeConfig, прочитанные как у NGP: из свойств,
// вложенных в volume_type, затем из группы connection_params
// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1342-1366). Плоский path на верхнем
// уровне NGP не читает.
type volumeSettings struct {
	volumeType string
	hasType    bool
	path       string
	label      string
	volumeID   string
	size       uint64
	format     bool
	aesKey     string
}

func readVolumeSettings(child *configpb.Unit) volumeSettings {
	var result volumeSettings
	result.size = changeUint64Property(child, "volume_size")
	result.format, _ = changeBoolProperty(child, "format")
	result.aesKey = changeStringProperty(child, "aes_key_hex")
	for _, property := range child.GetProperties() {
		if property.GetId() != volumeTypeProp {
			continue
		}
		result.hasType = true
		result.volumeType = property.GetValueString()
		read := func(properties []*configpb.Property) {
			for _, nested := range properties {
				switch nested.GetId() {
				case "file_name", "path":
					if value := nested.GetValueString(); value != "" {
						result.path = value
					}
				case "label":
					result.label = nested.GetValueString()
				case "volume_id":
					result.volumeID = nested.GetValueString()
				case "volume_size":
					if value, ok := nested.GetValue().(*configpb.Property_ValueUint64); ok {
						result.size = value.ValueUint64
					}
				}
			}
		}
		read(property.GetProperties())
		for _, nested := range property.GetProperties() {
			if nested.GetId() == "connection_params" {
				read(nested.GetValueProperties().GetProperties())
			}
		}
	}
	return result
}

// fakeRoots — корни узла для ListDirectory. Диски сервера набора: раздел, на котором в наборе
// стоит том режима part, — блочное устройство, остальные — смонтированные каталоги
// (../ngp.axxon/CIS/InfraServer/FileBrowser.cpp:2491-2507). Узел без дисков в наборе отдаёт
// прежнюю пару: каталог /var/lib/ngp и устройство /dev/sdb.
func (st *Store) fakeRoots(node string) []*configpb.FileInfo {
	server, ok := st.byUID[node]
	if !ok {
		server, ok = st.byUID["hosts/"+node]
	}
	raw, _ := server.Props[serverDisksProp].([]any)
	if !ok || len(raw) == 0 {
		return []*configpb.FileInfo{
			{Path: "/var/lib/ngp", Name: "ngp", Type: configpb.EFileType_DIRECTORY, Perms: configpb.EFSPermissions_READ_WRITE, SizeBytes: 4 << 30},
			{Path: "/dev/sdb", Name: "sdb", Type: configpb.EFileType_BLOCK_DEVICE, Perms: configpb.EFSPermissions_READ_WRITE, SizeBytes: 2 << 40},
		}
	}
	parts := map[string]bool{}
	for _, storage := range st.Storages {
		if storage.NodeUID != server.UID {
			continue
		}
		for _, volume := range st.Volumes {
			if volume.StorageUID == storage.UID && volume.Props["mode"] == "part" {
				disk, _ := volume.Props["disk"].(string)
				parts[disk] = true
			}
		}
	}
	var result []*configpb.FileInfo
	for _, item := range raw {
		disk, _ := item.(map[string]any)
		path, _ := disk["disk"].(string)
		size, _ := disk["sizeBytes"].(float64)
		info := &configpb.FileInfo{
			Path: path, Name: path, Type: configpb.EFileType_DIRECTORY,
			Perms: configpb.EFSPermissions_READ_WRITE, SizeBytes: uint64(size),
		}
		if parts[path] {
			info.Type = configpb.EFileType_BLOCK_DEVICE
		}
		result = append(result, info)
	}
	return result
}

// fakeVolumeID — volume_id тома, как его отдаёт NGP: у block-тома — путь (stand_t1_volumes.out.txt:41-43),
// у object-тома — сохранённый UUID (:77), без него — uid тома. По нему же NGP ищет том
// в FormatVolumes и GetVolumesState (ключ ответа — путь, stand_t1_volumes.out.txt:44).
func fakeVolumeID(volume Volume) string {
	path, _ := volume.Props[volumePathProp].(string)
	if volume.Props[volumeTypeProp] == "block" && path != "" {
		return path
	}
	if value, _ := volume.Props["volume_id"].(string); value != "" {
		return value
	}
	return volume.UID
}

// splitUNC делит сетевой путь «\\host\share\rest» на сервер, общую папку и путь внутри неё.
func splitUNC(path string) (host, share, rest string) {
	parts := strings.SplitN(strings.TrimLeft(path, `\/`), `\`, 3)
	host = parts[0]
	if len(parts) > 1 {
		share = parts[1]
	}
	if len(parts) > 2 {
		rest = parts[2]
	}
	return host, share, rest
}

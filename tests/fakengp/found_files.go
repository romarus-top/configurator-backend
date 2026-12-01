package fakengp

import (
	"slices"
	"strings"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
)

// FoundFile — файл block-тома (.afs) или папка object-тома на диске узла вне конфигурации: записи
// прежних хранилищ (findVolumes, план 2.1, X4). Набор не описывает файлы дисков, поэтому подделка
// сеет их одним правилом, как встроенный сервер контракта (../consolem/api/profiles.js:549-568).
// UNVERIFIED: имена и размеры условные; на стенде остаются файлы удалённых без стирания томов
// (docs/dev-notes/стенд-2.1-пробы.md:147).
type FoundFile struct {
	Node   string `json:"node"`
	Path   string `json:"path"`
	Object bool   `json:"object"`
	Size   uint64 `json:"size"`
}

const (
	foundTiB = uint64(1) << 40
	foundGiB = uint64(1) << 30
)

// seedFoundFiles кладёт на каждый не системный диск сервера набора файл .afs и папку object-тома.
// Диск, занятый разделом (mode part), файловой системы не имеет — на нём ничего нет.
func (st *Store) seedFoundFiles() {
	parts := map[string]bool{}
	for _, unit := range st.Units {
		if unit.Kind == "volume" && unit.Props["mode"] == "part" {
			disk, _ := unit.Props["disk"].(string)
			if archive, ok := st.byUID[unit.ParentID]; ok {
				parts[archive.ParentID+"|"+disk] = true
			}
		}
	}
	for _, unit := range st.Units {
		raw, _ := unit.Props[serverDisksProp].([]any)
		for _, item := range raw {
			disk, _ := item.(map[string]any)
			path, _ := disk["disk"].(string)
			if path == "" || disk["system"] == true || parts[unit.UID+"|"+path] {
				continue
			}
			size := diskNumber(disk["sizeBytes"])
			st.Files = append(st.Files,
				FoundFile{Node: unit.UID, Path: path + `\Axxon\Архив 2024.afs`, Size: min(800*foundGiB, size)},
				FoundFile{Node: unit.UID, Path: path + `\AxxonArchive\Объектный`, Object: true, Size: min(foundTiB, size)},
			)
		}
	}
}

// rememberBlockFile записывает файл block-тома: после удаления без стирания он остаётся на диске.
func (s *Server) rememberBlockFile(node, path string, size uint64) {
	s.forgetFile(node, path)
	s.store.Files = append(s.store.Files, FoundFile{Node: node, Path: path, Size: size})
}

// forgetFile стирает файл или папку тома: удаление со стиранием (remove_file, erase_volume_data).
func (s *Server) forgetFile(node, path string) {
	path = normalizeVolumePath(path)
	s.store.Files = slices.DeleteFunc(s.store.Files, func(f FoundFile) bool {
		return f.Node == node && normalizeVolumePath(f.Path) == path
	})
}

func (s *Server) foundObjectLocked(node, path string) (FoundFile, bool) {
	path = normalizeVolumePath(path)
	for _, file := range s.store.Files {
		if file.Object && file.Node == node && normalizeVolumePath(file.Path) == path {
			return file, true
		}
	}
	return FoundFile{}, false
}

type fsLeaf struct {
	path string
	dir  bool
	size uint64
}

// fsLeavesLocked — известные пути узла: файлы и папки томов (сеяные, оставленные, из конфигурации).
func (s *Server) fsLeavesLocked(node string) []fsLeaf {
	node = strings.TrimPrefix(node, "hosts/")
	var leaves []fsLeaf
	if s.store == nil {
		return nil
	}
	for _, file := range s.store.Files {
		if file.Node == node {
			leaves = append(leaves, fsLeaf{path: file.Path, dir: file.Object, size: file.Size})
		}
	}
	for key := range s.volumeData {
		if key.node == node {
			leaves = append(leaves, fsLeaf{path: key.path, dir: true})
		}
	}
	for _, volume := range s.store.Volumes {
		storage, ok := s.storageByUID(volume.StorageUID)
		path, _ := volume.Props[volumePathProp].(string)
		if !ok || storage.NodeUID != node || path == "" {
			continue
		}
		leaves = append(leaves, fsLeaf{path: path, dir: volume.Props[volumeTypeProp] == "object"})
	}
	return leaves
}

// childrenLocked перечисляет содержимое каталога: следующий шаг пути каждого известного пути под ним.
// Регистр различается, как на стенде (docs/dev-notes/стенд-2.1-пробы.md:149).
func (s *Server) childrenLocked(node, dir string) []*configpb.FileInfo {
	base := strings.TrimRight(dir, `/\`)
	byName := map[string]*configpb.FileInfo{}
	for _, leaf := range s.fsLeavesLocked(node) {
		path := normalizeVolumePath(leaf.path)
		if len(path) <= len(base)+1 || !strings.HasPrefix(path, base) || (path[len(base)] != '\\' && path[len(base)] != '/') {
			continue
		}
		sep := path[len(base) : len(base)+1]
		rest := path[len(base)+1:]
		name, _, nested := strings.Cut(strings.ReplaceAll(rest, `/`, `\`), `\`)
		info := &configpb.FileInfo{Path: base + sep + name, Name: name, Type: configpb.EFileType_DIRECTORY, Perms: configpb.EFSPermissions_READ_WRITE}
		if !nested && !leaf.dir {
			info.Type = configpb.EFileType_REGULAR_FILE
			info.SizeBytes = leaf.size
		}
		if _, seen := byName[name]; !seen || info.Type == configpb.EFileType_DIRECTORY {
			byName[name] = info
		}
	}
	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	slices.Sort(names)
	entries := make([]*configpb.FileInfo, 0, len(names))
	for _, name := range names {
		entries = append(entries, byName[name])
	}
	return entries
}

// knownAncestorLocked — каталог лежит на пути к известному тому или файлу.
func (s *Server) knownAncestorLocked(node, dir string) bool {
	base := strings.TrimRight(dir, `/\`)
	for _, leaf := range s.fsLeavesLocked(node) {
		path := normalizeVolumePath(leaf.path)
		if path == base && leaf.dir {
			return true
		}
		if len(path) > len(base)+1 && strings.HasPrefix(path, base) && (path[len(base)] == '\\' || path[len(base)] == '/') {
			return true
		}
	}
	return false
}

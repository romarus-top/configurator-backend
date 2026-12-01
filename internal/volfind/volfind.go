// Package volfind ищет тома с записями на дисках узла NGP для команды findVolumes вида archive.local
// (план 2.1, раздел 3.2, X4; ../consolem/api/BACKEND.md:163, :223).
//
// NGP списка томов вне конфигурации не даёт. Поэтому бакенд обходит каталоги ListDirectory и
// проверяет каждый каталог ProbeVolume: object-том отвечает OK или ENCRYPTED, прочее — NOT_A_VOLUME
// (стенд — docs/dev-notes/стенд-2.1-пробы.md:147). Block-том проверить нечем: ProbeVolume block-тома
// не реализован (там же), поэтому кандидат — файл с расширением .afs. Раздел SolidStore целиком
// (mode part) не находится: на блочном устройстве нет каталогов. Период записей и прежнее хранилище
// не отдаются: источника в NGP нет (В-104).
package volfind

import (
	"context"
	"errors"
	"sort"
	"strings"

	"configurator-backend/internal/ngp"
)

// Пределы обхода: глубина каталогов под стартовым и число чтений ListDirectory за один вызов.
// Обход идёт синхронно в запросе, поэтому он ограничен; тома глубже человек находит, назвав папку (path).
const (
	MaxDepth    = 4
	MaxListings = 500
)

// FS — чтения файловой системы узла: ngp.Conn.
type FS interface {
	ListDir(ctx context.Context, node, path string) ([]ngp.Disk, error)
	ProbeVolume(ctx context.Context, node, path, key string) (ngp.VolumeProbe, error)
}

// Root — корень узла: disk контракта. System — корень «/»: его не обходим.
type Root struct {
	Path   string
	System bool
}

// Address — адрес тома контракта: disk, mode, dir, file.
type Address struct {
	Disk, Mode, Dir, File string
}

// Request — где искать: узел, его корни, папка человека (пусто — все корни) и тома хранилищ сервера.
type Request struct {
	Node     string
	Roots    []Root
	Path     string
	Attached []Address
}

// Item — строка ответа findVolumes.
type Item struct {
	Address
	SizeBytes uint64
	Storage   string
	Encrypted bool
}

type walker struct {
	ctx      context.Context
	fs       FS
	node     string
	listings int
	items    []Item
}

// Find обходит каталоги и возвращает найденные тома без подключённых к хранилищам сервера.
func Find(ctx context.Context, fs FS, req Request) ([]Item, error) {
	w := &walker{ctx: ctx, fs: fs, node: req.Node}
	if strings.TrimSpace(req.Path) == "" {
		for _, root := range req.Roots {
			if root.System || root.Path == "" {
				continue
			}
			if err := w.walk(root.Path, listPath(root.Path), 0); err != nil {
				return nil, err
			}
		}
	} else if err := w.findIn(req.Roots, req.Path); err != nil {
		return nil, err
	}
	attached := map[string]bool{}
	for _, address := range req.Attached {
		attached[addressKey(address)] = true
	}
	result := w.items[:0]
	for _, item := range w.items {
		if !attached[addressKey(item.Address)] {
			result = append(result, item)
		}
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Disk != result[j].Disk {
			return result[i].Disk < result[j].Disk
		}
		return sortKey(result[i].Address) < sortKey(result[j].Address)
	})
	return result, nil
}

// findIn находит папку человека без учёта регистра и вида косой черты (../consolem/api/BACKEND.md:163)
// и обходит её. NGP регистр различает (стенд-2.1-пробы.md:149), поэтому путь разрешается по шагам.
func (w *walker) findIn(roots []Root, path string) error {
	wanted := pathKey(path)
	var root Root
	found := false
	for _, candidate := range roots {
		key := pathKey(candidate.Path)
		if candidate.System || candidate.Path == "" {
			continue
		}
		if (wanted == key || strings.HasPrefix(wanted, key+`\`)) && (!found || len(key) > len(pathKey(root.Path))) {
			root, found = candidate, true
		}
	}
	if !found {
		return nil
	}
	rest := strings.TrimPrefix(wanted[len(pathKey(root.Path)):], `\`)
	current := listPath(root.Path)
	depth := 0
	if rest != "" {
		segments := strings.Split(rest, `\`)
		for i, segment := range segments {
			entries, err := w.list(current)
			if err != nil || entries == nil {
				return err
			}
			next, ok := entryNamed(entries, segment)
			if !ok {
				return nil
			}
			if next.Type != "DIRECTORY" {
				if i == len(segments)-1 && isBlockFile(next) {
					w.addFile(root.Path, current, next)
				}
				return nil
			}
			current = next.Path
		}
		// Сама папка может быть object-томом.
		object, err := w.probe(root.Path, current)
		if err != nil || object {
			return err
		}
	}
	return w.walk(root.Path, current, depth)
}

func (w *walker) walk(disk, dir string, depth int) error {
	entries, err := w.list(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		switch {
		case isBlockFile(entry):
			w.addFile(disk, dir, entry)
		case entry.Type == "DIRECTORY" && depth+1 <= MaxDepth:
			object, err := w.probe(disk, entry.Path)
			if err != nil {
				return err
			}
			if !object {
				if err := w.walk(disk, entry.Path, depth+1); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// list читает каталог. Ошибка файловой системы (нет каталога, нет прав) — пустой каталог; предел
// чтений исчерпан — тоже: обход отдаёт то, что успел найти.
func (w *walker) list(dir string) ([]ngp.Disk, error) {
	if w.listings >= MaxListings {
		return nil, nil
	}
	w.listings++
	entries, err := w.fs.ListDir(w.ctx, w.node, dir)
	if errors.Is(err, ngp.ErrFSError) {
		return []ngp.Disk{}, nil
	}
	return entries, err
}

// probe проверяет каталог как object-том: OK — том, ENCRYPTED — зашифрованный том
// (ключа поиск не знает; стенд-2.1-пробы.md:150).
func (w *walker) probe(disk, dir string) (bool, error) {
	probe, err := w.fs.ProbeVolume(w.ctx, w.node, dir, "")
	if err != nil {
		return false, ngp.ToProblem(err)
	}
	switch probe.Status {
	case "OK", "ENCRYPTED":
		w.items = append(w.items, Item{
			Address: Address{Disk: disk, Mode: "dir", Dir: dir}, SizeBytes: probe.CapacityBytes,
			Storage: "object", Encrypted: probe.Status == "ENCRYPTED",
		})
		return true, nil
	}
	return false, nil
}

func (w *walker) addFile(disk, dir string, entry ngp.Disk) {
	w.items = append(w.items, Item{
		Address: Address{Disk: disk, Mode: "file", Dir: dir, File: entry.Name}, SizeBytes: entry.SizeBytes, Storage: "block",
	})
}

func isBlockFile(entry ngp.Disk) bool {
	return entry.Type == "REGULAR_FILE" && strings.HasSuffix(strings.ToLower(entry.Name), ".afs")
}

func entryNamed(entries []ngp.Disk, lowered string) (ngp.Disk, bool) {
	for _, entry := range entries {
		if strings.ToLower(entry.Name) == lowered {
			return entry, true
		}
	}
	return ngp.Disk{}, false
}

// listPath — путь корня для ListDirectory: «D:» без косой черты NGP не примет как абсолютный путь.
func listPath(path string) string {
	if len(path) == 2 && path[1] == ':' {
		return path + `\`
	}
	return path
}

// pathKey сравнивает пути без учёта регистра, вида косой черты и косой черты в конце.
func pathKey(path string) string {
	return strings.TrimRight(strings.ReplaceAll(strings.ToLower(strings.TrimSpace(path)), "/", `\`), `\`)
}

func addressKey(a Address) string {
	mode := a.Mode
	if mode == "" {
		mode = "file"
	}
	return strings.Join([]string{pathKey(a.Disk), mode, pathKey(a.Dir), strings.ToLower(a.File)}, "|")
}

// sortKey ставит содержимое папки перед соседними папками с тем же началом имени.
func sortKey(a Address) string {
	path := a.Dir
	if a.File != "" {
		path += `\` + a.File
	}
	return strings.NewReplacer(`\`, "\x00", "/", "\x00").Replace(path)
}

package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/unitcreate"
	"configurator-backend/internal/volfind"
)

// directKindAction выполняет команды вида, которые только читают, без записи операции: findVolumes
// вида archive.local и generateKey вида volume (план 2.1, раздел 3.2, X4). Вернёт ok=false — команда не из них.
func (s *OperationService) directKindAction(ctx context.Context, idx *index.Index, kind, action string, params map[string]any) (any, bool, error) {
	switch {
	case kind == "volume" && action == "generateKey":
		key, err := newVolumeKey()
		return map[string]any{"result": map[string]any{"key": key}}, true, err
	case kind == "archive.local" && action == "findVolumes":
		items, err := s.findVolumes(ctx, idx, params)
		return map[string]any{"result": map[string]any{"items": items}}, true, err
	case kind == "server" && action == "probe":
		body, _, err := s.probeServer(ctx, params)
		return body, true, err
	}
	return nil, false, nil
}

// newVolumeKey — ключ AES-256 тома: 32 случайных байта, 64 знака hex. Бакенд его не хранит
// (../consolem/api/BACKEND.md:166).
func newVolumeKey() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

func (s *OperationService) findVolumes(ctx context.Context, idx *index.Index, params map[string]any) ([]map[string]any, error) {
	serverID, _ := params["serverId"].(string)
	server, err := idx.Get(serverID)
	if serverID == "" || err != nil || server.Kind != "server" {
		p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "Укажите сервер: тома ищут на его дисках")
		p.Field = "/params/serverId"
		return nil, p
	}
	path, _ := params["path"].(string)
	node, err := s.probeNode(ctx, idx, serverID)
	if err != nil {
		return nil, err
	}
	disks, err := s.Runner.Conn.CachedRoots(ctx, node)
	if err != nil {
		return nil, err
	}
	var roots []volfind.Root
	for _, disk := range disks {
		if disk.Type == index.DiskDirectory {
			// Системный корень — «/», как в disks[] сервера (unitrender.go).
			roots = append(roots, volfind.Root{Path: disk.Path, System: disk.Path == "/"})
		}
	}
	found, err := volfind.Find(ctx, s.Runner.Conn, volfind.Request{
		Node: node, Roots: roots, Path: path, Attached: attachedVolumes(idx, serverID),
	})
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(found))
	for _, item := range found {
		row := map[string]any{"disk": item.Disk, "mode": item.Mode, "dir": item.Dir, "sizeBytes": item.SizeBytes, "storage": item.Storage}
		if item.File != "" {
			row["file"] = item.File
		}
		if item.Encrypted {
			row["encrypted"] = true
		}
		items = append(items, row)
	}
	return items, nil
}

// attachedVolumes — адреса томов локальных хранилищ сервера: такие тома findVolumes не называет.
func attachedVolumes(idx *index.Index, serverID string) []volfind.Address {
	page, err := idx.List(index.Filter{Kinds: []string{"volume"}}, "", 100000)
	if err != nil {
		return nil
	}
	var result []volfind.Address
	for _, item := range page.Items {
		archive, err := idx.Get(item.Entry.ParentID)
		if err != nil || archive.ParentID != serverID {
			continue
		}
		props := item.Entry.Properties
		address := volfind.Address{}
		address.Disk, _ = props["disk"].(string)
		address.Mode, _ = props["mode"].(string)
		address.Dir, _ = props["dir"].(string)
		address.File, _ = props["file"].(string)
		result = append(result, address)
	}
	return result
}

// checkAttachExisting сверяет тома с attachExisting с дисками сервера до записи: по адресу должен
// лежать том с записями (notFound), его тип хранения — как у хранилища (storageMismatch).
// ../consolem/api/BACKEND.md:223. Object-том узнаётся по ProbeVolume, block-том — по файлу .afs
// (стенд-2.1-пробы.md:147); раздел целиком (mode part) не проверить — notFound.
func (s *OperationService) checkAttachExisting(ctx context.Context, idx *index.Index, rows []unitcreate.UnitCreate, checked []unitcreate.RowResult) error {
	for i, row := range rows {
		if i >= len(checked) || checked[i].Failed != nil {
			continue
		}
		failed, err := s.attachFailure(ctx, idx, row, nil, "")
		if err != nil {
			return err
		}
		if failed != nil {
			checked[i].Failed = failed
			checked[i].Plan = nil
		}
	}
	return nil
}

func (s *OperationService) attachFailure(ctx context.Context, idx *index.Index, row unitcreate.UnitCreate, parent *unitcreate.UnitCreate, at string) (*unitcreate.Failure, error) {
	if row.Kind == "volume" && row.Properties["attachExisting"] == true {
		serverID, storage := "", "block"
		switch {
		case parent != nil && parent.Kind == "archive.local" && parent.ParentID != nil:
			serverID = *parent.ParentID
			if value, _ := parent.Properties["storage"].(string); value != "" {
				storage = value
			}
		case parent == nil && row.ParentID != nil:
			archive, err := idx.Get(*row.ParentID)
			if err == nil && archive.Kind == "archive.local" {
				serverID = archive.ParentID
				if value, _ := archive.Properties["storage"].(string); value != "" {
					storage = value
				}
			}
		}
		if serverID != "" {
			found, encrypted, err := s.attachedStorage(ctx, idx, serverID, row.Properties)
			if err != nil {
				return nil, err
			}
			if key, _ := row.Properties["encryptionKey"].(string); key != "" && encrypted {
				// Ключ не открывает записи тома (ProbeVolume ENCRYPTED, стенд-2.1-пробы.md:150).
				return &unitcreate.Failure{Code: problem.CodeValidationFailed, Field: at + "/properties/encryptionKey", Params: map[string]any{"reason": "keyMismatch"}}, nil
			}
			reason := ""
			switch {
			case found == "":
				reason = "notFound"
			case found != storage:
				reason = "storageMismatch"
			}
			if reason != "" {
				return &unitcreate.Failure{Code: problem.CodeValidationFailed, Field: at + "/properties/attachExisting", Params: map[string]any{"reason": reason}}, nil
			}
		}
	}
	for i := range row.Children {
		failed, err := s.attachFailure(ctx, idx, row.Children[i], &row, at+"/children/"+strconv.Itoa(i))
		if failed != nil || err != nil {
			return failed, err
		}
	}
	return nil, nil
}

// attachedStorage — тип хранения тома с записями по адресу: "object", "block" или "" — тома нет.
// encrypted — ProbeVolume с ключом строки (или без него) ответил ENCRYPTED: ключ не открывает записи.
func (s *OperationService) attachedStorage(ctx context.Context, idx *index.Index, serverID string, props map[string]any) (storage string, encrypted bool, err error) {
	node, err := s.probeNode(ctx, idx, serverID)
	if err != nil {
		return "", false, err
	}
	key, _ := props["encryptionKey"].(string)
	dir, _ := props["dir"].(string)
	file, _ := props["file"].(string)
	switch props["mode"] {
	case "dir":
		probe, err := s.Runner.Conn.ProbeVolume(ctx, node, dir, key)
		if err != nil {
			return "", false, ngp.ToProblem(err)
		}
		if probe.Status == "OK" || probe.Status == "ENCRYPTED" {
			return "object", probe.Status == "ENCRYPTED", nil
		}
		return "", false, nil
	case "file", nil:
		entries, err := s.Runner.Conn.ListDir(ctx, node, dir)
		if errors.Is(err, ngp.ErrFSError) {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		for _, entry := range entries {
			if entry.Type == "REGULAR_FILE" && entry.Name == file && strings.HasSuffix(strings.ToLower(file), ".afs") {
				return "block", false, nil
			}
		}
	}
	return "", false, nil
}

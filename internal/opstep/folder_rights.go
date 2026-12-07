package opstep

import (
	"context"
	"encoding/json"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
	"configurator-backend/internal/problem"
)

// folderStep — шаг меняет папки: создание, переименование, перенос, удаление папки или состав
// папок объекта (шаг folders, patch с folders). field — указатель отказа для строки.
func (s *Stepper) folderStep(item oprec.Item) (field string, ok bool) {
	switch item.Action {
	case "folders":
		return "/folders", true
	case "patch":
		if itemKind(s, item) == "folder" {
			return "", true
		}
		var object map[string]json.RawMessage
		if json.Unmarshal(item.Req, &object) == nil {
			if _, found := object["folders"]; found {
				return "/folders", true
			}
		}
	case "createUnit":
		if body, err := parseCreateHeader(item); err == nil && body.Kind == "folder" {
			return "", true
		}
	case "delete", "removed", "move":
		if itemKind(s, item) == "folder" {
			return "", true
		}
	}
	return "", false
}

// denyFolderStep — правило контракта «папки ведёт только Администратор» (api-access.js:300, роль
// с unr). NGP пускает к ChangeGroups и к составу групп по FEATURE_ACCESS_DEVICES_SETUP
// (../ngp.axxon/BL/NativeBL/GroupManager.cpp:567-571), поэтому отказ даёт бакенд до записи в NGP
// (П0-2 приёмки 3.2). Сбой чтения прав — тоже отказ строки до записи: NGP ничего не менял.
func (s *Stepper) denyFolderStep(ctx context.Context, conn *ngp.Conn, item oprec.Item) (oprun.StepResult, bool) {
	field, ok := s.folderStep(item)
	if !ok {
		return oprun.StepResult{}, false
	}
	admin, err := conn.IsAdmin(ctx)
	if err != nil {
		return failResult(item, problem.CodeUpstreamUnavailable, nil), true
	}
	if admin {
		return oprun.StepResult{}, false
	}
	var params map[string]any
	if field != "" {
		params = map[string]any{"field": field}
	}
	return failResult(item, problem.CodePermissionDenied, params), true
}

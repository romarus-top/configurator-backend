package rules

import (
	"context"
	"net/http"
	"sort"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/rulecomp"
)

// AuthorNGP — чтения NGP под сеансом автора: доступ сеанса к камерам и встроенная роль «Администратор».
// *ngp.Conn подходит.
type AuthorNGP interface {
	BatchGetCameras(context.Context, []string) ([]ngp.Camera, []string, []string, error)
	IsAdmin(context.Context) (bool, error)
}

// NGPAuthor — права автора правила (план 3.3, раздел 3.3; контракт C/tests/api-automation.js:394-416).
// Автор отвечает за всё, что правило называет: элементы include целей событий, шагов-действий и
// ожидаемых событий waitEvent. Условия и exclude не судятся — как образец
// (../consolem/api/rule-engine.js:455-466).
//
// Право на объект — Camera.camera_access сеанса автора из BatchGetCameras (NGP сводит объектное
// право, право папок и умолчание роли: ../ngp.axxon/BL/NativeBL/NodeService.cpp:892-910). У всех
// событий и действий камеры, детектора и источника событий в справочнике — FULL класса cam
// (internal/kinds/data/kinds.json), поэтому достаточно одного уровня. Область (папка, домен)
// судится правом reference.ruleTargets.areaRight (cam FULL) на все камеры области на момент записи:
// NGP не отдаёт право роли на группу текущему сеансу. Действие сервера с правом admin — только
// «Администратору». «Администратор» (unr) проходит без чтения камер.
type NGPAuthor struct {
	NGP AuthorNGP
}

type namedTarget struct {
	uid  string
	area string
	// server — элемент назван действием сервера (нужен admin), а не событием.
	serverAction bool
}

func (a NGPAuthor) CheckAuthor(ctx context.Context, _ ngp.Session, content rulecomp.Content, idx *index.Index) error {
	named := namedTargets(content)
	if len(named) == 0 {
		return nil
	}
	admin, err := a.NGP.IsAdmin(ctx)
	if err != nil {
		return err
	}
	if admin {
		return nil
	}
	// Камеры, которые нужно прочитать: сами камеры, камеры детекторов, камеры областей.
	need := map[string][]string{} // uid элемента → камеры, на которые нужно FULL
	for _, item := range named {
		key := item.area + "|" + item.uid
		if _, ok := need[key]; ok {
			continue
		}
		need[key] = authorCameras(item, idx)
	}
	var aps []string
	seen := map[string]bool{}
	for _, cameras := range need {
		for _, ap := range cameras {
			if !seen[ap] {
				seen[ap] = true
				aps = append(aps, ap)
			}
		}
	}
	sort.Strings(aps)
	access := map[string]int32{}
	if len(aps) > 0 {
		cameras, _, unreachable, err := a.NGP.BatchGetCameras(ctx, aps)
		if err != nil {
			return err
		}
		if len(unreachable) > 0 {
			return problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "Узел камеры правила недоступен: права автора не проверены")
		}
		for _, camera := range cameras {
			access[camera.AccessPoint] = camera.Access
		}
	}
	for _, item := range named {
		if item.serverAction {
			if entry, err := idx.Get(item.uid); err == nil && entry.Kind == "server" {
				return authorDenied(item)
			}
		}
		for _, ap := range need[item.area+"|"+item.uid] {
			if access[ap] < ngp.CameraAccessFull {
				return authorDenied(item)
			}
		}
	}
	return nil
}

func authorDenied(item namedTarget) *problem.Problem {
	p := problem.New(http.StatusForbidden, problem.CodePermissionDenied, "Нет права на объект правила")
	target := map[string]any{"uid": item.uid}
	if item.area != "" {
		target["area"] = item.area
	}
	p.Params = map[string]any{"target": target}
	return p
}

// authorCameras — камеры, право FULL на которые нужно автору для элемента цели.
func authorCameras(item namedTarget, idx *index.Index) []string {
	switch item.area {
	case "folder":
		return areaCameras(idx, index.Filter{FolderID: item.uid})
	case "domain":
		return areaCameras(idx, index.Filter{DomainID: item.uid, Kinds: []string{"camera"}})
	case "":
	default:
		return nil
	}
	entry, err := idx.Get(item.uid)
	if err != nil {
		// Объекта нет в индексе — это забота проверки содержимого (rule.targetGone), не прав.
		return nil
	}
	switch entry.Kind {
	case "camera":
		return []string{entry.UID}
	case "det", "eventsrc":
		if entry.ParentID != "" {
			return []string{entry.ParentID}
		}
	}
	return nil
}

func areaCameras(idx *index.Index, filter index.Filter) []string {
	page, err := idx.List(filter, "", 100000)
	if err != nil {
		return nil
	}
	var out []string
	for _, item := range page.Items {
		if item.Entry.Kind == "camera" {
			out = append(out, item.Entry.UID)
		}
	}
	return out
}

// namedTargets — элементы include целей событий, шагов-действий (с ветками) и waitEvent.
func namedTargets(content rulecomp.Content) []namedTarget {
	var out []namedTarget
	add := func(raw any, serverAction bool) {
		target, _ := raw.(map[string]any)
		if target == nil {
			return
		}
		rows, _ := target["include"].([]any)
		for _, row := range rows {
			m, _ := row.(map[string]any)
			uid, _ := m["uid"].(string)
			if uid == "" {
				continue
			}
			area, _ := m["area"].(string)
			out = append(out, namedTarget{uid: uid, area: area, serverAction: serverAction && area == ""})
		}
	}
	triggers, _ := content["triggers"].([]any)
	for _, raw := range triggers {
		if tr, ok := raw.(map[string]any); ok {
			add(tr["target"], false)
		}
	}
	var walk func([]any)
	walk = func(steps []any) {
		for _, raw := range steps {
			step, _ := raw.(map[string]any)
			if step == nil {
				continue
			}
			if action, _ := step["action"].(string); action != "" {
				if source, _ := step["source"].(string); source == "" {
					add(step["target"], serverAdminAction(action))
				}
			}
			if event, ok := step["event"].(map[string]any); ok {
				add(event["target"], false)
			}
			for _, branch := range []string{"yes", "no"} {
				if list, ok := step[branch].([]any); ok {
					walk(list)
				}
			}
		}
	}
	steps, _ := content["steps"].([]any)
	walk(steps)
	return out
}

// serverAdminAction — действия сервера с right.level admin в справочнике видов (internal/kinds/data/kinds.json).
func serverAdminAction(action string) bool {
	switch action {
	case "program", "service", "setLogLevel":
		return true
	}
	return false
}

package rulecomp

type targetSpec struct {
	objects   []Object
	folders   []Object
	groups    []string
	domainUID string
	fromEvent bool
}

func (t targetSpec) empty() bool {
	return len(t.objects) == 0 && len(t.groups) == 0 && t.domainUID == "" && !t.fromEvent
}

func resolveTarget(raw any, idx Index, field string) (targetSpec, *Issue) {
	if raw == nil {
		return targetSpec{}, nil
	}
	m := object(raw)
	if m == nil {
		return targetSpec{}, nil
	}
	if len(list(m["exclude"])) > 0 {
		// У GroupCondition/GroupActionEx нет исключений: docs/dev-notes/ngp-ответы-3.3.md:61.
		e := notSupported(field, "target.notDeclared", map[string]any{"target": "exclude"})
		return targetSpec{}, &e
	}
	if len(list(m["gone"])) > 0 {
		e := invalid(field, "rule.targetGone", map[string]any{"gone": m["gone"]})
		return targetSpec{}, &e
	}
	var out targetSpec
	out.fromEvent, _ = m["fromEvent"].(bool)
	targets := Catalog().Reference.RuleTargets
	if out.fromEvent && !targets.FromEvent {
		e := notSupported(field, "target.notDeclared", map[string]any{"target": "fromEvent"})
		return targetSpec{}, &e
	}
	for _, row := range objects(m["include"]) {
		uid := text(row, "uid")
		area := text(row, "area")
		object, ok := idx.Object(uid)
		if !ok {
			e := invalid(field, "rule.targetGone", map[string]any{"uid": uid})
			return targetSpec{}, &e
		}
		if area != "" && !contains(targets.Areas, area) {
			e := notSupported(field, "target.notDeclared", map[string]any{"area": area})
			return targetSpec{}, &e
		}
		switch area {
		case "":
			out.objects = append(out.objects, object)
		case "folder":
			// Динамическая папка — GUID GroupManager: docs/dev-notes/ngp-ответы-3.3.md:58.
			if object.GroupGUID == "" {
				e := validation(field, map[string]any{"uid": uid, "reason": "notFolder"})
				return targetSpec{}, &e
			}
			out.folders = append(out.folders, object)
			out.groups = unique(append(out.groups, object.GroupGUID))
		case "domain":
			// Пустые groups/objects GroupCondition означают домен: docs/dev-notes/ngp-ответы-3.3.md:60.
			out.domainUID = object.DomainUID
			if out.domainUID == "" {
				out.domainUID = uid
			}
		default:
			e := notSupported(field, "target.notDeclared", map[string]any{"area": area})
			return targetSpec{}, &e
		}
	}
	return out, nil
}

func (t targetSpec) cameras() []Object {
	out := make([]Object, 0, len(t.objects))
	for _, object := range t.objects {
		if object.Kind == "camera" {
			out = append(out, object)
		}
	}
	return out
}

func (t targetSpec) single() (Object, bool) {
	if len(t.objects) == 1 && len(t.groups) == 0 && t.domainUID == "" && !t.fromEvent {
		return t.objects[0], true
	}
	return Object{}, false
}

func (t targetSpec) accessPoints() []string {
	var out []string
	for _, object := range t.objects {
		out = append(out, object.AccessPoint)
	}
	return unique(out)
}

package rules

import (
	"fmt"

	"configurator-backend/internal/index"
	"configurator-backend/internal/rulecomp"
)

func presetIssue(content rulecomp.Content, idx *index.Index) string {
	var reason string
	walkSteps(content["steps"], func(step map[string]any) bool {
		if step["action"] != "preset" {
			return true
		}
		params, _ := step["params"].(map[string]any)
		preset, ok := wholeNumber(params["preset"])
		if !ok {
			return true
		}
		for _, uid := range targetUIDs(step["target"]) {
			entry, err := idx.Get(uid)
			if err != nil || entry.Kind != "camera" || entry.Properties == nil {
				continue
			}
			max, ok := wholeNumber(entry.Properties["presetMax"])
			if ok && preset > max {
				reason = fmt.Sprintf("у камеры %s нет пресета %d", entry.Name, preset)
				return false
			}
		}
		return true
	})
	return reason
}

func offlineReason(content rulecomp.Content, idx *index.Index) string {
	reason := ""
	walkAny(map[string]any(content), func(value map[string]any) bool {
		for _, uid := range targetUIDs(value) {
			entry, err := idx.Get(uid)
			if err != nil || entry.Kind != "camera" || entry.Status.Link == "online" {
				continue
			}
			reason = "нет подтверждения возможностей камеры " + entry.Name
			return false
		}
		return true
	})
	return reason
}

func targetUIDs(raw any) []string {
	target, _ := raw.(map[string]any)
	include, _ := target["include"].([]any)
	out := []string{}
	for _, row := range include {
		item, _ := row.(map[string]any)
		if area, _ := item["area"].(string); area != "" {
			continue
		}
		if uid, _ := item["uid"].(string); uid != "" {
			out = append(out, uid)
		}
	}
	return out
}

func walkAny(value any, visit func(map[string]any) bool) bool {
	switch v := value.(type) {
	case map[string]any:
		if !visit(v) {
			return false
		}
		for _, item := range v {
			if !walkAny(item, visit) {
				return false
			}
		}
	case []any:
		for _, item := range v {
			if !walkAny(item, visit) {
				return false
			}
		}
	}
	return true
}

func walkSteps(raw any, visit func(map[string]any) bool) bool {
	rows, _ := raw.([]any)
	for _, row := range rows {
		step, _ := row.(map[string]any)
		if !visit(step) {
			return false
		}
		for _, branch := range []string{"yes", "no"} {
			if !walkSteps(step[branch], visit) {
				return false
			}
		}
	}
	return true
}

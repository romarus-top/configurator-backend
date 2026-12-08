package rulecomp

import (
	"crypto/sha256"
	"encoding/hex"

	"configurator-backend/gen/ngp/axxonsoft/bl/logic"
	"google.golang.org/protobuf/proto"
)

// Hash — первые 16 hex SHA-256 детерминированного protobuf выбранных полей (ADR-031).
func Hash(macro *logic.MacroConfig) string {
	var selected logic.MacroConfig
	if macro != nil {
		selected.Name = macro.Name
		selected.Mode = macro.Mode
		selected.Conditions = macro.Conditions
		selected.Rules = macro.Rules
		selected.CameraBindings = macro.CameraBindings
	}
	data, err := (proto.MarshalOptions{Deterministic: true}).Marshal(&selected)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

// Diff возвращает копию нового макроса и надгробия отсутствующих верхних ключей прежнего.
func Diff(oldMacro, newMacro *logic.MacroConfig) *logic.MacroConfig {
	var out *logic.MacroConfig
	if newMacro == nil {
		out = &logic.MacroConfig{}
	} else {
		out = proto.Clone(newMacro).(*logic.MacroConfig)
	}
	if out.Conditions == nil {
		out.Conditions = map[int32]*logic.MacroCondition{}
	}
	if out.Rules == nil {
		out.Rules = map[int32]*logic.MacroRule{}
	}
	if oldMacro != nil {
		// ChangeMacros сливает только верхние map; вложенные заменяются со своим ключом:
		// docs/dev-notes/стенд-3.3-пробы.md:38,51.
		for key := range oldMacro.Conditions {
			if _, ok := out.Conditions[key]; !ok {
				out.Conditions[key] = &logic.MacroCondition{}
			}
		}
		for key := range oldMacro.Rules {
			if _, ok := out.Rules[key]; !ok {
				out.Rules[key] = &logic.MacroRule{}
			}
		}
	}
	return out
}

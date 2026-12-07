package access

import (
	"slices"

	"configurator-backend/internal/ngp"
)

func buildGlobalPlan(model *securityModel, before, next *applyDraft, plan *applyPlan) error {
	for id := range next.changedRoles {
		newRole, exists := next.roles[id]
		if !exists {
			continue
		}
		nativeID := model.nativeRoleID(id)
		oldRole, existed := roleAt(model, nativeID)
		after, err := contractRoleNative(model, oldRole, newRole)
		if err != nil {
			return err
		}
		if !existed {
			plan.globalUp[nativeID] = after.Global
			continue
		}
		previous, err := contractRoleNative(model, oldRole, before.roles[id])
		if err != nil {
			return err
		}
		down, up := splitGlobal(previous.Global, after.Global)
		if globalChanged(down) {
			plan.globalDown[nativeID] = down
		}
		if globalChanged(up) {
			plan.globalUp[nativeID] = up
		}
	}
	return nil
}

func splitGlobal(before, after ngp.GlobalPermissions) (down, up ngp.GlobalPermissions) {
	if before.UnrestrictedAccess != after.UnrestrictedAccess {
		target := &up
		if after.UnrestrictedAccess < before.UnrestrictedAccess {
			target = &down
		}
		target.UnrestrictedAccess = after.UnrestrictedAccess
	}
	beforeFeatures := featureAccessSet(before.FeatureAccess)
	afterFeatures := featureAccessSet(after.FeatureAccess)
	removed, added := false, false
	interim := []ngp.FeatureAccess{}
	for _, feature := range before.FeatureAccess {
		if !afterFeatures[feature] {
			removed = true
		} else {
			interim = append(interim, feature)
		}
	}
	for _, feature := range after.FeatureAccess {
		if !beforeFeatures[feature] {
			added = true
		}
	}
	if removed {
		down.FeatureAccess = writeFeatureAccess(interim)
	}
	if added {
		up.FeatureAccess = writeFeatureAccess(after.FeatureAccess)
	}
	compareGlobalScalar(before.MapsAccess, after.MapsAccess, &down, &up, func(target *ngp.GlobalPermissions, value ngp.MapAccess) { target.MapsAccess = value })
	compareGlobalScalar(before.AlertAccess, after.AlertAccess, &down, &up, func(target *ngp.GlobalPermissions, value ngp.AlertAccess) { target.AlertAccess = value })
	compareGlobalScalar(before.BookmarkAccess, after.BookmarkAccess, &down, &up, func(target *ngp.GlobalPermissions, value ngp.BookmarkAccess) { target.BookmarkAccess = value })
	compareGlobalScalar(before.UserRightsSetupAccess, after.UserRightsSetupAccess, &down, &up, func(target *ngp.GlobalPermissions, value ngp.UserRightsSetupAccess) {
		target.UserRightsSetupAccess = value
	})
	compareGlobalScalar(before.DefaultCameraAccess, after.DefaultCameraAccess, &down, &up, func(target *ngp.GlobalPermissions, value ngp.CameraAccess) { target.DefaultCameraAccess = value })
	compareGlobalScalar(before.DefaultMicrophoneAccess, after.DefaultMicrophoneAccess, &down, &up, func(target *ngp.GlobalPermissions, value ngp.MicrophoneAccess) {
		target.DefaultMicrophoneAccess = value
	})
	compareGlobalScalar(before.DefaultArchiveAccess, after.DefaultArchiveAccess, &down, &up, func(target *ngp.GlobalPermissions, value ngp.ArchiveAccess) { target.DefaultArchiveAccess = value })
	compareGlobalScalar(before.DefaultAcfaAccess, after.DefaultAcfaAccess, &down, &up, func(target *ngp.GlobalPermissions, value ngp.AcfaAccess) { target.DefaultAcfaAccess = value })
	compareGlobalScalar(before.DefaultVideowallAccess, after.DefaultVideowallAccess, &down, &up, func(target *ngp.GlobalPermissions, value ngp.VideowallAccess) { target.DefaultVideowallAccess = value })
	compareGlobalScalar(before.DefaultPluginAccess, after.DefaultPluginAccess, &down, &up, func(target *ngp.GlobalPermissions, value ngp.PluginAccess) { target.DefaultPluginAccess = value })
	compareGlobalScalar(before.DefaultMacrosAccess, after.DefaultMacrosAccess, &down, &up, func(target *ngp.GlobalPermissions, value ngp.MacrosAccess) { target.DefaultMacrosAccess = value })
	beforeDepth, afterDepth := depthHours(before.ArchiveDepthHours), depthHours(after.ArchiveDepthHours)
	if beforeDepth != afterDepth {
		more := afterDepth == 0 || (beforeDepth != 0 && afterDepth < beforeDepth)
		target := &down
		if more {
			target = &up
		}
		value := afterDepth
		target.ArchiveDepthHours = &value
	}
	return down, up
}

func compareGlobalScalar[T ~int32](before, after T, down, up *ngp.GlobalPermissions, set func(*ngp.GlobalPermissions, T)) {
	if before == after {
		return
	}
	target := up
	if after < before {
		target = down
	}
	set(target, after)
}

func featureAccessSet(features []ngp.FeatureAccess) map[ngp.FeatureAccess]bool {
	out := map[ngp.FeatureAccess]bool{}
	for _, feature := range features {
		out[feature] = true
	}
	return out
}

func writeFeatureAccess(features []ngp.FeatureAccess) []ngp.FeatureAccess {
	if len(features) == 0 {
		return []ngp.FeatureAccess{ngp.FeatureForbidAll}
	}
	out := append([]ngp.FeatureAccess(nil), features...)
	slices.Sort(out)
	return out
}

func depthHours(value *uint64) uint64 {
	if value == nil {
		return 0
	}
	return *value
}

func globalChanged(value ngp.GlobalPermissions) bool {
	return value.UnrestrictedAccess != 0 || value.MapsAccess != 0 || len(value.FeatureAccess) != 0 ||
		value.AlertAccess != 0 || value.BookmarkAccess != 0 || value.UserRightsSetupAccess != 0 ||
		value.DefaultCameraAccess != 0 || value.DefaultMicrophoneAccess != 0 || value.DefaultArchiveAccess != 0 ||
		value.DefaultAcfaAccess != 0 || value.DefaultVideowallAccess != 0 || value.DefaultPluginAccess != 0 ||
		value.DefaultMacrosAccess != 0 || value.ArchiveDepthHours != nil || value.Restrictions != nil
}

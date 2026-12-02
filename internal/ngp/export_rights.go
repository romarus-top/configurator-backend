package ngp

import (
	"context"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"google.golang.org/protobuf/types/known/emptypb"
)

// ExportRights — сводка активных ролей для getExportGrant.
type ExportRights struct {
	Allowed          bool
	PasswordRequired bool
	PrivacyForced    bool
	Watermark        bool
	DepthHours       int
}

// ExportRights читает GlobalPermissions текущей сессии. supervisorRequired намеренно не вычисляется:
// надзор не входит в срез (В-96).
func (c *Conn) ExportRights(ctx context.Context) (ExportRights, error) {
	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	resp, err := c.sec.ListUserGlobalPermissions(callCtx, &emptypb.Empty{})
	if err != nil {
		return ExportRights{}, err
	}
	var rights ExportRights
	allowUnprotected, allowPrivacy := false, false
	depth := -1
	for _, permissions := range resp.GetPermissions() {
		unrestricted := permissions.GetUnrestrictedAccess() == securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_YES
		if unrestricted {
			rights.Allowed, allowUnprotected, allowPrivacy, depth = true, true, true, 0
		}
		for _, feature := range permissions.GetFeatureAccess() {
			switch feature {
			case securitypb.EFeatureAccess_FEATURE_ACCESS_EXPORT:
				rights.Allowed = true
			case securitypb.EFeatureAccess_FEATURE_ACCESS_ALLOW_UNPROTECTED_EXPORT:
				allowUnprotected = true
			case securitypb.EFeatureAccess_FEATURE_ACCESS_ALLOW_SHOW_PRIVACY_VIDEO_IN_ARCHIVE:
				allowPrivacy = true
			}
		}
		if permissions.GetRestrictions().GetForceUsernameWatermarking().GetValue() {
			rights.Watermark = true
		}
		if depth != 0 {
			restrictions := permissions.GetArchiveViewRestrictions()
			switch {
			case restrictions == nil || restrictions.GetDepthHours() == nil || restrictions.GetDepthHours().GetValue() == 0:
				depth = 0
			case int(restrictions.GetDepthHours().GetValue()) > depth:
				depth = int(restrictions.GetDepthHours().GetValue())
			}
		}
	}
	if depth < 0 {
		depth = 0
	}
	rights.PasswordRequired = !allowUnprotected
	rights.PrivacyForced = !allowPrivacy
	rights.DepthHours = depth
	return rights, nil
}

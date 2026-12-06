package fakengp_test

import (
	"testing"

	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"configurator-backend/tests/fakengp"
)

func TestRenewLockedUserRefused(t *testing.T) {
	e, _, client, adminToken := securityEnv(t, fakengp.Options{})
	const userID = "ffffffff-ffff-4fff-8fff-fffffffffff3"
	addSecurityUser(t, client, adminToken, userID, "renew.locked", "Renew-pass-1")
	_, err := client.ChangeConfig(withToken(adminToken), &securitypb.ChangeConfigRequest{
		ModifiedPwdPolicy: &securitypb.PasswordPoliciesModification{
			Method: securitypb.EModificationMethod_MM_OVERWRITE_DATA,
			Data:   []*securitypb.PasswordPolicy{{ComplexityRequirements: securitypb.PasswordPolicy_NONE, MaximumFailedLogonAttempts: 1, AccountLockoutDurationMinutes: 2}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	login := loginSecurityUser(t, e, "renew.locked", "Renew-pass-1")
	loginSecurityUser(t, e, "renew.locked", "wrong")
	renew, err := e.auth.RenewSession2(withToken(login.GetTokenValue()), &authpb.RenewSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if renew.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_USER_LOCKED {
		t.Fatalf("продление временно заблокированного пользователя = %v", renew.GetErrorCode())
	}
}

package fakengp_test

import (
	"net/http"
	"testing"
	"time"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"configurator-backend/tests/fakengp"
)

func TestControlSecurityHoldAfterSnapshotWithoutPassword(t *testing.T) {
	_, server, client, token := securityEnv(t, fakengp.Options{})
	rec := postControlPath(t, server.ControlHandler(), "/control/security", `{"holdBetweenCommits":true}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("holdBetweenCommits: %d %s", rec.Code, rec.Body)
	}
	released := false
	defer func() {
		if !released {
			postControlPath(t, server.ControlHandler(), "/control/security", `{"holdBetweenCommits":false}`)
		}
	}()
	result := make(chan error, 1)
	go func() {
		_, err := client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{
			AddedRoles: []*securitypb.Role{{Index: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa8", Name: "snapshot-only"}},
		})
		result <- err
	}()
	select {
	case err := <-result:
		t.Fatalf("снимок без пароля не удержан: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	rec = postControlPath(t, server.ControlHandler(), "/control/security", `{"holdBetweenCommits":false}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("снятие удержания: %d %s", rec.Code, rec.Body)
	}
	released = true
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

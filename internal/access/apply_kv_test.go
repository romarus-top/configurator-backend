package access_test

import (
	"context"
	"testing"

	"configurator-backend/internal/access"
)

func TestApplyDoesNotRewriteUnchangedPasswordsOrSpread(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	change := changedRole(t, roleID, func(doc map[string]any) { doc["comment"] = "только комментарий" })
	if _, err := s.Apply(context.Background(), applySession(), applyBody(version, change), idx); err != nil {
		t.Fatal(err)
	}
	if len(f.kvSets) == 0 {
		t.Fatal("нет итогового Commit")
	}
	last := f.kvSets[len(f.kvSets)-1]
	if len(last) != 1 || last[0].Key != access.VersionKey {
		t.Fatalf("неизменённые ключи перезаписаны: %+v", last)
	}
}

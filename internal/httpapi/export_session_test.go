package httpapi

import (
	"context"
	"testing"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

func TestExportSessionDoKV(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	err := ExportSessionDo(e.sessions)(e.ctx, "root", func(ctx context.Context, session ngp.Session) error {
		t.Logf("login=%q tokenEmpty=%v expires=%v", session.Login, session.Token == "", session.ExpiresAt)
		_, err := e.conn.KVCommit(ctx, []ngp.KVRecord{{Key: "debug/export-session", Value: []byte(`{}`)}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

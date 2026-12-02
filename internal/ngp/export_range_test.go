package ngp_test

import (
	"io"
	"testing"

	"configurator-backend/tests/fakengp"
)

func TestExportDownloadRange(t *testing.T) {
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{})
	postAdapterControl(t, server, "/control/export-delay", `{"ms":0}`)
	id, err := conn.ExportStart(ctx, adapterExportOptions())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExportState(ctx, id); err != nil {
		t.Fatal(err)
	}
	const offset = 32*1024 + 13
	reader, err := conn.ExportDownloadRange(ctx, id, "file.mp4", offset)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 256*1024+17-offset {
		t.Fatalf("len = %d", len(data))
	}
	for i, value := range data {
		if value != 'a' {
			t.Fatalf("data[%d] = %x", i, value)
		}
	}
}

func TestExportRightsAdapter(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	rights, err := conn.ExportRights(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !rights.Allowed || rights.PasswordRequired || rights.PrivacyForced || rights.Watermark || rights.DepthHours != 0 {
		t.Fatalf("rights = %+v", rights)
	}
}

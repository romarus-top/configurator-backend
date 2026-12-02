package archfetch_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"configurator-backend/internal/archfetch"
	"configurator-backend/internal/extid"
	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

const (
	edgeNodeUID    = "20000001-0000-4000-8000-000000000000"
	edgeStorageUID = "50000001-0000-4000-8000-000000000000"
	edgePassword   = "edge-test-password"
)

func newEmbeddedReplication(t *testing.T) (*ngp.Conn, *fakengp.Server, context.Context, string, ngp.Replication) {
	t.Helper()
	store, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := fakengp.New(fakengp.Options{Password: edgePassword})
	if err := server.Load(store); err != nil {
		t.Fatal(err)
	}
	dial, stop := fakengp.ServeBufconn(server)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, address string) (net.Conn, error) { return dial(ctx, address) }))
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(); stop() })
	session, err := conn.Authenticate(t.Context(), "root", edgePassword)
	if err != nil {
		t.Fatal(err)
	}
	ctx := ngp.WithToken(t.Context(), session.Token)
	device, _, err := conn.AddDevice(ctx, edgeNodeUID, map[string]any{
		"vendor": "Virtual", "model": "TestDevice", "display_id": "9401", "display_name": "Edge",
	})
	if err != nil {
		t.Fatal(err)
	}
	camera := device + "/SourceEndpoint.video:0:0"
	changed, err := conn.ChangeConfig(ctx, nil, []ngp.UnitChange{{
		UID: device + "/EmbeddedStorage.0", Type: "EmbeddedStorage", Props: map[string]any{"enabled": true},
	}}, nil)
	if err != nil || len(changed.Failed) != 0 {
		t.Fatalf("enable embedded: %+v %v", changed, err)
	}
	context, err := conn.ChangeArchiveContexts(ctx, ngp.ArchiveContextPlan{Added: []ngp.UnitAdd{{
		ParentUID: edgeStorageUID, ParentType: "MultimediaStorage", Type: "ArchiveContext",
		Props: map[string]any{"camera_ref": camera, "constant_recording": true},
	}}})
	if err != nil || len(context.Failed) != 0 {
		t.Fatalf("primary context: %+v %v", context, err)
	}
	replicated, err := conn.ChangeReplications(ctx, ngp.ReplicationPlan{Added: []ngp.UnitAdd{{
		ParentUID: edgeStorageUID, ParentType: "MultimediaStorage", Type: "Replication",
		Props: map[string]any{
			"camera_ref": camera, "replication_archive": device + "/MultimediaStorage.0", "constant_replication": false,
		},
	}}})
	if err != nil || len(replicated.Failed) != 0 {
		t.Fatalf("replication: %+v %v", replicated, err)
	}
	replications, err := conn.Replications(ctx, camera)
	if err != nil || len(replications) != 1 {
		t.Fatalf("Replications: %+v %v", replications, err)
	}
	return conn, server, ctx, camera, replications[0]
}

func setEdgeHistory(t *testing.T, server *fakengp.Server, source string, intervals [][2]time.Time) {
	t.Helper()
	body := `{"source":` + quoteEdge(source) + `,"intervals":[`
	for i, interval := range intervals {
		if i > 0 {
			body += `,`
		}
		body += `[` + edgeMilliseconds(interval[0]) + `,` + edgeMilliseconds(interval[1]) + `]`
	}
	body += `]}`
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/control/history", strings.NewReader(body))
	server.ControlHandler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("history: %d %s", recorder.Code, recorder.Body)
	}
}

func TestEdgeFetchReadsEmbeddedHistory(t *testing.T) {
	conn, server, ctx, camera, replication := newEmbeddedReplication(t)
	if replication.OriginStorageSource == "" {
		t.Fatal("у Replication нет OriginStorageSource")
	}
	contexts, err := conn.ArchiveContexts(ctx, camera)
	if err != nil || len(contexts) != 1 || len(contexts[0].Sources) != 1 {
		t.Fatalf("contexts = %+v err = %v", contexts, err)
	}
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	setEdgeHistory(t, server, replication.OriginStorageSource, [][2]time.Time{
		{day.Add(time.Hour), day.Add(2 * time.Hour)},
		{day.Add(3 * time.Hour), day.Add(4 * time.Hour)},
	})
	setEdgeHistory(t, server, contexts[0].Sources[0].AccessPoint, nil)
	service := archfetch.New(conn, nil)
	result, err := service.Fetch(ctx, ngp.Session{UserID: "user-1"}, archfetch.Camera{
		AccessPoint: camera, ArchiveID: extid.FromNGP(edgeStorageUID), Location: time.UTC,
	}, day, day.AddDate(0, 0, 1), true)
	if err != nil {
		t.Fatal(err)
	}
	if result.Accepted != 0 || len(result.Refused) != 0 || result.EdgeOrdered == nil || *result.EdgeOrdered != 2 {
		t.Fatalf("result = %+v", result)
	}
}

func edgeMilliseconds(value time.Time) string {
	return strconv.FormatInt(value.UnixMilli()+2208988800000, 10)
}

func quoteEdge(value string) string {
	return `"` + value + `"`
}

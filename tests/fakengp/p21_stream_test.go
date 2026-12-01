package fakengp_test

import (
	"io"
	"testing"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	mmexport "configurator-backend/gen/ngp/axxonsoft/bl/mmexport"
)

func TestExportListEmptyBroadcast(t *testing.T) {
	e := newEnv(t)
	stream, err := mmexport.NewExportServiceClient(e.conn).ListSessions(withToken(e.login(t).GetTokenValue()), &mmexport.ListSessionsRequest{PageSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	page, err := stream.Recv()
	if err != io.EOF {
		t.Fatalf("пустой доменный список: page=%v err=%v, want EOF", page, err)
	}
}

func TestReadTextEventsEmptyStream(t *testing.T) {
	e := newEnv(t)
	stream, err := eventspb.NewEventHistoryServiceClient(e.conn).ReadTextEvents(withToken(e.login(t).GetTokenValue()), &eventspb.ReadTextEventsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	page, err := stream.Recv()
	if err != io.EOF {
		t.Fatalf("пустой журнал: page=%v err=%v, want EOF", page, err)
	}
}

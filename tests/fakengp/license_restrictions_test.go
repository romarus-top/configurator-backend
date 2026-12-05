package fakengp_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	licensepb "configurator-backend/gen/ngp/axxonsoft/bl/license"
	"configurator-backend/tests/fakengp"
)

func licenseEnv(t *testing.T, patch []byte) (*env, licensepb.LicenseServiceClient, string) {
	t.Helper()
	e, server := newEnvWithOptions(t, fakengp.Options{Users: []fakengp.User{testUser}, Password: testPassword})
	if err := server.Load(loadOneDomain(t, patch)); err != nil {
		t.Fatal(err)
	}
	return e, licensepb.NewLicenseServiceClient(e.conn), e.login(t).GetTokenValue()
}

func nodeRestrictions(t *testing.T, client licensepb.LicenseServiceClient, token string, nodes ...string) []*licensepb.GetNodeRestrictionsResponse {
	t.Helper()
	req := &licensepb.GetNodeRestrictionsRequest{}
	for _, node := range nodes {
		req.Nodes = append(req.Nodes, &licensepb.Node{Name: node})
	}
	stream, err := client.GetNodeRestrictions(withToken(token), req)
	if err != nil {
		t.Fatal(err)
	}
	var result []*licensepb.GetNodeRestrictionsResponse
	for {
		packet, err := stream.Recv()
		if err == io.EOF {
			return result
		}
		if err != nil {
			t.Fatal(err)
		}
		result = append(result, packet)
	}
}

func TestNodeRestrictionsRPCFailure(t *testing.T) {
	e, server := newEnvWithOptions(t, fakengp.Options{Users: []fakengp.User{testUser}, Password: testPassword})
	if err := server.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	client := licensepb.NewLicenseServiceClient(e.conn)
	token := e.login(t).GetTokenValue()
	postAdapterLikeControl(t, server, "/control/node-offline", `{"node":"`+discoveryNode1+`","offline":true}`)
	packets := nodeRestrictions(t, client, token, discoveryNode1, "no-such-node")
	if len(packets) != 2 {
		t.Fatalf("порций = %d", len(packets))
	}
	for _, packet := range packets {
		if status.Code(status.ErrorProto(packet.GetRpcFailure())) != codes.Unavailable || packet.GetRpcFailure().GetMessage() != "Node hasn't been started or crashed" {
			t.Fatalf("rpc_failure = %v", packet)
		}
	}
}

func TestNodeRestrictionsEmptyNodesCurrentOnly(t *testing.T) {
	_, client, token := licenseEnv(t, nil)
	packets := nodeRestrictions(t, client, token)
	if len(packets) != 1 || packets[0].GetNodeRef().GetName() != discoveryNode1 {
		t.Fatalf("пустой nodes = %v, ожидали только %s", packets, discoveryNode1)
	}
}

func TestGlobalRestrictionsFromFixture(t *testing.T) {
	_, client, token := licenseEnv(t, []byte(`{"licenses":[{"kind":"cameras","used":2,"total":7},{"kind":"acfa","used":3,"total":10}]}`))
	global, err := client.GetGlobalRestrictions(withToken(token), &licensepb.GetGlobalRestrictionsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	constraints := global.GetConstraints().GetConstraints()
	if len(constraints) != 2 || constraints[0].GetFeature() != "DeviceIpint" || constraints[0].GetCount() != 7 ||
		constraints[1].GetFeature() != "acfa" || constraints[1].GetCount() != 10 {
		t.Fatalf("global restrictions = %v", constraints)
	}
	packets := nodeRestrictions(t, client, token, discoveryNode1)
	leases := packets[0].GetRestrictions().GetAcquired().GetLeasesInfo()
	var cameraLeases []*licensepb.LeaseInfo
	for _, lease := range leases {
		if lease.GetFeature() == "DeviceIpint" {
			cameraLeases = append(cameraLeases, lease)
		}
	}
	if len(cameraLeases) != 2 || cameraLeases[0].GetCount() != 1 || cameraLeases[1].GetCount() != 1 {
		t.Fatalf("acquired = %v, ожидали две отдельные лицензии DeviceIpint", leases)
	}
	if packets[0].GetRestrictions().GetTotal() == nil || len(packets[0].GetRestrictions().GetTotal().GetConstraints()) != 0 {
		t.Fatalf("узловой total = %v, ожидали пустой объект", packets[0].GetRestrictions().GetTotal())
	}
}

func TestLicenseKeyInfoShape(t *testing.T) {
	_, client, token := licenseEnv(t, nil)
	info, err := client.LicenseKeyInfo(withToken(token), &licensepb.LicenseKeyInfoRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if info.GetType() != 13 || info.GetLsStatus() != licensepb.LicenseServiceStatus_LS_OK || info.GetOemName() != "Интеллект X QA" ||
		info.GetSerialNumber() == "" || info.GetValidPeriod().GetSinceTime().GetSeconds() != 1779062400 || info.GetValidPeriod().GetTillTime().GetSeconds() != 4934736000 {
		t.Fatalf("LicenseKeyInfo = %v", info)
	}
	domain, err := client.GetDomainLicenseKeyInfo(withToken(token), &licensepb.GetDomainLicenseKeyInfoRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(domain.GetResponses()) != 12 {
		t.Fatalf("ответов домена = %d", len(domain.GetResponses()))
	}
}

func TestLicenseEvent48(t *testing.T) {
	n := newNotifierEnv(t, 16)
	if err := n.server.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	filters := &eventspb.EventFilters{Include: []*eventspb.EventFilter{{EventType: eventspb.EEventType_ET_LicenseServiceEvent}}}
	stream, _ := n.pull(t, "license-48", filters)
	n.awaitActive(t, "license-48", filters)
	rec := httptest.NewRecorder()
	n.server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/license", httpBody(`{"global":[{"feature":"DeviceIpint","count":9}],"nodes":{"`+discoveryNode1+`":{"acquired":[{"feature":"DeviceIpint","count":1}]}}}`)))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("POST /control/license: %d %s", rec.Code, rec.Body)
	}
	deadline := time.After(2 * time.Second)
	for {
		packet, err := recvPacket(t, stream)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range packet.GetItems() {
			if event.GetEventType() != eventspb.EEventType_ET_LicenseServiceEvent {
				continue
			}
			var body eventspb.LicenseServiceEvent
			if err := event.GetBody().UnmarshalTo(&body); err != nil {
				t.Fatal(err)
			}
			if body.GetRestrictionsUpdated() == nil || body.GetLocalHost().GetName() == "" {
				t.Fatalf("событие 48 = %v", &body)
			}
			return
		}
		select {
		case <-deadline:
			t.Fatal("событие LicenseServiceEvent не получено")
		default:
		}
	}
}

func TestLicenseNodeFailureCodes(t *testing.T) {
	_, client, token := licenseEnv(t, nil)
	packets := nodeRestrictions(t, client, token, "no-such-node")
	if len(packets) != 1 || status.Code(status.ErrorProto(packets[0].GetRpcFailure())) != codes.Unavailable || packets[0].GetRpcFailure().GetMessage() != "Node hasn't been started or crashed" {
		t.Fatalf("rpc_failure = %v", packets)
	}
}

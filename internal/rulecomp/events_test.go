package rulecomp_test

import (
	"fmt"
	"testing"

	"configurator-backend/internal/rulecomp"

	"configurator-backend/gen/ngp/axxonsoft/bl/events"
	"configurator-backend/gen/ngp/axxonsoft/bl/logic"
)

type eventExpectation struct {
	kind   string
	event  string
	branch string
	code   string
	state  string
}

func TestEventCatalogCompiles(t *testing.T) {
	tests := []eventExpectation{
		{kind: "camera", event: "motion", branch: "detector", code: "MotionDetected", state: "BEGAN"},
		{kind: "camera", event: "linecross", branch: "detector", code: "oneLine", state: "BEGAN"},
		{kind: "camera", event: "abandoned", branch: "detector", code: "lostObject", state: "HAPPENED"},
		{kind: "camera", event: "disappeared", branch: "detector", code: "lostObject", state: "HAPPENED"},
		{kind: "camera", event: "crowd", branch: "detector", code: "lotsObjects", state: "BEGAN"},
		{kind: "camera", event: "tamper", branch: "detector", code: "TamperingDetected", state: "HAPPENED"},
		{kind: "camera", event: "device.lost", branch: "device", state: "IPDS_SIGNAL_LOST"},
		{kind: "camera", event: "device.restored", branch: "device", state: "IPDS_SIGNAL_RESTORED"},
		{kind: "camera", event: "alarm.raised", branch: "alert", state: "AC_ALERT_RAISED"},
		{kind: "camera", event: "alarm.closed", branch: "alert", state: "AC_ALERT_CLOSED"},
		{kind: "camera", event: "rec.started", branch: "archive_write", state: "ON"},
		{kind: "camera", event: "rec.stopped", branch: "archive_write", state: "OFF"},
		{kind: "camera", event: "arm.on", branch: "arm", state: "CS_Arm"},
		{kind: "camera", event: "arm.off", branch: "arm", state: "CS_Disarm"},
		{kind: "camera", event: "ptz.moved", branch: "ptz", state: "PER_ENTERED_PRESET"},
		{kind: "camera", event: "face.detected", branch: "detector", code: "faceAppeared", state: "SPECIFIED"},
		{kind: "camera", event: "plate.recognized", branch: "detector", code: "plateRecognized", state: "HAPPENED"},
		{kind: "server", event: "server.down", branch: "server_state", state: "SS_OFFLINE"},
		{kind: "server", event: "server.up", branch: "server_state", state: "SS_ONLINE"},
		{kind: "server", event: "license.lost", branch: "license", state: "LS_Unavailable"},
		{kind: "server", event: "license.ok", branch: "license", state: "LS_OK"},
		{kind: "sensor", event: "io.input", branch: "detector", code: "Ray", state: "BEGAN"},
		{kind: "relay", event: "output.on", branch: "relay", state: "ON"},
		{kind: "det", event: "det.triggered", branch: "detector", code: "ExternalEvent", state: "BEGAN"},
	}
	for _, test := range tests {
		t.Run(test.kind+":"+test.event, func(t *testing.T) {
			idx := newFakeIndex()
			id := cameraID
			if test.kind != "camera" {
				switch test.kind {
				case "server":
					id = serverID
				case "sensor":
					id = "sensor"
				case "relay":
					id = "relay"
				case "det":
					id = "detector"
				}
			}
			tr := trigger(test.event, target(id))
			tr["kinds"] = []any{test.kind}
			if test.event == "det.triggered" {
				tr["match"] = map[string]any{"event": "ExternalEvent"}
			}
			if test.event == "io.input" {
				tr["match"] = map[string]any{"value": "active"}
			}
			lostType := "given"
			if test.event == "disappeared" {
				lostType = "taken"
			}
			idx.detectors[cameraID] = []rulecomp.Detector{{UID: "detector", AccessPoint: "det/camera", Type: "LostObject", LostObjectType: lostType}}
			c := content()
			c["start"] = "event"
			c["runMode"] = "always"
			c["triggers"] = []any{tr}
			m := compile(t, c, idx)
			if len(m.Conditions) == 0 {
				t.Fatal("нет условий")
			}
			condition := m.Conditions[0]
			if test.event == "face.detected" && len(m.Conditions) != 2 {
				t.Fatalf("face OR = %d", len(m.Conditions))
			}
			assertEventCondition(t, condition, test)
			if test.kind == "camera" {
				switch test.branch {
				case "detector":
					if condition.GetDetector().GetSourceAp() != "det/camera" {
						t.Errorf("AP = %q", condition.GetDetector().GetSourceAp())
					}
				case "device":
					if condition.GetDevice().GetDevice() != "device/"+cameraID {
						t.Errorf("AP = %q", condition.GetDevice().GetDevice())
					}
				}
			}
			if test.kind == "server" && test.branch == "server_state" {
				if condition.GetServerState().GetObserver() != "Node2" || condition.GetServerState().GetSubject() != "Node1" {
					t.Errorf("observer/subject = %+v", condition.GetServerState())
				}
			}
		})
	}
}

func assertEventCondition(t *testing.T, c *logic.MacroCondition, want eventExpectation) {
	t.Helper()
	var branch, code, state string
	switch want.branch {
	case "detector":
		v := c.GetDetector()
		if v != nil {
			branch, code, state = "detector", v.EventType, v.State.String()
		}
	case "device":
		v := c.GetDevice()
		if v != nil {
			branch, state = "device", v.State.String()
		}
	case "alert":
		v := c.GetAlert()
		if v != nil {
			branch, state = "alert", v.AlertCase.String()
		}
	case "archive_write":
		v := c.GetArchiveWrite()
		if v != nil {
			branch, state = "archive_write", v.State.String()
		}
	case "arm":
		v := c.GetArm()
		if v != nil {
			branch, state = "arm", v.State.String()
		}
	case "ptz":
		v := c.GetPtz()
		if v != nil {
			branch, state = "ptz", v.Reason.String()
		}
	case "server_state":
		v := c.GetServerState()
		if v != nil {
			branch, state = "server_state", v.State.String()
		}
	case "license":
		v := c.GetLicense()
		if v != nil {
			branch, state = "license", v.Status.String()
		}
	case "relay":
		v := c.GetRelay()
		if v != nil {
			branch, state = "relay", v.State.String()
		}
	}
	if branch != want.branch || code != want.code || state != want.state {
		t.Fatalf("условие = %s/%s/%s, нужно %s/%s/%s: %+v", branch, code, state, want.branch, want.code, want.state, c)
	}
}

func TestEventSpecialForms(t *testing.T) {
	idx := newFakeIndex()
	idx.detectors[cameraID] = []rulecomp.Detector{{UID: "detector", AccessPoint: "det/camera"}}
	c := eventContent("device.lost", target(cameraID))
	c["triggers"].([]any)[0].(map[string]any)["match"] = map[string]any{"thresholdSec": 15}
	m := compile(t, c, idx)
	if m.Conditions[0].GetDevice().GetThreshold() != 15 {
		t.Fatalf("threshold = %d", m.Conditions[0].GetDevice().GetThreshold())
	}
	c = eventContent("ptz.moved", target(cameraID))
	m = compile(t, c, idx)
	if m.Conditions[0].GetPtz().GetPreset() != -1 {
		t.Fatalf("preset = %d", m.Conditions[0].GetPtz().GetPreset())
	}
	c = eventContent("det.triggered", target("detector"))
	c["triggers"].([]any)[0].(map[string]any)["kinds"] = []any{"det"}
	m = compile(t, c, idx)
	if len(m.Conditions) != 3 {
		t.Fatalf("det.triggered OR = %d", len(m.Conditions))
	}
	for n, state := range []events.DetectorEvent_AlertState{events.DetectorEvent_BEGAN, events.DetectorEvent_HAPPENED, events.DetectorEvent_SPECIFIED} {
		if m.Conditions[int32(n)].GetDetector().GetState() != state {
			t.Errorf("state[%d] = %s", n, m.Conditions[int32(n)].GetDetector().GetState())
		}
	}
}

func TestMatchDetailsAndRange(t *testing.T) {
	idx := newFakeIndex()
	idx.detectors[cameraID] = []rulecomp.Detector{{UID: "detector", AccessPoint: "det/camera"}}
	c := eventContent("plate.recognized", target(cameraID))
	c["triggers"].([]any)[0].(map[string]any)["match"] = map[string]any{"plate": "A001AA", "confidence": map[string]any{"min": 80, "max": 95}}
	// matchRange срез не объявляет (Т7 плана пина 94a5291a): включённое правило с диапазоном — отказ,
	// выключенное хранится целиком, и диапазон уходит в фильтр NGP.
	requireIssue(t, rulecomp.Check(c, true, idx), "NOT_SUPPORTED", "triggers", "rule.featureNotDeclared")
	c["enabled"] = false
	m := compile(t, c, idx)
	details := m.Conditions[0].GetDetector().Details
	if len(details) != 2 || details[1].GetStringValue() != "A001AA" || details[0].GetRangeValue().GetLower() != 80 || details[0].GetRangeValue().GetUpper() != 95 {
		t.Fatalf("details = %+v", details)
	}
	c["triggers"].([]any)[0].(map[string]any)["match"] = map[string]any{"confidence": map[string]any{"min": 96, "max": 95}}
	requireIssue(t, rulecomp.Check(c, true, idx), "VALIDATION_FAILED", "match.confidence", "")
	c["triggers"].([]any)[0].(map[string]any)["match"] = map[string]any{"confidence": map[string]any{"min": 80.5, "max": 95.5}}
	m = compile(t, c, idx)
	bounds := m.Conditions[0].GetDetector().Details[0].GetRangeValue()
	if bounds.GetLower() != 80.5 || bounds.GetUpper() != 95.5 {
		t.Fatalf("дробный диапазон = %+v", bounds)
	}
}

func TestServerDomainEvents(t *testing.T) {
	for _, event := range []string{"server.down", "license.lost"} {
		c := eventContent(event, area("domain", domainID))
		c["triggers"].([]any)[0].(map[string]any)["kinds"] = []any{"server"}
		m := compile(t, c, newFakeIndex())
		if len(m.Conditions) != 2 {
			t.Fatalf("%s: условий = %d", event, len(m.Conditions))
		}
		for n, condition := range m.Conditions {
			if test := condition.GetServerState(); test != nil && test.Subject != fmt.Sprintf("Node%d", n+1) {
				t.Errorf("subject = %q", test.Subject)
			}
			if licenseCondition := condition.GetLicense(); licenseCondition != nil && licenseCondition.Node != fmt.Sprintf("Node%d", n+1) {
				t.Errorf("node = %q", licenseCondition.Node)
			}
		}
	}
}

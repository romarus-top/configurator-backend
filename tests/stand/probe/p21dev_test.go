package main

import (
	"reflect"
	"testing"
	"time"

	mmexportpb "configurator-backend/gen/ngp/axxonsoft/bl/mmexport"
)

func TestP21PhaseSet(t *testing.T) {
	all := map[string]bool{"ptz": true, "pos": true, "export": true, "exportnodes": true, "exportrights": true}
	if got := p21PhaseSet(""); !reflect.DeepEqual(got, all) {
		t.Fatalf("пустой список: %v, ждали %v", got, all)
	}
	want := map[string]bool{"ptz": true, "export": true}
	if got := p21PhaseSet(" ptz,export,,ptz "); !reflect.DeepEqual(got, want) {
		t.Fatalf("выбранные фазы: %v, ждали %v", got, want)
	}
}

func TestP21ExportTimestamp(t *testing.T) {
	at := time.Date(2026, 12, 1, 2, 3, 4, 5000000, time.FixedZone("ALMT", 5*60*60))
	if got, want := p21ExportTimestamp(at), "20261130T210304.005"; got != want {
		t.Fatalf("время %q, ждали %q", got, want)
	}
}

func TestP21ExportTerminal(t *testing.T) {
	for _, state := range []mmexportpb.EState{mmexportpb.EState_S_COMPLETED, mmexportpb.EState_S_REMOVED} {
		if !p21ExportTerminal(state) {
			t.Errorf("%s должно быть конечным", state)
		}
	}
	for _, state := range []mmexportpb.EState{mmexportpb.EState_S_NONE, mmexportpb.EState_S_RUNNING} {
		if p21ExportTerminal(state) {
			t.Errorf("%s не должно быть конечным", state)
		}
	}
}

package exports

import (
	"testing"
	"time"
)

func TestExportPollIntervalSkipsOtherOwners(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	other := fixture.service("other", nil)
	if _, err := other.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{}); err != nil {
		t.Fatal(err)
	}
	service := fixture.service("A", nil)
	if err := service.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := service.PollInterval(); got != 2*time.Second {
		t.Fatalf("interval with other owner = %v", got)
	}
}

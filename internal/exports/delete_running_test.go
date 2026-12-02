package exports

import "testing"

func TestDeleteRunningExportStopsAndRemoves(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	job, err := service.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := service.Delete(t.Context(), exportTestSession(), job.ID); err != nil {
		t.Fatal(err)
	}
	if len(fixture.client.stopped) != 1 || len(fixture.client.destroyed) != 1 {
		t.Fatalf("stop=%v destroy=%v", fixture.client.stopped, fixture.client.destroyed)
	}
	if _, err := service.Get(t.Context(), exportTestSession(), job.ID); err == nil {
		t.Fatal("удалённое задание читается")
	}
}

package exports

import (
	"sync"
	"testing"
)

func TestExportConcurrentLinks(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	service := fixture.service("A", nil)
	service.LinkKey = nil
	job, err := service.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	finished := finishExportForTest(t, service, fixture.client, job)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_, _ = service.Link(t.Context(), exportTestSession(), job.ID, finished.Files[0].ID, LinkOptions{})
			}
		}()
	}
	wg.Wait()
}

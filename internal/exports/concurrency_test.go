package exports

import (
	"sync"
	"testing"
)

func TestExportConcurrentPollCancelAndLinks(t *testing.T) {
	fixture := newExportServiceFixture()
	cameras := fixture.cameras()
	publisher := &exportPublisherFake{}
	service := fixture.service("A", publisher)
	service.LinkKey = nil
	job, err := service.Create(t.Context(), exportTestSession(), cameras, fixture.request(), PolicyOverride{})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_ = service.Poll(t.Context())
			}
		}()
	}
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_, _ = service.Cancel(t.Context(), exportTestSession(), job.ID)
			}
		}()
	}
	wg.Wait()
	finished := finishExportForTest(t, service, fixture.client, job)
	if finished.State != "done" && finished.State != "cancelled" {
		t.Fatalf("state = %s", finished.State)
	}
	if finished.State == "done" {
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := 0; j < 10; j++ {
					_, _ = service.Link(t.Context(), exportTestSession(), job.ID, finished.Files[0].ID, LinkOptions{})
				}
			}()
		}
		wg.Wait()
	}
}

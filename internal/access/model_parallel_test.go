package access_test

import (
	"context"
	"testing"
	"time"
)

func TestAccessModelReadsRoleRightsInParallelWithLimit(t *testing.T) {
	f, s, _, idx := applyFixture(t)
	f.groupDelay = 5 * time.Millisecond
	if _, err := s.Snapshot(context.Background(), applySession(), idx); err != nil {
		t.Fatal(err)
	}
	if f.maxGroup < 2 {
		t.Fatalf("права ролей читаются последовательно: max=%d", f.maxGroup)
	}
	if f.maxGroup > 9 {
		t.Fatalf("параллельных чтений больше девяти: max=%d", f.maxGroup)
	}
}

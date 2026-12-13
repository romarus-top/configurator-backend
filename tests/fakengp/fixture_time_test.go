package fakengp

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"configurator-backend/tests/fakengp/data"
)

// TestFixtureJournalShiftedFromLoad: времена журнала набора сдвигаются на «сейчас − capturedAt» от момента
// загрузки набора, а не от старта процесса (../consolem/tests/api-read.js:155-162, допуск 5 с); начало записи
// архивов остаётся на historyBase.
func TestFixtureJournalShiftedFromLoad(t *testing.T) {
	started := historyBase
	t.Cleanup(func() { historyBase = started })
	historyBase = time.Now().Add(-11 * time.Minute) // стенд стартовал 11 минут назад

	var fixture struct {
		CapturedAt time.Time `json:"capturedAt"`
		Journal    []struct {
			ID string    `json:"id"`
			At time.Time `json:"at"`
		} `json:"journal"`
	}
	if err := json.Unmarshal(data.OneDomain, &fixture); err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	st, err := LoadFixtureLayers(data.OneDomain)
	if err != nil {
		t.Fatal(err)
	}
	row := fixture.Journal[0]
	for _, record := range st.journal {
		if record.guid != row.ID {
			continue
		}
		moved, want := record.at.Sub(row.At), before.Sub(fixture.CapturedAt)
		if d := moved - want; d < -time.Second || d > 5*time.Second {
			t.Fatalf("журнал сдвинут на %v, ждём %v: расхождение %v", moved, want, d)
		}
		return
	}
	t.Fatalf("записи %s нет в журнале", row.ID)
}

// TestFixtureDerivedListsDeterministic: две загрузки набора в один момент дают одинаковые данные.
func TestFixtureDerivedListsDeterministic(t *testing.T) {
	now := time.Now()
	first, err := loadFixtureAt(now, data.OneDomain)
	if err != nil {
		t.Fatal(err)
	}
	second, err := loadFixtureAt(now, data.OneDomain)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("две загрузки одного набора дали разные данные")
	}
}

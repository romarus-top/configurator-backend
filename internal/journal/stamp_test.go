package journal

import (
	"encoding/json"
	"testing"
	"time"
)

// П0-4 смены пина 1207419: тест consolem «Журнал: новые первыми…» сравнивает at строками
// (../consolem/tests/api-read.js:348). time.Time в JSON срезает нули дробной части, и запись
// 05.3798Z строкой «старше» 05.379813Z той же секунды. Нужна постоянная ширина.
func TestEntryAtSortsAsString(t *testing.T) {
	base := time.Date(2026, 12, 17, 23, 15, 35, 0, time.UTC)
	stamps := []time.Time{
		base.Add(379813 * time.Microsecond),
		base.Add(379800 * time.Microsecond),
		base,
	}
	var ats []string
	for _, at := range stamps {
		raw, err := json.Marshal(Entry{ID: "x", At: at, OccurredAt: at})
		if err != nil {
			t.Fatal(err)
		}
		var back struct{ At, OccurredAt string }
		if err := json.Unmarshal(raw, &back); err != nil {
			t.Fatal(err)
		}
		if back.At != back.OccurredAt {
			t.Fatalf("at %q и occurredAt %q в разном виде", back.At, back.OccurredAt)
		}
		parsed, err := time.Parse(time.RFC3339Nano, back.At)
		if err != nil || !parsed.Equal(at) {
			t.Fatalf("at %q не читается обратно в %v: %v", back.At, at, err)
		}
		ats = append(ats, back.At)
	}
	for i := 1; i < len(ats); i++ {
		if !(ats[i-1] > ats[i]) || len(ats[i-1]) != len(ats[i]) {
			t.Fatalf("строки at не упорядочены как время: %q, %q", ats[i-1], ats[i])
		}
	}
}

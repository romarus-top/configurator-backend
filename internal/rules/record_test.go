package rules

import "testing"

func TestParseKey(t *testing.T) {
	id := "70000001-0000-4000-8000-000000000000"
	cases := []struct {
		key    string
		id     string
		number int
		ok     bool
	}{
		{RecordKey(id), id, 0, true},
		{HistoryKey(id, 12), id, 12, true},
		{"rules/", "", 0, false},
		{"rules/a/b", "", 0, false},
		{"rules/a/v/0", "", 0, false},
		{"rules/a/v/x", "", 0, false},
		{"access/version", "", 0, false},
	}
	for _, c := range cases {
		gotID, gotN, gotOK := ParseKey(c.key)
		if gotID != c.id || gotN != c.number || gotOK != c.ok {
			t.Errorf("ParseKey(%q) = %q, %d, %v; want %q, %d, %v", c.key, gotID, gotN, gotOK, c.id, c.number, c.ok)
		}
	}
	if (Record{Epoch: "e", N: 3}).Version() != "e.3" || (Record{}).Version() != "" ||
		(Record{Epoch: "e", Seed: "1"}).Version() != "1" || (Record{Epoch: "e", N: 1, Seed: "1"}).Version() != "e.1" {
		t.Fatal("Record.Version")
	}
}

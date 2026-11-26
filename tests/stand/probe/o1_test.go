package main

import (
	"encoding/json"
	"reflect"
	"testing"
)

// С1-2: записи здоровья после restore — docs/dev-notes/работа/stand_c1_restore.out.txt:35-39.
func healthJSON(t *testing.T, s string) []o1HealthEntry {
	t.Helper()
	var es []o1HealthEntry
	if err := json.Unmarshal([]byte(s), &es); err != nil {
		t.Fatal(err)
	}
	return es
}

const (
	h11371ok   = `{"Service":{"Address":"192.168.1.51","Tags":["Node1","port-nativebl=11371"]},"Checks":[{"Status":"passing"},{"Status":"passing"}]}`
	h11371crit = `{"Service":{"Address":"192.168.1.51","Tags":["Node1","port-nativebl=11371"]},"Checks":[{"Status":"passing"},{"Status":"critical"}]}`
	h12950ok   = `{"Service":{"Address":"192.168.1.51","Tags":["Node1","port-nativebl=12950"]},"Checks":[{"Status":"passing"},{"Status":"passing"}]}`
)

func TestO1PickHealth(t *testing.T) {
	alloc := map[string]map[string]bool{"Node1": {"11371": true}}
	cases := []struct {
		name   string
		health string
		alloc  map[string]map[string]bool
		addr   string
		checks []string
	}{
		{"одна запись", `[` + h11371ok + `]`, alloc, "192.168.1.51:11371", []string{"passing", "passing"}},
		{"одна запись critical — адрес есть", `[` + h11371crit + `]`, alloc, "192.168.1.51:11371", []string{"passing", "critical"}},
		{"дубли, обе passing — выделенный порт", `[` + h12950ok + `,` + h11371ok + `]`, alloc, "192.168.1.51:11371", []string{"passing", "passing"}},
		{"дубли, обе passing — порядок не важен", `[` + h11371ok + `,` + h12950ok + `]`, alloc, "192.168.1.51:11371", []string{"passing", "passing"}},
		{"дубли, новая critical — адреса нет", `[` + h12950ok + `,` + h11371crit + `]`, alloc, "", []string{"дубли записей, подождите", "12950[passing passing]", "11371[passing critical]"}},
		{"дубли без выделенных портов — адреса нет", `[` + h11371ok + `,` + h12950ok + `]`, nil, "", []string{"дубли записей, подождите", "11371[passing passing]", "12950[passing passing]"}},
		{"узла нет", `[` + h11371ok + `]`, alloc, "", nil},
	}
	for _, c := range cases {
		node := "Node1"
		if c.name == "узла нет" {
			node = "Node2"
		}
		addr, checks := o1PickHealth(node, healthJSON(t, c.health), c.alloc)
		if addr != c.addr || !reflect.DeepEqual(checks, c.checks) {
			t.Errorf("%s: %q %v, ждали %q %v", c.name, addr, checks, c.addr, c.checks)
		}
	}
}

func TestO1AllocatedPorts(t *testing.T) {
	jobs := `[{"jobId":"ngprunner.Node2","taskGroup":"ngp/ngprunner","allocated":{"networkPorts":[{"Label":"NGP_BASE","Value":12383},{"Label":"NGP_NATIVE_BL","Value":11834}]}},
	{"jobId":"ngprunner.Node2","taskGroup":"ngp/pgrunner","allocated":{"networkPorts":[{"Label":"DB","Value":11402}]}}]`
	var js []o1Job
	if err := json.Unmarshal([]byte(jobs), &js); err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]bool{}
	o1AddAllocated(got, js)
	if want := map[string]map[string]bool{"Node2": {"11834": true}}; !reflect.DeepEqual(got, want) {
		t.Errorf("%v, ждали %v", got, want)
	}
}

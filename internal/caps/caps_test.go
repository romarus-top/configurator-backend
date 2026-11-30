package caps_test

import (
	"testing"

	"github.com/romarus-top/configurator-backend/api"
	"github.com/romarus-top/configurator-backend/internal/caps"
)

func TestLoadCountsOperations(t *testing.T) {
	tbl, err := caps.Load(api.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	all := tbl.All()
	ts := 0
	for _, op := range all {
		if op.TestSupport {
			ts++
		}
	}
	t.Logf("операций %d, служебных %d", len(all), ts)
	if len(all) != 142 || ts != 5 {
		t.Errorf("операций %d (ожидали 142), служебных %d (ожидали 5)", len(all), ts)
	}
}

func TestMatchPrefersFewerParams(t *testing.T) {
	spec := []byte(`{"paths":{
		"/a/{id}":{"get":{"operationId":"byParam"}},
		"/a/lit":{"get":{"operationId":"byLiteral"}}}}`)
	tbl, err := caps.Load(spec)
	if err != nil {
		t.Fatal(err)
	}
	op, params, ok := tbl.Match("GET", "/a/lit")
	if !ok || op.ID != "byLiteral" || len(params) != 0 {
		t.Errorf("op=%v params=%v ok=%v", op, params, ok)
	}
	op, params, ok = tbl.Match("GET", "/a/zzz")
	if !ok || op.ID != "byParam" || params["id"] != "zzz" {
		t.Errorf("op=%v params=%v ok=%v", op, params, ok)
	}
	if _, _, ok := tbl.Match("GET", "/a/"); ok {
		t.Error("пустой сегмент не должен подходить под параметр")
	}
	if _, _, ok := tbl.Match("POST", "/a/lit"); ok {
		t.Error("чужой метод не должен подходить")
	}
}

func TestWatchMaxFromReference(t *testing.T) {
	n, err := caps.WatchMax()
	if err != nil {
		t.Fatal(err)
	}
	if n != 200 {
		t.Errorf("WatchMax = %d, ожидали 200", n)
	}
}

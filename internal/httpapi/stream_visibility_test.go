package httpapi

import (
	"context"
	"net/http/httptest"
	"testing"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
)

// streamScopeVisibility отдаёт запросам индекса пустую область, а потоку — свой предикат (как visibility.Store).
type streamScopeVisibility struct{ stream func(string) bool }

func (streamScopeVisibility) For(context.Context, ngp.Session) (index.Scope, error) {
	return index.Scope{}, nil
}

func (v streamScopeVisibility) Stream(context.Context, ngp.Session) (func(string) bool, error) {
	return v.stream, nil
}

// ФВ-6: фильтр потока SSE берётся из Stream, а не из пустой области неограниченного набора —
// иначе поток, открытый до отзыва права, не фильтровал бы вовсе.
func TestStreamVisibleUsesStreamPredicate(t *testing.T) {
	sessions := fixedSessions{session: ngp.Session{UserID: "u", Token: "t"}}
	visible, err := streamVisible(sessions, streamScopeVisibility{stream: func(uid string) bool { return uid == "shown" }})(
		httptest.NewRequest("GET", "/events", nil))
	if err != nil {
		t.Fatal(err)
	}
	if visible == nil || !visible("shown") || visible("hidden") {
		t.Fatal("поток получил не предикат Stream")
	}
	visible, err = streamVisible(sessions, AllVisible{})(httptest.NewRequest("GET", "/events", nil))
	if err != nil || visible != nil {
		t.Fatalf("без Stream поток должен взять область For: %v", err)
	}
}

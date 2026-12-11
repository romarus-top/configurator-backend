package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestKindsSameETagOnTwoInstances — два экземпляра одной сборки отдают один ETag описаний,
// и тег одного экземпляра даёт 304 на другом (ADR-006).
func TestKindsSameETagOnTwoInstances(t *testing.T) {
	var f restartableFake
	f.start(t)
	defer stopTreeFake(t, &f)
	a, _, _ := newTreeIntegration(t, &f)
	b, _, _ := newTreeIntegration(t, &f)

	recA := doReq(a, http.MethodGet, "/kinds", "")
	recB := doReq(b, http.MethodGet, "/kinds", "")
	if recA.Code != http.StatusOK || recB.Code != http.StatusOK {
		t.Fatalf("статусы %d и %d; тело %s", recA.Code, recB.Code, recA.Body)
	}
	etag := recA.Header().Get("ETag")
	if etag == "" || etag != recB.Header().Get("ETag") {
		t.Fatalf("ETag экземпляров %q и %q", etag, recB.Header().Get("ETag"))
	}
	req := httptest.NewRequest(http.MethodGet, "/kinds", nil)
	req.Header.Set("If-None-Match", etag)
	rec := httptest.NewRecorder()
	b.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotModified {
		t.Errorf("тег экземпляра А на экземпляре Б: статус %d, ожидали 304", rec.Code)
	}
}

// TestCardWhenNGPDown — индекс построен, NGP остановлен: карточка, потоки и /kinds отвечают 200.
func TestCardWhenNGPDown(t *testing.T) {
	var f restartableFake
	f.start(t)
	h, source, sessions := newTreeIntegration(t, &f)
	if err := WarmIndex(context.Background(), source, sessions); err != nil {
		t.Fatalf("прогрев: %v", err)
	}
	stopTreeFake(t, &f)

	const cameraUID = "30000013-0000-4000-8000-000000000000"
	for _, target := range []string{
		"/kinds",
		"/kinds/camera",
		"/units/" + cameraUID,
		"/units?parentId=" + cameraUID + "&implements=vms.stream%2F1",
	} {
		if rec := doReq(h, http.MethodGet, target, ""); rec.Code != http.StatusOK {
			t.Errorf("%s при остановленном NGP: статус %d, тело %s", target, rec.Code, rec.Body)
		}
	}
	// Запись не настроена: параметров драйвера не читаем, схема камеры — схема вида (schemaPerUnit).
	if rec := doReq(h, http.MethodGet, "/units/"+cameraUID+"/schema", ""); rec.Code != http.StatusOK {
		t.Errorf("схема объекта: статус %d, ожидали 200", rec.Code)
	}
}

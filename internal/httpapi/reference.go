package httpapi

import (
	"net/http"

	"github.com/romarus-top/configurator-backend/internal/caps"
)

// getReference отдаёт справочники. JSON собирается один раз при старте;
// ошибка сборки означает битый встроенный файл, поэтому это паника.
func getReference() http.Handler {
	body, err := caps.Reference()
	if err != nil {
		panic("справочники: " + err.Error())
	}
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	})
}

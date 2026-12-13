package httpapi

import (
	"net/http"
	"net/url"
	"strings"

	"configurator-backend/internal/netutil"
)

// withCORS оборачивает весь обработчик, включая /health и ответы Problem.
// Требования — ../consolem/api/BACKEND.md:563-568. Без заголовка Origin
// заголовки Access-Control-* не ставятся. Origin: null и ровно file://
// отражаются только при allowNull (CONFIGURATOR_TEST_SUPPORT=1). При localOnly
// разрешены только локальные Origin; null и file:// по-прежнему зависят от allowNull.
func withCORS(allowNull, localOnly bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Add("Vary", "Origin")
		origin := r.Header.Get("Origin")
		nullOrigin := origin == "null" || origin == "file://"
		if origin == "" || (nullOrigin && !allowNull) || (localOnly && !nullOrigin && !isLocalOrigin(origin)) {
			next.ServeHTTP(w, r)
			return
		}
		h.Set("Access-Control-Allow-Origin", origin)
		h.Set("Access-Control-Allow-Credentials", "true")
		// Список — ../consolem/api/BACKEND.md:590: без Retry-After клиент не знает, когда повторить чтение
		// после 503 прогрева (Т10); Location — адрес созданной выгрузки; Content-Disposition — имя файла.
		h.Set("Access-Control-Expose-Headers", "ETag, Location, Retry-After, Content-Disposition, Vary, X-Unavailable")
		// Предварительный запрос: OPTIONS с Access-Control-Request-Method.
		// Обычный OPTIONS идёт дальше и получает 404 NO_ROUTE.
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE")
			h.Set("Access-Control-Allow-Headers", "Content-Type, If-Match, Last-Event-ID")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// isLocalOrigin принимает только HTTP(S)-Origin на localhost или loopback без лишних частей URL.
func isLocalOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	return netutil.IsLoopbackHost(u.Hostname())
}

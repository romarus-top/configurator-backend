package httpapi

import (
	"net"
	"net/http"

	"github.com/romarus-top/configurator-backend/internal/netutil"
	"github.com/romarus-top/configurator-backend/internal/problem"
)

// withLoopbackHost защищает от DNS rebinding: при включённых З-1 или ключе
// служебных операций страница чужого сайта, чьё имя переназначено на 127.0.0.1,
// не должна получить ответы бакенда. Пропускаются только запросы, у которых
// хост из заголовка Host — localhost, адрес из 127.0.0.0/8 или ::1; остальные
// получают 403 PERMISSION_DENIED без выполнения обработчика.
func withLoopbackHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if !netutil.IsLoopbackHost(host) {
			problem.Write(w, problem.New(http.StatusForbidden, problem.CodePermissionDenied,
				"запрос с заголовком Host не loopback отклонён: включены разработческий вход или служебные операции"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

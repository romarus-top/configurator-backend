package httpapi

import (
	"net/http"
	"time"

	"configurator-backend/internal/schedexec"
)

// applyWaitBudget — сколько от начала запроса путь записи расписаний, режимов и правил ждёт
// исполнителя расписаний (ПП-1 приёмки 3.4). Ожидание ревизии после Commit (до 2 с) и ожидание
// appliedAt (W = 5 с) вместе давали до 7 с — больше 5 с чередователя приёмки и порога плана
// W + 1 с. После срока запрос отвечает без ожидания, исполнитель доводит зоны сам.
const applyWaitBudget = 4 * time.Second

// withApplyWaitBudget кладёт в контекст запроса срок ожидания исполнителя от начала запроса.
func withApplyWaitBudget(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := schedexec.WithWaitDeadline(r.Context(), time.Now().Add(applyWaitBudget))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

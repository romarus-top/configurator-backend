// Пакет httpapi содержит HTTP-обработчик бакенда конфигуратора.
package httpapi

import (
	"net/http"

	"github.com/romarus-top/configurator-backend/internal/caps"
	"github.com/romarus-top/configurator-backend/internal/kinds"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/sse"
)

// Deps — зависимости обработчика. Следующие задачи добавляют сюда поля.
type Deps struct {
	// Caps — таблица операций контракта.
	Caps *caps.Table
	// AllowNullOrigin — отражать Origin: null (CONFIGURATOR_TEST_SUPPORT=1).
	AllowNullOrigin bool
	// LocalOriginsOnly — отражать только loopback-источники (CONFIGURATOR_DEV_LOGIN=1).
	LocalOriginsOnly bool
	// LoopbackHostOnly — пропускать только запросы с loopback-хостом в заголовке Host
	// (защита от DNS rebinding); включается при CONFIGURATOR_DEV_LOGIN=1 или
	// CONFIGURATOR_TEST_SUPPORT=1.
	LoopbackHostOnly bool
	// Sessions — источник сеанса NGP. nil — входа нет: продуктовые операции отвечают 401.
	Sessions Sessions
	// Conn — соединение с NGP для обработчиков, которым нужны вызовы вне Sessions.
	Conn *ngp.Conn
	// IndexSource — кэшированный источник индекса дерева и объектов.
	IndexSource IndexSource
	// Tests — служебные операции /test/*; выключены, пока Enabled == false.
	Tests TestSupport
	// Stream — настройки потока GET /stream.
	Stream sse.Options
	// Kinds — каталог описаний видов; nil — встроенный kinds.Default().
	Kinds *kinds.Catalog
}

// New собирает корневой обработчик. /health — не операция контракта,
// поэтому маршрутизацию по operationId он не проходит.
func New(d Deps) http.Handler {
	h := withCORS(d.AllowNullOrigin, d.LocalOriginsOnly, newRouter(d.Caps, d.Conn, d.Sessions, d.Tests, d.Stream, d.IndexSource, d.Kinds))
	if d.LoopbackHostOnly {
		h = withLoopbackHost(h)
	}
	return h
}

// health отвечает на проверку живости процесса. Зависимости не опрашивает.
func health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

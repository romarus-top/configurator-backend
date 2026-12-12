package httpapi

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"

	"configurator-backend/internal/ngp"
)

// withClientOrigin кладёт адрес клиента в контекст запроса: каждый вызов NGP из этого запроса
// несёт x-ngp-request-origin-address (план 4, :82; C/api/BACKEND.md:199). Сами заголовки
// клиента в NGP не уходят: бакенд их не пересылает.
func withClientOrigin(trusted []netip.Prefix, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if addr := clientOrigin(r, trusted); addr != "" {
			r = r.WithContext(ngp.WithOrigin(r.Context(), addr))
		}
		next.ServeHTTP(w, r)
	})
}

// clientOrigin — адрес сокета; если сокет — доверенный прокси, то первый справа адрес
// X-Forwarded-For вне доверенных сетей, иначе X-Real-IP. Негодные значения пропускаются.
func clientOrigin(r *http.Request, trusted []netip.Prefix) string {
	socket, ok := ngp.ParseOrigin(r.RemoteAddr)
	if !ok {
		return ""
	}
	if !trustedAddr(socket, trusted) {
		return socket.String()
	}
	var hops []string
	for _, header := range r.Header.Values("X-Forwarded-For") {
		hops = append(hops, strings.Split(header, ",")...)
	}
	for _, hop := range slices.Backward(hops) {
		ip, ok := ngp.ParseOrigin(strings.TrimSpace(hop))
		if !ok {
			// Негодное звено рвёт цепочку: левее него адреса уже не проверить.
			break
		}
		if !trustedAddr(ip, trusted) {
			return ip.String()
		}
	}
	if ip, ok := ngp.ParseOrigin(strings.TrimSpace(r.Header.Get("X-Real-IP"))); ok {
		return ip.String()
	}
	return socket.String()
}

func trustedAddr(ip netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

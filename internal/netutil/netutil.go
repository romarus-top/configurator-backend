// Пакет netutil содержит общие сетевые проверки бакенда и поддельного NGP.
package netutil

import (
	"net"
	"strings"
)

// IsLoopbackHost сообщает, что хост (без порта) — localhost, адрес из 127.0.0.0/8
// или ::1. IPv6 допускается и в квадратных скобках, как в заголовке Host.
func IsLoopbackHost(host string) bool {
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// IsLoopbackAddr сообщает, что адрес вида хост:порт указывает на loopback.
// Пустой хост (":18081") слушает на всех интерфейсах и loopback не считается.
func IsLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	return IsLoopbackHost(host)
}

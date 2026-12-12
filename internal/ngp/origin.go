package ngp

import (
	"context"
	"net"
	"net/netip"

	"google.golang.org/grpc/metadata"
)

// originMetadata — адрес клиента, который NGP пишет в аудит вызова. Значение NGP ставит выше
// адреса сокета бакенда; при одном двоеточии он принял бы хвост за порт, поэтому — голый IP
// (ответы-4, :141-155, :345; ADR-034, п. 8).
const originMetadata = "x-ngp-request-origin-address"

type originKey struct{}

// WithOrigin кладёт в исходящие метаданные вызова NGP один адрес клиента — голый IP без порта.
// Повторный вызов заменяет адрес. Пустой или не IP-адрес контекст не меняет.
func WithOrigin(ctx context.Context, addr string) context.Context {
	ip, ok := parseOrigin(addr)
	if !ok {
		return ctx
	}
	value := ip.String()
	md, _ := metadata.FromOutgoingContext(ctx)
	md = md.Copy()
	md.Set(originMetadata, value)
	return context.WithValue(metadata.NewOutgoingContext(ctx, md), originKey{}, value)
}

// Origin — адрес, положенный WithOrigin; "" — адреса нет. Нужен там, где вызов NGP идёт позже
// запроса в другом контексте (шаги операций).
func Origin(ctx context.Context) string {
	value, _ := ctx.Value(originKey{}).(string)
	return value
}

// ParseOrigin разбирает адрес клиента: IP или IP:порт, IPv4 в виде IPv6 разворачивается,
// зона IPv6 отбрасывается.
func ParseOrigin(addr string) (netip.Addr, bool) { return parseOrigin(addr) }

func parseOrigin(addr string) (netip.Addr, bool) {
	if addr == "" {
		return netip.Addr{}, false
	}
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		host, _, splitErr := net.SplitHostPort(addr)
		if splitErr != nil {
			return netip.Addr{}, false
		}
		if ip, err = netip.ParseAddr(host); err != nil {
			return netip.Addr{}, false
		}
	}
	return ip.Unmap().WithZone(""), true
}

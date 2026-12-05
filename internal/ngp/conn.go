// Пакет ngp — адаптер к NGP (NativeBL): канал gRPC с TLS, вход и перевод ошибок в Problem.
package ngp

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"

	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
)

// DefaultCallTimeout — таймаут каждого вызова к NGP (constraints: 3 с).
const DefaultCallTimeout = 3 * time.Second

// tokenMetadata — имя метаданных с токеном.
// NGP: ../ngp.axxon/Primitives/GrpcHelpers/src/MetaCredentials.cpp:48
const tokenMetadata = "auth_token"

// Config — настройки подключения к NGP.
type Config struct {
	// Addr — адрес NativeBL, хост:порт.
	Addr string
	// CAFile — корневой сертификат PEM; пусто — системные корни.
	CAFile string
	// ServerName — имя для проверки сертификата сервера.
	ServerName string
	// CallTimeout — таймаут одного вызова; 0 — DefaultCallTimeout.
	CallTimeout time.Duration
	// Node — имя узла NGP, к которому подключён бакенд (EnumerateNodes.name). Бакенд жёстко связан
	// с этим узлом: исключить его из домена шаг move отказывает (Г-10). Пусто — узел не известен.
	Node string
	// NodeDialer — прямое подключение к узлам. Пусто — TLS с корнем этой конфигурации и именем api.ngp.
	NodeDialer NodeDialer
}

// Conn — соединение с NGP. Потоковые ListUnits* повторяются только для недочитанных uid.
type Conn struct {
	cc      *grpc.ClientConn
	auth    authpb.AuthenticationServiceClient
	config  configpb.ConfigurationServiceClient
	kv      configpb.SharedKVStorageServiceClient
	sec     securitypb.SecurityServiceClient
	tz      tzpb.TimeZoneManagerClient
	timeout time.Duration
	node    string
	roots   rootCache
	dialer  NodeDialer
	// probe — набор номера без кэша для разовых проверок адресов (SelfInfoAt).
	probe NodeDialer
}

// Node — имя узла NGP, к которому подключён бакенд (Config.Node); пусто, если не задано.
func (c *Conn) Node() string { return c.node }

// Dial создаёт канал без блокировки: соединение устанавливается при первом вызове.
// Каждый унарный вызов (Auth, Config и Authenticate) получает таймаут CallTimeout, если у
// контекста нет своего срока. Для потоков перехватчика нет: по решению координатора срок
// длинных потоков задаёт вызывающий.
// extra добавляются последними и переопределяют настройки по умолчанию (нужно тестам с bufconn).
func Dial(cfg Config, extra ...grpc.DialOption) (*Conn, error) {
	if cfg.Addr == "" {
		return nil, errors.New("ngp: не задан адрес NGP")
	}
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: cfg.ServerName}
	if cfg.CAFile != "" {
		pemData, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("ngp: чтение корневого сертификата: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemData) {
			return nil, fmt.Errorf("ngp: в %s нет сертификатов PEM", cfg.CAFile)
		}
		tlsCfg.RootCAs = pool
	}
	timeout := cfg.CallTimeout
	if timeout <= 0 {
		timeout = DefaultCallTimeout
	}
	opts := append([]grpc.DialOption{
		grpc.WithChainUnaryInterceptor(timeoutInterceptor(timeout)),
		grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)),
	}, extra...)
	cc, err := grpc.NewClient(cfg.Addr, opts...)
	if err != nil {
		return nil, fmt.Errorf("ngp: создание клиента: %w", err)
	}
	baseDialer := cfg.NodeDialer
	if baseDialer == nil {
		baseDialer = tlsNodeDialer{cfg: cfg}
	}
	return &Conn{
		cc:      cc,
		auth:    authpb.NewAuthenticationServiceClient(cc),
		config:  configpb.NewConfigurationServiceClient(cc),
		kv:      configpb.NewSharedKVStorageServiceClient(cc),
		sec:     securitypb.NewSecurityServiceClient(cc),
		tz:      tzpb.NewTimeZoneManagerClient(cc),
		timeout: timeout,
		node:    cfg.Node,
		dialer:  newCachingNodeDialer(baseDialer),
		probe:   baseDialer,
	}, nil
}

// Close закрывает канал.
func (c *Conn) Close() error { return c.cc.Close() }

// Auth — клиент AuthenticationService.
func (c *Conn) Auth() authpb.AuthenticationServiceClient { return c.auth }

// Config — клиент ConfigurationService.
func (c *Conn) Config() configpb.ConfigurationServiceClient { return c.config }

// WithToken добавляет токен NGP в исходящие метаданные вызова.
func WithToken(ctx context.Context, token string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, tokenMetadata, token)
}

// timeoutInterceptor ставит срок вызова, если вызывающий его не задал.
func timeoutInterceptor(timeout time.Duration) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn,
		invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		if _, ok := ctx.Deadline(); !ok {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, timeout)
			defer cancel()
		}
		return invoker(ctx, method, req, reply, cc, opts...)
	}
}

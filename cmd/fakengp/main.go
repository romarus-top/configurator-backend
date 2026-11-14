// Команда fakengp запускает поддельный NGP: gRPC с TLS на --listen.
package main

import (
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"github.com/romarus-top/configurator-backend/internal/netutil"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:21109", "адрес gRPC с TLS")
	control := flag.String("control", "127.0.0.1:21110", "адрес HTTP-управления (только loopback)")
	caOut := flag.String("ca-out", "", "путь, куда записать PEM центра сертификации")
	delay := flag.Duration("delay", 0, "задержка каждого RPC")
	flag.Parse()

	password := os.Getenv("FAKENGP_PASSWORD")
	if password == "" {
		log.Fatal("не задана переменная окружения FAKENGP_PASSWORD")
	}
	ca, err := fakengp.NewCA()
	if err != nil {
		log.Fatalf("центр сертификации: %v", err)
	}
	if *caOut != "" {
		if err := os.WriteFile(*caOut, ca.CertPEM(), 0o644); err != nil {
			log.Fatalf("запись --ca-out: %v", err)
		}
	}
	tlsCfg, err := ca.ServerTLSConfig("localhost", "127.0.0.1")
	if err != nil {
		log.Fatalf("сертификат сервера: %v", err)
	}
	// Начальная учётка заменяется пользователями набора one-domain при Load.
	srv := fakengp.New(fakengp.Options{
		Users:    []fakengp.User{{ID: "00000000-0000-0000-0000-000000000001", Login: "root", Name: "root", Enabled: true}},
		Password: password,
		Delay:    *delay,
	})
	st, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		log.Fatalf("набор one-domain: %v", err)
	}
	if err := srv.Load(st); err != nil {
		log.Fatalf("загрузка набора: %v", err)
	}
	lis, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	if !netutil.IsLoopbackAddr(*control) {
		log.Fatalf("--control %q: управление слушает только loopback", *control)
	}
	ctl := &http.Server{Addr: *control, Handler: srv.ControlHandler(), ReadHeaderTimeout: 5 * time.Second}
	go func() { log.Fatalf("управление: %v", ctl.ListenAndServe()) }()
	log.Printf("поддельный NGP слушает %s (управление %s)", *listen, *control)
	if err := srv.GRPCServer(grpc.Creds(credentials.NewTLS(tlsCfg))).Serve(lis); err != nil {
		log.Fatal(err)
	}
}

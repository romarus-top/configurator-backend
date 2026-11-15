// Команда fakengp запускает поддельный NGP: gRPC с TLS на --listen.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"github.com/romarus-top/configurator-backend/internal/netutil"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "edit" {
		if err := runEdit(os.Args[2:], http.DefaultClient, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	runServer()
}

func runServer() {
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

func runEdit(args []string, client *http.Client, output io.Writer) error {
	flags := flag.NewFlagSet("edit", flag.ContinueOnError)
	flags.SetOutput(output)
	control := flags.String("control", "127.0.0.1:21110", "адрес HTTP-управления")
	if err := flags.Parse(args); err != nil {
		return err
	}
	args = flags.Args()
	if len(args) == 0 {
		return fmt.Errorf("нужна операция rename, disable, enable, delete, signal или break")
	}

	path := "/control/edit"
	var body any
	switch args[0] {
	case "rename":
		if len(args) != 3 {
			return fmt.Errorf("использование: edit rename <uid> <имя>")
		}
		body = map[string]any{"op": "rename", "uid": args[1], "name": args[2]}
	case "disable", "enable", "delete":
		if len(args) != 2 {
			return fmt.Errorf("использование: edit %s <uid>", args[0])
		}
		body = map[string]any{"op": args[0], "uid": args[1], "name": ""}
	case "signal":
		if len(args) != 3 || (args[2] != "on" && args[2] != "off") {
			return fmt.Errorf("использование: edit signal <uid> on|off")
		}
		path = "/control/events"
		body = map[string]any{"type": "device.signal", "deviceId": args[1], "online": args[2] == "on"}
	case "break":
		ms, err := strconv.Atoi(argOr(args, 1))
		if len(args) != 2 || err != nil {
			return fmt.Errorf("использование: edit break <миллисекунды>")
		}
		path = "/control/events/break"
		body = map[string]any{"ms": ms}
	default:
		return fmt.Errorf("неизвестная операция %q", args[0])
	}

	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, "http://"+*control+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("управление ответило %s: %s", resp.Status, bytes.TrimSpace(message))
	}
	_, err = io.Copy(output, io.LimitReader(resp.Body, 1<<20))
	return err
}

func argOr(args []string, n int) string {
	if n < len(args) {
		return args[n]
	}
	return ""
}

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Printf("чередователь: %v", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	flags := flag.NewFlagSet("alternator", flag.ContinueOnError)
	var cfg config
	flags.StringVar(&cfg.listen, "listen", "127.0.0.1:18080", "адрес прокси")
	flags.StringVar(&cfg.aURL, "a", "", "URL экземпляра A")
	flags.StringVar(&cfg.bURL, "b", "", "URL экземпляра B")
	flags.StringVar(&cfg.bCmd, "b-cmd", "", "команда запуска экземпляра B")
	flags.IntVar(&cfg.restartAfter, "restart-after", 0, "перезапустить B после N-го запроса")
	flags.StringVar(&cfg.logPath, "log", "", "путь к журналу JSON Lines")
	flags.StringVar(&cfg.summaryPath, "summary", "", "путь к summary.json")
	flags.BoolVar(&cfg.watchFallback, "watch-fallback", false, "подписку PUT /stream/{id}/watch с ответом 404 повторить на другом экземпляре")
	flags.BoolVar(&cfg.noHeaderTimeout, "no-header-timeout", false, "ждать заголовок ответа экземпляра без предела (стенд)")
	switchValue := flags.String("switch", "request", "когда менять экземпляр: request — каждый запрос, reset — каждый POST /test/reset")
	if err := flags.Parse(args); err != nil {
		return err
	}
	mode, err := parseSwitchMode(*switchValue)
	if err != nil {
		return err
	}
	cfg.switchMode = mode
	if cfg.aURL == "" || cfg.bURL == "" {
		return fmt.Errorf("нужны флаги --a и --b")
	}
	alternator, err := newAlternator(cfg)
	if err != nil {
		return err
	}
	server := &http.Server{Addr: cfg.listen, Handler: alternator}
	serveResult := make(chan error, 1)
	go func() {
		serveResult <- server.ListenAndServe()
	}()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	select {
	case err := <-serveResult:
		closeErr := alternator.Close()
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		return errors.Join(err, closeErr)
	case <-signals:
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		shutdownErr := server.Shutdown(ctx)
		cancel()
		closeErr := alternator.Close()
		summaryErr := alternator.writeSummary(cfg.summaryPath)
		return errors.Join(shutdownErr, closeErr, summaryErr)
	}
}

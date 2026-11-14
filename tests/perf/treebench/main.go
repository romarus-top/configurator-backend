package main

import (
	"flag"
	"net/http"
	"os"
	"time"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "compare" {
		compare := flag.NewFlagSet("compare", flag.ExitOnError)
		base := compare.String("base", "", "JSON-отчёт без задержки")
		delayed := compare.String("delayed", "", "JSON-отчёт с задержкой 20ms")
		_ = compare.Parse(os.Args[2:])
		if *base == "" || *delayed == "" {
			compare.Usage()
			os.Exit(2)
		}
		os.Exit(compareReports(*base, *delayed, os.Stdout, os.Stderr))
	}
	cfg := defaultBenchConfig()
	flag.StringVar(&cfg.BackendURL, "backend", cfg.BackendURL, "адрес бакенда")
	flag.StringVar(&cfg.ControlURL, "control", cfg.ControlURL, "адрес HTTP-управления поддельным NGP; пусто — без замера RPC")
	flag.IntVar(&cfg.Warmup, "warmup", cfg.Warmup, "прогревочных запусков на сценарий")
	flag.IntVar(&cfg.Measurements, "measurements", cfg.Measurements, "замеров на сценарий")
	flag.DurationVar(&cfg.TopP95, "top-p95", cfg.TopP95, "порог p95 верхнего уровня")
	flag.DurationVar(&cfg.ServerP95, "server-p95", cfg.ServerP95, "порог p95 раскрытия сервера")
	flag.DurationVar(&cfg.FolderP95, "folder-p95", cfg.FolderP95, "порог p95 раскрытия папки")
	flag.DurationVar(&cfg.PathsP95, "paths-p95", cfg.PathsP95, "порог p95 цепочки до одной камеры")
	flag.DurationVar(&cfg.PathsBatchP95, "paths-batch-p95", cfg.PathsBatchP95, "порог p95 пакета цепочек")
	flag.DurationVar(&cfg.SearchP95, "search-p95", cfg.SearchP95, "порог p95 первой страницы поиска")
	flag.DurationVar(&cfg.SearchAllP95, "search-all-p95", cfg.SearchAllP95, "порог p95 обхода всех страниц поиска")
	flag.DurationVar(&cfg.UnitP95, "unit-p95", cfg.UnitP95, "порог p95 объекта по uid")
	flag.DurationVar(&cfg.KindsP95, "kinds-p95", cfg.KindsP95, "порог p95 описаний видов")
	flag.DurationVar(&cfg.Kinds304P95, "kinds-304-p95", cfg.Kinds304P95, "порог p95 неизменённых описаний видов")
	flag.DurationVar(&cfg.KindP95, "kind-p95", cfg.KindP95, "порог p95 одного вида")
	flag.DurationVar(&cfg.CardP95, "card-p95", cfg.CardP95, "порог p95 карточки камеры")
	flag.DurationVar(&cfg.CardStreamsP95, "card-streams-p95", cfg.CardStreamsP95, "порог p95 потоков карточки")
	flag.DurationVar(&cfg.SchemaP95, "schema-p95", cfg.SchemaP95, "порог p95 схемы объекта")
	flag.IntVar(&cfg.KindsMaxBytes, "kinds-max-bytes", cfg.KindsMaxBytes, "наибольший размер ответа /kinds в байтах")
	flag.StringVar(&cfg.JSONPath, "json", "", "путь для итогового JSON")
	flag.DurationVar(&cfg.ColdP95, "cold-p95", cfg.ColdP95, "порог первого запроса после запуска")
	flag.IntVar(&cfg.BuildRPC, "build-rpc", cfg.BuildRPC, "ожидаемое число RPC на построение индекса")
	flag.IntVar(&cfg.RPCMax, "rpc-max", cfg.RPCMax, "наибольшее число RPC на прогретый getTreeChildren")
	timeout := flag.Duration("timeout", 35*time.Second, "таймаут одного HTTP-запроса")
	flag.Parse()
	cfg.Client = &http.Client{Timeout: *timeout}
	os.Exit(runBench(cfg, os.Stdout, os.Stderr))
}

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
)

const authenticateEx2Method = "/axxonsoft.bl.auth.AuthenticationService/AuthenticateEx2"

type benchConfig struct {
	BackendURL     string
	ControlURL     string
	Warmup         int
	Measurements   int
	Scenarios      []string
	TopP95         time.Duration
	ServerP95      time.Duration
	FolderP95      time.Duration
	PathsP95       time.Duration
	PathsBatchP95  time.Duration
	SearchP95      time.Duration
	SearchAllP95   time.Duration
	UnitP95        time.Duration
	ColdP95        time.Duration
	KindsP95       time.Duration
	Kinds304P95    time.Duration
	KindP95        time.Duration
	CardP95        time.Duration
	CardStreamsP95 time.Duration
	SchemaP95      time.Duration
	KindsMaxBytes  int
	BuildRPC       int
	RPCMax         int
	JSONPath       string
	Client         *http.Client
}

type benchResult struct {
	Name      string        `json:"name"`
	P50       time.Duration `json:"p50"`
	P95       time.Duration `json:"p95"`
	Max       time.Duration `json:"max"`
	Threshold time.Duration `json:"threshold"`
	RPC       *int          `json:"rpc,omitempty"`
	err       error
}

type benchReport struct {
	Scenarios []benchResult `json:"scenarios"`
}

type scenario struct {
	name      string
	threshold time.Duration
	run       func() (time.Duration, error)
}

type treeNode struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

type treePage struct {
	Items       []treeNode `json:"items"`
	NextCursor  string     `json:"nextCursor"`
	ParentCount int        `json:"parentCount"`
}

type unit struct {
	UID string `json:"uid"`
}

type unitPage struct {
	Items      []unit `json:"items"`
	NextCursor string `json:"nextCursor"`
}

type discoveredIDs struct {
	ServerID  string
	FolderID  string
	CameraIDs []string
}

func defaultBenchConfig() benchConfig {
	return benchConfig{
		BackendURL:     "http://127.0.0.1:18081",
		ControlURL:     "http://127.0.0.1:21110",
		Warmup:         20,
		Measurements:   200,
		TopP95:         100 * time.Millisecond,
		ServerP95:      100 * time.Millisecond,
		FolderP95:      100 * time.Millisecond,
		PathsP95:       100 * time.Millisecond,
		PathsBatchP95:  300 * time.Millisecond,
		SearchP95:      200 * time.Millisecond,
		SearchAllP95:   1000 * time.Millisecond,
		UnitP95:        100 * time.Millisecond,
		ColdP95:        2000 * time.Millisecond,
		KindsP95:       50 * time.Millisecond,
		Kinds304P95:    10 * time.Millisecond,
		KindP95:        20 * time.Millisecond,
		CardP95:        100 * time.Millisecond,
		CardStreamsP95: 100 * time.Millisecond,
		SchemaP95:      20 * time.Millisecond,
		KindsMaxBytes:  100 * 1024,
		BuildRPC:       7,
		RPCMax:         0,
	}
}

func runBench(cfg benchConfig, stdout, stderr io.Writer) int {
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 35 * time.Second}
	}
	if cfg.Warmup < 0 || cfg.Measurements <= 0 {
		fmt.Fprintln(stderr, "число прогревов должно быть неотрицательным, число замеров — положительным")
		return 2
	}
	selected, err := selectedScenarios(cfg.Scenarios)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}

	failed := false
	results := make([]benchResult, 0, 15)
	var folderTop []byte
	if selected["cold"] {
		result := measureScenario(cfg, scenario{
			name:      "cold",
			threshold: cfg.ColdP95,
			run: func() (time.Duration, error) {
				body, elapsed, err := timedGet(cfg.Client, treeURL(cfg.BackendURL, "folders", ""))
				if err == nil {
					folderTop = body
				}
				return elapsed, err
			},
		}, 0, 1)
		if result.err == nil && cfg.ControlURL != "" {
			calls, err := rpcCalls(cfg.Client, cfg.ControlURL, authenticateEx2Method)
			if err != nil {
				result.err = fmt.Errorf("построение индекса: %w", err)
			} else if calls != cfg.BuildRPC {
				result.err = fmt.Errorf("построение индекса: RPC %d, ожидалось %d", calls, cfg.BuildRPC)
			}
		}
		results = append(results, result)
		failed = failed || !result.passed()
		if result.err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", scenarioName("cold"), result.err)
		}
	}

	var ids discoveredIDs
	if selected["server"] || selected["folder"] || selected["paths"] || selected["paths-batch"] || selected["unit"] {
		var err error
		if folderTop == nil {
			folderTop, _, err = timedGet(cfg.Client, treeURL(cfg.BackendURL, "folders", ""))
		}
		if err == nil {
			ids, err = discoverIDs(cfg.Client, cfg.BackendURL, folderTop)
		}
		if err != nil {
			fmt.Fprintf(stderr, "подготовка сценариев: %v\n", err)
			printResults(stdout, results)
			return 1
		}
	}

	cameraID := ""
	if selected["card"] || selected["card-streams"] || selected["schema"] {
		var streamCount int
		var err error
		cameraID, streamCount, err = cardCamera(cfg.Client, cfg.BackendURL)
		if err != nil {
			fmt.Fprintf(stderr, "подготовка карточки: %v\n", err)
			printResults(stdout, results)
			return 1
		}
		if streamCount == 0 {
			fmt.Fprintln(stderr, "предупреждение: у камер потоков нет; выбрана первая камера")
		}
	}
	kindsETag := ""
	if selected["kinds-304"] {
		_, _, header, err := timedRequestExpected(cfg.Client, http.MethodGet, strings.TrimRight(cfg.BackendURL, "/")+"/kinds", http.StatusOK, nil)
		if err != nil {
			fmt.Fprintf(stderr, "подготовка kinds-304: %v\n", err)
			printResults(stdout, results)
			return 1
		}
		kindsETag = header.Get("ETag")
		if kindsETag == "" {
			fmt.Fprintln(stderr, "подготовка kinds-304: в ответе /kinds нет ETag")
			printResults(stdout, results)
			return 1
		}
	}

	batch := batchCameraIDs(ids.CameraIDs, 200)
	scenarios := []scenario{
		{name: "top", threshold: cfg.TopP95, run: func() (time.Duration, error) {
			_, elapsed, err := nonEmptyTreeGet(cfg.Client, treeURL(cfg.BackendURL, "folders", ""))
			return elapsed, err
		}},
		{name: "server", threshold: cfg.ServerP95, run: func() (time.Duration, error) {
			_, elapsed, err := nonEmptyTreeGet(cfg.Client, treeURL(cfg.BackendURL, "servers", ids.ServerID))
			return elapsed, err
		}},
		{name: "folder", threshold: cfg.FolderP95, run: func() (time.Duration, error) {
			_, elapsed, err := nonEmptyTreeGet(cfg.Client, treeURL(cfg.BackendURL, "folders", ids.FolderID))
			return elapsed, err
		}},
		{name: "paths", threshold: cfg.PathsP95, run: func() (time.Duration, error) {
			_, elapsed, err := timedGet(cfg.Client, pathsURL(cfg.BackendURL, firstID(ids.CameraIDs)))
			return elapsed, err
		}},
		{name: "paths-batch", threshold: cfg.PathsBatchP95, run: func() (time.Duration, error) {
			_, elapsed, err := timedGet(cfg.Client, pathsURL(cfg.BackendURL, strings.Join(batch, ",")))
			return elapsed, err
		}},
		{name: "search", threshold: cfg.SearchP95, run: func() (time.Duration, error) {
			_, elapsed, err := nonEmptyUnitsGet(cfg.Client, unitsSearchURL(cfg.BackendURL, ""))
			return elapsed, err
		}},
		{name: "search-all", threshold: cfg.SearchAllP95, run: func() (time.Duration, error) {
			return searchAll(cfg.Client, cfg.BackendURL)
		}},
		{name: "unit", threshold: cfg.UnitP95, run: func() (time.Duration, error) {
			_, elapsed, err := timedGet(cfg.Client, strings.TrimRight(cfg.BackendURL, "/")+"/units/"+firstID(ids.CameraIDs))
			return elapsed, err
		}},
		{name: "kinds", threshold: cfg.KindsP95, run: func() (time.Duration, error) {
			body, elapsed, _, err := timedRequestExpected(cfg.Client, http.MethodGet, strings.TrimRight(cfg.BackendURL, "/")+"/kinds", http.StatusOK, nil)
			if err == nil && len(body) > cfg.KindsMaxBytes {
				err = fmt.Errorf("размер /kinds: %d байт, допустимо %d", len(body), cfg.KindsMaxBytes)
			}
			return elapsed, err
		}},
		{name: "kinds-304", threshold: cfg.Kinds304P95, run: func() (time.Duration, error) {
			_, elapsed, _, err := timedRequestExpected(cfg.Client, http.MethodGet, strings.TrimRight(cfg.BackendURL, "/")+"/kinds", http.StatusNotModified, http.Header{"If-None-Match": {kindsETag}})
			return elapsed, err
		}},
		{name: "kind", threshold: cfg.KindP95, run: func() (time.Duration, error) {
			_, elapsed, _, err := timedRequestExpected(cfg.Client, http.MethodGet, strings.TrimRight(cfg.BackendURL, "/")+"/kinds/camera", http.StatusOK, nil)
			return elapsed, err
		}},
		{name: "card", threshold: cfg.CardP95, run: func() (time.Duration, error) {
			_, elapsed, _, err := timedRequestExpected(cfg.Client, http.MethodGet, strings.TrimRight(cfg.BackendURL, "/")+"/units/"+cameraID, http.StatusOK, nil)
			return elapsed, err
		}},
		{name: "card-streams", threshold: cfg.CardStreamsP95, run: func() (time.Duration, error) {
			requestURL := unitsURL(cfg.BackendURL+"/units", url.Values{"parentId": {cameraID}, "implements": {"vms.stream/1"}})
			_, elapsed, _, err := timedRequestExpected(cfg.Client, http.MethodGet, requestURL, http.StatusOK, nil)
			return elapsed, err
		}},
		{name: "schema", threshold: cfg.SchemaP95, run: func() (time.Duration, error) {
			_, elapsed, _, err := timedRequestExpected(cfg.Client, http.MethodGet, strings.TrimRight(cfg.BackendURL, "/")+"/units/"+cameraID+"/schema", http.StatusUnprocessableEntity, nil)
			return elapsed, err
		}},
	}
	for _, sc := range scenarios {
		if !selected[sc.name] {
			continue
		}
		result := measureScenario(cfg, sc, cfg.Warmup, cfg.Measurements)
		if result.err == nil && cfg.ControlURL != "" {
			requests := map[string]string{
				"top": treeURL(cfg.BackendURL, "folders", ""), "paths": pathsURL(cfg.BackendURL, firstID(ids.CameraIDs)),
				"search": unitsSearchURL(cfg.BackendURL, ""), "unit": strings.TrimRight(cfg.BackendURL, "/") + "/units/" + firstID(ids.CameraIDs),
			}
			if requestURL := requests[sc.name]; requestURL != "" || isCardScenario(sc.name) {
				var calls int
				var err error
				if isCardScenario(sc.name) {
					calls, err = warmScenarioRPC(cfg.Client, cfg.ControlURL, sc)
				} else {
					calls, err = warmOperationRPC(cfg.Client, cfg.ControlURL, requestURL)
				}
				result.RPC = &calls
				if err != nil {
					result.err = fmt.Errorf("замер RPC: %w", err)
				} else if calls != cfg.RPCMax {
					result.err = fmt.Errorf("RPC на прогретый запрос: %d, ожидалось %d", calls, cfg.RPCMax)
				}
			}
		}
		results = append(results, result)
		if !result.passed() {
			failed = true
		}
		if result.err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", scenarioName(sc.name), result.err)
		}
	}
	printResults(stdout, results)

	if cfg.JSONPath != "" {
		if err := writeReport(cfg.JSONPath, benchReport{Scenarios: results}); err != nil {
			fmt.Fprintf(stderr, "запись JSON: %v\n", err)
			failed = true
		}
	}
	if failed {
		return 1
	}
	return 0
}

func writeReport(path string, report benchReport) error {
	body, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(body, '\n'), 0o644)
}

func compareReports(basePath, delayedPath string, stdout, stderr io.Writer) int {
	read := func(path string) (benchReport, error) {
		body, err := os.ReadFile(path)
		if err != nil {
			return benchReport{}, err
		}
		var report benchReport
		if err := json.Unmarshal(body, &report); err != nil {
			return benchReport{}, fmt.Errorf("разбор %s: %w", path, err)
		}
		return report, nil
	}
	base, err := read(basePath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	delayed, err := read(delayedPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	baseP95 := make(map[string]time.Duration, len(base.Scenarios))
	for _, result := range base.Scenarios {
		baseP95[result.Name] = result.P95
	}
	failed := false
	fmt.Fprintln(stdout, "СЦЕНАРИЙ  P95 БЕЗ ЗАДЕРЖКИ  P95 С ЗАДЕРЖКОЙ  РОСТ  ИТОГ")
	for _, result := range delayed.Scenarios {
		if result.Name == "cold" {
			continue
		}
		before, ok := baseP95[result.Name]
		if !ok {
			fmt.Fprintf(stderr, "в базовом отчёте нет сценария %s\n", result.Name)
			failed = true
			continue
		}
		growth := result.P95 - before
		outcome := "OK"
		if growth > 5*time.Millisecond {
			outcome = "ПРОВАЛ"
			failed = true
		}
		fmt.Fprintf(stdout, "%s  %s  %s  %s  %s\n", scenarioName(result.Name), before, result.P95, growth, outcome)
	}
	if failed {
		return 1
	}
	return 0
}

func selectedScenarios(names []string) (map[string]bool, error) {
	known := map[string]bool{
		"cold": true, "top": true, "server": true, "folder": true,
		"paths": true, "paths-batch": true, "search": true, "search-all": true, "unit": true,
		"kinds": true, "kinds-304": true, "kind": true, "card": true, "card-streams": true, "schema": true,
	}
	if len(names) == 0 {
		return known, nil
	}
	selected := make(map[string]bool, len(names))
	for _, name := range names {
		if !known[name] {
			return nil, fmt.Errorf("неизвестный сценарий %q", name)
		}
		selected[name] = true
	}
	return selected, nil
}

func isCardScenario(name string) bool {
	switch name {
	case "kinds", "kinds-304", "kind", "card", "card-streams", "schema":
		return true
	default:
		return false
	}
}

func measureScenario(cfg benchConfig, sc scenario, warmup, measurements int) benchResult {
	result := benchResult{Name: sc.name, Threshold: sc.threshold}
	for i := 0; i < warmup; i++ {
		if _, err := sc.run(); err != nil {
			result.err = fmt.Errorf("прогрев %d: %w", i+1, err)
			return result
		}
	}
	samples := make([]time.Duration, 0, measurements)
	for i := 0; i < measurements; i++ {
		elapsed, err := sc.run()
		if err != nil {
			result.err = fmt.Errorf("замер %d: %w", i+1, err)
			return result
		}
		samples = append(samples, elapsed)
	}
	result.P50 = percentile(samples, 50)
	result.P95 = percentile(samples, 95)
	result.Max = percentile(samples, 100)
	return result
}

func (r benchResult) passed() bool {
	return r.err == nil && r.P95 <= r.Threshold
}

func percentile(values []time.Duration, percent int) time.Duration {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]time.Duration(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	rank := (percent*len(sorted) + 99) / 100
	if rank < 1 {
		rank = 1
	}
	if rank > len(sorted) {
		rank = len(sorted)
	}
	return sorted[rank-1]
}

func printResults(w io.Writer, results []benchResult) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "СЦЕНАРИЙ\tP50\tP95\tMAX\tПОРОГ\tИТОГ")
	for _, result := range results {
		outcome := "OK"
		if result.err != nil {
			outcome = "ОШИБКА"
		} else if !result.passed() {
			outcome = "ПРОВАЛ"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
			scenarioName(result.Name), formatDuration(result.P50), formatDuration(result.P95),
			formatDuration(result.Max), formatDuration(result.Threshold), outcome)
	}
	_ = tw.Flush()
}

func scenarioName(name string) string {
	names := map[string]string{
		"cold":         "Холодный старт",
		"top":          "Навигация: верхний уровень",
		"server":       "Раскрытие узла",
		"folder":       "Раскрытие папки",
		"paths":        "Цепочки до узла",
		"paths-batch":  "Цепочки пакетом",
		"search":       "Поиск, первая страница",
		"search-all":   "Поиск, все страницы",
		"unit":         "Объект по uid",
		"kinds":        "Описания видов",
		"kinds-304":    "Описания видов без изменений",
		"kind":         "Один вид",
		"card":         "Карточка камеры",
		"card-streams": "Потоки карточки",
		"schema":       "Схема объекта",
	}
	if value := names[name]; value != "" {
		return value
	}
	return name
}

func formatDuration(d time.Duration) string {
	return d.Round(time.Microsecond).String()
}

func timedGet(client *http.Client, requestURL string) ([]byte, time.Duration, error) {
	return timedRequest(client, http.MethodGet, requestURL)
}

func timedRequest(client *http.Client, method, requestURL string) ([]byte, time.Duration, error) {
	body, elapsed, _, err := timedRequestExpected(client, method, requestURL, 0, nil)
	return body, elapsed, err
}

func timedRequestExpected(client *http.Client, method, requestURL string, expectedStatus int, header http.Header) ([]byte, time.Duration, http.Header, error) {
	start := time.Now()
	req, err := http.NewRequest(method, requestURL, nil)
	if err != nil {
		return nil, time.Since(start), nil, fmt.Errorf("создание запроса: %w", err)
	}
	for name, values := range header {
		for _, value := range values {
			req.Header.Add(name, value)
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, time.Since(start), nil, fmt.Errorf("сетевая ошибка %s %s: %w", method, requestURL, err)
	}
	body, readErr := io.ReadAll(resp.Body)
	closeErr := resp.Body.Close()
	elapsed := time.Since(start)
	if readErr != nil {
		return nil, elapsed, resp.Header, fmt.Errorf("чтение ответа %s %s: %w", method, requestURL, readErr)
	}
	if closeErr != nil {
		return nil, elapsed, resp.Header, fmt.Errorf("закрытие ответа %s %s: %w", method, requestURL, closeErr)
	}
	if expectedStatus == 0 && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
		return body, elapsed, resp.Header, fmt.Errorf("%s %s: HTTP %d", method, requestURL, resp.StatusCode)
	}
	if expectedStatus != 0 && resp.StatusCode != expectedStatus {
		return body, elapsed, resp.Header, fmt.Errorf("%s %s: HTTP %d, ожидался %d", method, requestURL, resp.StatusCode, expectedStatus)
	}
	return body, elapsed, resp.Header, nil
}

func discoverIDs(client *http.Client, backendURL string, folderTop []byte) (discoveredIDs, error) {
	var result discoveredIDs
	serverTop, _, err := timedGet(client, treeURL(backendURL, "servers", ""))
	if err != nil {
		return result, fmt.Errorf("верхний уровень серверов: %w", err)
	}
	result.ServerID, err = largestParent(client, backendURL, "servers", serverTop, "server")
	if err != nil {
		return result, err
	}
	result.FolderID, err = largestParent(client, backendURL, "folders", folderTop, "folder")
	if err != nil {
		return result, err
	}
	result.CameraIDs, err = cameraIDs(client, backendURL)
	if err != nil {
		return result, err
	}
	return result, nil
}

func largestParent(client *http.Client, backendURL, layout string, topBody []byte, kind string) (string, error) {
	var top treePage
	if err := json.Unmarshal(topBody, &top); err != nil {
		return "", fmt.Errorf("разбор верхнего уровня %s: %w", layout, err)
	}
	bestID := ""
	bestCount := -1
	var visit func(page treePage) error
	visit = func(page treePage) error {
		for _, node := range page.Items {
			if node.Kind != kind {
				continue
			}
			body, _, err := timedGet(client, treeURL(backendURL, layout, node.ID))
			if err != nil {
				return fmt.Errorf("дети %s %q: %w", kind, node.ID, err)
			}
			var children treePage
			if err := json.Unmarshal(body, &children); err != nil {
				return fmt.Errorf("разбор детей %s %q: %w", kind, node.ID, err)
			}
			count := max(children.ParentCount, len(children.Items))
			if count > bestCount {
				bestID, bestCount = node.ID, count
			}
			if layout == "folders" {
				if err := visit(children); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for _, domain := range top.Items {
		if domain.Kind != "domain" {
			continue
		}
		body, _, err := timedGet(client, treeURL(backendURL, layout, domain.ID))
		if err != nil {
			return "", fmt.Errorf("дети домена %q: %w", domain.ID, err)
		}
		var page treePage
		if err := json.Unmarshal(body, &page); err != nil {
			return "", fmt.Errorf("разбор детей домена %q: %w", domain.ID, err)
		}
		if err := visit(page); err != nil {
			return "", err
		}
	}
	if bestID == "" {
		return "", fmt.Errorf("среди детей доменов %s нет узлов вида %s", layout, kind)
	}
	return bestID, nil
}

func cameraIDs(client *http.Client, backendURL string) ([]string, error) {
	var ids []string
	cursor := ""
	seen := map[string]bool{}
	for {
		requestURL := unitsURL(backendURL+"/units", url.Values{
			"implements": {"vms.camera/1"}, "limit": {"1000"}, "cursor": {cursor},
		})
		body, _, err := timedGet(client, requestURL)
		if err != nil {
			return nil, fmt.Errorf("список камер: %w", err)
		}
		var page unitPage
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, fmt.Errorf("разбор списка камер: %w", err)
		}
		for _, item := range page.Items {
			ids = append(ids, item.UID)
		}
		if page.NextCursor == "" {
			break
		}
		if seen[page.NextCursor] {
			return nil, fmt.Errorf("список камер: повторился nextCursor")
		}
		seen[page.NextCursor] = true
		cursor = page.NextCursor
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("listUnits не вернул камер")
	}
	return ids, nil
}

func cardCamera(client *http.Client, backendURL string) (string, int, error) {
	cameras, err := benchUnits(client, backendURL, url.Values{"kind": {"camera"}})
	if err != nil {
		return "", 0, fmt.Errorf("список камер: %w", err)
	}
	if len(cameras) == 0 {
		return "", 0, fmt.Errorf("listUnits не вернул камер")
	}
	bestID := ""
	bestCount := -1
	for _, camera := range cameras {
		streams, err := benchUnits(client, backendURL, url.Values{
			"parentId": {camera.UID}, "implements": {"vms.stream/1"},
		})
		if err != nil {
			return "", 0, fmt.Errorf("потоки камеры %q: %w", camera.UID, err)
		}
		if len(streams) > bestCount {
			bestID, bestCount = camera.UID, len(streams)
		}
	}
	return bestID, bestCount, nil
}

func benchUnits(client *http.Client, backendURL string, query url.Values) ([]unit, error) {
	var items []unit
	cursor := ""
	seen := map[string]bool{}
	for {
		query.Set("limit", "1000")
		query.Set("cursor", cursor)
		body, _, err := timedGet(client, unitsURL(backendURL+"/units", query))
		if err != nil {
			return nil, err
		}
		var page unitPage
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, fmt.Errorf("разбор страницы: %w", err)
		}
		items = append(items, page.Items...)
		if page.NextCursor == "" {
			return items, nil
		}
		if seen[page.NextCursor] {
			return nil, fmt.Errorf("повторился nextCursor")
		}
		seen[page.NextCursor] = true
		cursor = page.NextCursor
	}
}

func searchAll(client *http.Client, backendURL string) (time.Duration, error) {
	start := time.Now()
	cursor := ""
	seen := map[string]bool{}
	for {
		body, _, err := timedGet(client, unitsSearchURL(backendURL, cursor))
		finished := time.Now()
		if err != nil {
			return finished.Sub(start), err
		}
		var page unitPage
		if err := json.Unmarshal(body, &page); err != nil {
			return finished.Sub(start), fmt.Errorf("разбор страницы поиска: %w", err)
		}
		if len(page.Items) == 0 {
			return finished.Sub(start), fmt.Errorf("поиск: пустой items")
		}
		if page.NextCursor == "" {
			return finished.Sub(start), nil
		}
		if seen[page.NextCursor] {
			return finished.Sub(start), fmt.Errorf("поиск: повторился nextCursor")
		}
		seen[page.NextCursor] = true
		cursor = page.NextCursor
	}
}

func nonEmptyTreeGet(client *http.Client, requestURL string) ([]byte, time.Duration, error) {
	body, elapsed, err := timedGet(client, requestURL)
	if err != nil {
		return body, elapsed, err
	}
	var page treePage
	if err := json.Unmarshal(body, &page); err != nil {
		return body, elapsed, fmt.Errorf("разбор страницы дерева: %w", err)
	}
	if len(page.Items) == 0 {
		return body, elapsed, fmt.Errorf("пустой items")
	}
	return body, elapsed, nil
}

func nonEmptyUnitsGet(client *http.Client, requestURL string) ([]byte, time.Duration, error) {
	body, elapsed, err := timedGet(client, requestURL)
	if err != nil {
		return body, elapsed, err
	}
	var page unitPage
	if err := json.Unmarshal(body, &page); err != nil {
		return body, elapsed, fmt.Errorf("разбор страницы поиска: %w", err)
	}
	if len(page.Items) == 0 {
		return body, elapsed, fmt.Errorf("пустой items")
	}
	return body, elapsed, nil
}

func warmScenarioRPC(client *http.Client, controlURL string, sc scenario) (int, error) {
	resetURL := strings.TrimRight(controlURL, "/") + "/control/calls/reset"
	if _, _, err := timedRequest(client, http.MethodPost, resetURL); err != nil {
		return 0, fmt.Errorf("сброс счётчиков: %w", err)
	}
	if _, err := sc.run(); err != nil {
		return 0, fmt.Errorf("прогретый запрос: %w", err)
	}
	return rpcCalls(client, controlURL, "")
}

func warmOperationRPC(client *http.Client, controlURL, requestURL string) (int, error) {
	resetURL := strings.TrimRight(controlURL, "/") + "/control/calls/reset"
	if _, _, err := timedRequest(client, http.MethodPost, resetURL); err != nil {
		return 0, fmt.Errorf("сброс счётчиков: %w", err)
	}
	if _, _, err := timedGet(client, requestURL); err != nil {
		return 0, fmt.Errorf("прогретый запрос: %w", err)
	}
	return rpcCalls(client, controlURL, "")
}

func rpcCalls(client *http.Client, controlURL, excludeMethod string) (int, error) {
	body, _, err := timedGet(client, strings.TrimRight(controlURL, "/")+"/control/calls")
	if err != nil {
		return 0, fmt.Errorf("чтение счётчиков: %w", err)
	}
	var calls map[string]int
	if err := json.Unmarshal(body, &calls); err != nil {
		return 0, fmt.Errorf("разбор счётчиков: %w", err)
	}
	total := 0
	for method, count := range calls {
		if method != excludeMethod {
			total += count
		}
	}
	return total, nil
}

func treeURL(backendURL, layout, parentID string) string {
	return unitsURL(backendURL+`/tree/children`, url.Values{
		"layout": {layout}, "parentId": {parentID},
	})
}

func pathsURL(backendURL, ids string) string {
	return unitsURL(backendURL+"/tree/paths", url.Values{"layout": {"folders"}, "ids": {ids}})
}

func unitsSearchURL(backendURL, cursor string) string {
	return unitsURL(backendURL+"/units", url.Values{"q": {"1"}, "cursor": {cursor}})
}

func unitsURL(base string, query url.Values) string {
	for key, values := range query {
		if len(values) == 1 && values[0] == "" {
			delete(query, key)
		}
	}
	return strings.TrimRight(base, "/") + "?" + query.Encode()
}

func batchCameraIDs(ids []string, count int) []string {
	if len(ids) == 0 {
		return nil
	}
	result := make([]string, count)
	for i := range result {
		result[i] = ids[i%len(ids)]
	}
	return result
}

func firstID(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	return ids[0]
}

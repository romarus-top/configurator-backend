package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func TestRunScalePrintsGoalRows(t *testing.T) {
	output := captureScaleOutput(t, func() {
		if err := runScale(200, 20, scaleOptions{users: 2}); err != nil {
			t.Fatal(err)
		}
	})
	for _, want := range []string{
		"| Замер | Значение | Единицы | Цель | Итог |",
		"Пачка 2 500 событий связи (узлы 1 % без связи)",
		"Точечная правка камеры (Patch), медиана 100",
		"Точечная правка хранилища со 100 привязками (Patch), медиана 100",
		"Память 2 пользователей через Cache",
		"Событие → Change на поддельном NGP, правка камеры",
		"— (режим -load)",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("в выводе нет %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "Загрузка снимка через поддельный NGP") || strings.Contains(output, "Время до готовности после старта") {
		t.Errorf("без -load есть строки загрузки:\n%s", output)
	}
}

func TestRunScaleLoadMode(t *testing.T) {
	output := captureScaleOutput(t, func() {
		if err := runScale(100, 5, scaleOptions{load: true, users: 2}); err != nil {
			t.Fatal(err)
		}
	})
	for _, want := range []string{
		"Загрузка снимка через поддельный NGP", "Время до готовности после старта",
		"Событие → Change на поддельном NGP, правка камеры, медиана 5",
		"Событие → Change на поддельном NGP, создание камеры",
		"Событие → Change на поддельном NGP, правка хранилища",
		"Событие → Change на поддельном NGP, правка детектора",
		"Событие → Change на поддельном NGP, состав папки",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("в выводе нет %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "Память одного индекса") {
		t.Errorf("в -load есть лишние строки:\n%s", output)
	}
}

func TestLimitedMedianStopsAtDeadline(t *testing.T) {
	start := time.Now()
	result := limitedMedian(10, 20*time.Millisecond, func() time.Duration {
		time.Sleep(15 * time.Millisecond)
		return 15 * time.Millisecond
	})
	if result.completed >= result.total || !strings.Contains(result.value, "> 20") {
		t.Fatalf("неожиданный итог: %+v", result)
	}
	if time.Since(start) > 100*time.Millisecond {
		t.Fatal("предел не остановил замер")
	}
}

func captureScaleOutput(t *testing.T, run func()) string {
	t.Helper()
	old := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = writer
	done := make(chan string)
	go func() {
		var output bytes.Buffer
		_, _ = io.Copy(&output, reader)
		done <- output.String()
	}()
	run()
	_ = writer.Close()
	os.Stdout = old
	output := <-done
	_ = reader.Close()
	return output
}

func TestGeneratedDatasetLoadsAndBuilds(t *testing.T) {
	const cameras, nodes = 100, 5
	fixture, snapshot := generateDataset(cameras, nodes)
	store, err := fakengp.LoadFixture(fixture, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := fakengp.New(fakengp.Options{Password: "secret"})
	if err := server.Load(store); err != nil {
		t.Fatal(err)
	}
	dialBuf, stop := fakengp.ServeBufconn(server)
	defer stop()
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return dialBuf(ctx, "bufnet")
		}))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	session, err := conn.Authenticate(t.Context(), "root", "secret")
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := index.Load(ngp.WithToken(t.Context(), session.Token), conn)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Cameras) != cameras || len(loaded.Nodes) != nodes {
		t.Fatalf("снимок NGP: камер %d, узлов %d; ожидали %d и %d", len(loaded.Cameras), len(loaded.Nodes), cameras, nodes)
	}
	idx, err := index.Build(loaded)
	if err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[string]int{"camera": cameras, "server": nodes} {
		got, cursor := 0, ""
		for {
			page, err := idx.List(index.Filter{Kinds: []string{kind}}, cursor, 1000)
			if err != nil {
				t.Fatal(err)
			}
			got += len(page.Items)
			if page.NextCursor == "" {
				break
			}
			cursor = page.NextCursor
		}
		if got != want {
			t.Errorf("вид %s: всего %d, ожидали %d", kind, got, want)
		}
	}
	if len(snapshot.Cameras) != cameras || len(snapshot.Nodes) != nodes {
		t.Fatalf("прямой снимок: камер %d, узлов %d", len(snapshot.Cameras), len(snapshot.Nodes))
	}
}

func TestWriteHeapProfile(t *testing.T) {
	path := t.TempDir() + "/heap.pprof"
	if err := writeHeapProfile(path); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 {
		t.Fatalf("heap-профиль: info=%v err=%v", info, err)
	}
}

// ФВ-7: режим -visibility даёт строки порогов раздела 5 плана ФВ-1 без ошибок.
func TestVisibilityMode(t *testing.T) {
	fixture, _ := generateDataset(100, 5)
	results := visibilityMeasurements(fixture)
	names := make([]string, 0, len(results))
	for _, r := range results {
		names = append(names, r.name)
		if strings.HasPrefix(r.value, "ошибка") {
			t.Errorf("%s: %s", r.name, r.value)
		}
	}
	joined := strings.Join(names, "\n")
	for _, want := range []string{"первое чтение набора", "второй пользователь", "короткий путь", "Visible 1 000 камер"} {
		if !strings.Contains(joined, want) {
			t.Errorf("нет строки %q:\n%s", want, joined)
		}
	}
}

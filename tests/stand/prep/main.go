// Подготовка стенда этапа С (С-ПОДГ): создаёт объекты в NGP адаптером бакенда internal/ngp
// напрямую, без операций и SharedKV. Пароли берёт из deploy/stand.env и не печатает.
//
//	go run ./tests/stand/prep -camera "Главный вход" -node Node1 -id 1
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/romarus-top/configurator-backend/internal/ngp"
)

func readEnv(path string) map[string]string {
	f, err := os.Open(path)
	if err != nil {
		fail("чтение %s: %v", path, err)
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			out[k] = v
		}
	}
	return out
}

func fail(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(1)
}

func main() {
	camera := flag.String("camera", "", "имя новой виртуальной камеры (Virtual/Virtual)")
	node := flag.String("node", "Node1", "узел NGP для камеры")
	id := flag.String("id", "", "номер устройства display_id")
	enabled := flag.Bool("enabled", true, "камера включена")
	flag.Parse()
	if *camera == "" || *id == "" {
		fail("нужны -camera и -id")
	}
	creds := readEnv("deploy/stand.env")
	nodes := readEnv("deploy/stand-nodes.env")
	conn, err := ngp.Dial(ngp.Config{
		Addr: nodes["CONFIGURATOR_NGP_ADDR"], ServerName: nodes["CONFIGURATOR_NGP_SERVER_NAME"],
		CAFile: nodes["CONFIGURATOR_NGP_CA_FILE"], CallTimeout: 30 * time.Second,
	})
	if err != nil {
		fail("подключение: %v", err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	session, err := conn.Authenticate(ctx, creds["CONFIGURATOR_DEV_NGP_USER"], creds["CONFIGURATOR_DEV_NGP_PASSWORD"])
	if err != nil {
		fail("вход: %v", err)
	}
	ctx = ngp.WithToken(ctx, session.Token)
	// Свойства — как у шага создания камеры бакенда (internal/opstep/creation.go:337-350).
	// Учётка камеры — значения по умолчанию модели Virtual из каталога NGP (DevicesCatalog).
	props := map[string]any{
		"vendor": "Virtual", "model": "Virtual", "display_id": *id, "display_name": *camera,
		"address": "127.0.0.1", "port": int32(80), "user": "root", "password": "root", "enabled": *enabled,
	}
	uid, result, err := conn.AddDevice(ctx, *node, props)
	if err != nil {
		fail("AddDevice: %v", err)
	}
	fmt.Printf("камера %q на %s: uid=%s failed=%v\n", *camera, *node, uid, result.Failed)
}

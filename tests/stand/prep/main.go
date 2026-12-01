// Подготовка стенда этапа С (С-ПОДГ): создаёт объекты в NGP адаптером бакенда internal/ngp
// напрямую, без операций и SharedKV. Пароли берёт из deploy/stand.env и не печатает.
//
//	go run ./tests/stand/prep -camera "Главный вход" -node Node1 -id 1
//	go run ./tests/stand/prep -folder "Папка A" -members "Главный вход,Камера 2,Камера 3"
//	go run ./tests/stand/prep -detector MotionDetection -channel hosts/Node1/DeviceIpint.1/VideoChannel.0 -name "Детектор движения"
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"configurator-backend/internal/ngp"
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
	camera := flag.String("camera", "", "имя новой виртуальной камеры вендора Virtual (модель — -model)")
	node := flag.String("node", "Node1", "узел NGP для камеры")
	id := flag.String("id", "", "номер устройства display_id")
	model := flag.String("model", "Virtual", "модель вендора Virtual для -camera (например, TestDevice: Ipint.Virtual.rep:505-541)")
	enabled := flag.Bool("enabled", true, "камера включена")
	detector := flag.String("detector", "", "значение detector нового AVDetector (перечисление factory видеоканала, probe -factory)")
	channel := flag.String("channel", "", "uid видеоканала для -detector")
	name := flag.String("name", "", "display_name для -detector")
	folder := flag.String("folder", "", "имя корневой папки (группы NGP); существующая с тем же именем переиспользуется. NGP кладёт её под группу домена")
	removeFolder := flag.String("remove-folder", "", "ЗАПИСЬ: удалить папку (группу NGP) по GUID")
	members := flag.String("members", "", "имена камер для -folder через запятую")
	uidCheck := flag.Bool("uid-check", false, "ЗАПИСЬ (П-С-5): создать, удалить и снова создать пробные устройство, хранилище, папку и детектор; сверить uid; пробные объекты удаляются")
	dump := flag.Bool("dump", false, "только чтение: дерево узлов домена с uid, типом, номером и ключевыми свойствами")
	disks := flag.String("disks", "", "только чтение: блочные устройства узла, как их видит бакенд (ListDisks)")
	streams := flag.Bool("streams", false, "только чтение: потоки каналов камер из tests/stand/desired.json — folder (путь к видеоролику Virtual), resolution, fps; печатает streams для desired.json")
	flag.Parse()
	if *removeFolder != "" || *uidCheck || *dump || *disks != "" || *streams {
		// проверка ниже не нужна
	} else if *folder != "" {
		if *members == "" {
			fail("для -folder нужен -members")
		}
	} else if *detector != "" {
		if *channel == "" || *name == "" {
			fail("для -detector нужны -channel и -name")
		}
	} else if *camera == "" || *id == "" {
		fail("нужны -camera и -id либо -detector")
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
	if *removeFolder != "" {
		if err := conn.ChangeGroups(ctx, nil, []ngp.Group{{UID: *removeFolder}}); err != nil {
			fail("ChangeGroups: %v", err)
		}
		fmt.Printf("папка %s удалена\n", *removeFolder)
		return
	}
	if *uidCheck {
		checkUIDs(ctx, conn)
		return
	}
	if *dump {
		dumpTree(ctx, conn, []string{"root"}, 0)
		cameras, err := conn.ListCameras(ctx, 100)
		if err != nil {
			fail("ListCameras: %v", err)
		}
		for _, c := range cameras {
			fmt.Printf("камера %q %s группы=%v\n", c.DisplayName, c.AccessPoint, c.GroupIDs)
		}
		return
	}
	if *streams {
		dumpStreams(ctx, conn)
		return
	}
	if *disks != "" {
		list, err := conn.ListDisks(ctx, *disks)
		if err != nil {
			fail("ListDisks: %v", err)
		}
		for _, d := range list {
			fmt.Printf("%s\t%s\t%s\t%s\t%d\n", d.Path, d.Name, d.Type, d.Permissions, d.SizeBytes)
		}
		return
	}
	if *folder != "" {
		prepFolder(ctx, conn, *folder, strings.Split(*members, ","))
		return
	}
	if *detector != "" {
		// Как шаг создания детектора бакенда (internal/opstep/detector.go): AVDetector под видеоканалом.
		// NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:1995-2004 — родитель VideoChannel.
		result, err := conn.ChangeConfig(ctx, []ngp.UnitAdd{{
			ParentUID: *channel, Type: "AVDetector",
			Props: map[string]any{"detector": *detector, "display_name": *name},
		}}, nil, nil)
		if err != nil {
			fail("ChangeConfig: %v", err)
		}
		fmt.Printf("детектор %q (%s) под %s: added=%v failed=%v\n", *name, *detector, *channel, result.Added, result.Failed)
		return
	}
	// Свойства — как у шага создания камеры бакенда (internal/opstep/creation.go:337-350).
	// Учётка камеры — значения по умолчанию модели Virtual из каталога NGP (DevicesCatalog).
	props := map[string]any{
		"vendor": "Virtual", "model": *model, "display_id": *id, "display_name": *camera,
		"address": "127.0.0.1", "port": int32(80), "user": "root", "password": "root", "enabled": *enabled,
	}
	uid, result, err := conn.AddDevice(ctx, *node, props)
	if err != nil {
		fail("AddDevice: %v", err)
	}
	fmt.Printf("камера %q на %s: uid=%s failed=%v\n", *camera, *node, uid, result.Failed)
}

func newGUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		fail("GUID: %v", err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// prepFolder создаёт корневую группу с клиентским GUID, как шаг создания папки бакенда
// (internal/opstep/creation.go:261), и добавляет в неё камеры по точке доступа видеоканала
// (internal/opstep/camera.go:331).
func prepFolder(ctx context.Context, conn *ngp.Conn, name string, members []string) {
	groups, err := conn.ListGroups(ctx)
	if err != nil {
		fail("ListGroups: %v", err)
	}
	id := ""
	for _, g := range groups {
		if g.Name == name && id == "" {
			id = g.UID
		}
	}
	if id == "" {
		id = newGUID()
		if err := conn.ChangeGroups(ctx, []ngp.Group{{UID: id, Name: name}}, nil); err != nil {
			fail("ChangeGroups: %v", err)
		}
		fmt.Printf("папка %q создана: %s\n", name, id)
	} else {
		fmt.Printf("папка %q уже есть: %s\n", name, id)
	}
	cameras, err := conn.ListCameras(ctx, 100)
	if err != nil {
		fail("ListCameras: %v", err)
	}
	byName := map[string]string{}
	for _, c := range cameras {
		byName[c.DisplayName] = c.AccessPoint
	}
	for _, m := range members {
		ap, ok := byName[strings.TrimSpace(m)]
		if !ok {
			fail("камера %q не найдена", m)
		}
		failed, err := conn.SetMembership(ctx, ap, []string{id}, nil)
		if err != nil {
			fail("SetMembership %s: %v", ap, err)
		}
		fmt.Printf("  %q (%s): failed=%v\n", strings.TrimSpace(m), ap, failed)
	}
}

var dumpProps = []string{"enabled", "vendor", "model", "color", "volume_id", "path", "detector", "archiveBinding", "display_id"}

// dumpTree обходит дерево ListUnitsStream: дети без свойств (Stripped) читаются отдельным запросом.
func dumpTree(ctx context.Context, conn *ngp.Conn, uids []string, depth int) {
	units, _, _, err := conn.ListUnitsStream(ctx, uids, 0)
	if err != nil {
		fail("ListUnitsStream %v: %v", uids, err)
	}
	for _, u := range units {
		line := fmt.Sprintf("%s%s [%s] %q id=%s", strings.Repeat("  ", depth), u.UID, u.Type, u.DisplayName, u.DisplayID)
		for _, k := range dumpProps {
			if v, ok := u.Properties[k]; ok {
				line += fmt.Sprintf(" %s=%v", k, v)
			}
		}
		if u.AccessPoint != "" {
			line += " ap=" + u.AccessPoint
		}
		fmt.Println(line)
		if depth > 6 {
			continue
		}
		for _, c := range u.Children {
			switch c.Type {
			case "Domain", "Server", "DeviceIpint", "VideoChannel", "MultimediaStorage", "ArchiveVolume", "AVDetector", "Node", "":
				dumpTree(ctx, conn, []string{c.UID}, depth+1)
			}
		}
	}
}

func removeUnit(ctx context.Context, conn *ngp.Conn, uid, unitType string) {
	r, err := conn.ChangeConfig(ctx, nil, nil, []ngp.UnitRemove{{UID: uid, Type: unitType}})
	if err != nil || len(r.Failed) > 0 {
		fail("удаление %s: err=%v failed=%v", uid, err, r.Failed)
	}
}

func verdict(first, second string) string {
	if first == second {
		return "uid совпал"
	}
	return "uid ИЗМЕНИЛСЯ"
}

// checkUIDs — П-С-5 на пробных объектах; объекты набора (desired.json) не трогает.
// Ожидание по коду NGP — docs/dev-notes/ngp-ответы-стенд-с.md, раздел 4 (Н-82).
func checkUIDs(ctx context.Context, conn *ngp.Conn) {
	device := map[string]any{
		"vendor": "Virtual", "model": "Virtual", "display_id": "77", "display_name": "Проба С-UID",
		"address": "127.0.0.1", "port": int32(80), "user": "root", "password": "root", "enabled": false,
	}
	var uids [2]string
	for i := range uids {
		uid, r, err := conn.AddDevice(ctx, "Node1", device)
		if err != nil || len(r.Failed) > 0 {
			fail("AddDevice: err=%v failed=%v", err, r.Failed)
		}
		uids[i] = uid
		removeUnit(ctx, conn, uid, "DeviceIpint")
	}
	fmt.Printf("устройство display_id=77: %s → %s: %s\n", uids[0], uids[1], verdict(uids[0], uids[1]))

	storage := map[string]any{"color": "ProbeUid", "display_name": "Проба С-UID", "storage_type": "block", "day_depth": int32(1)}
	for i := range uids {
		uid, r, err := conn.AddStorage(ctx, "Node1", storage)
		if err != nil || len(r.Failed) > 0 {
			fail("AddStorage: err=%v failed=%v", err, r.Failed)
		}
		uids[i] = uid
		removeUnit(ctx, conn, uid, "MultimediaStorage")
	}
	fmt.Printf("хранилище color=ProbeUid: %s → %s: %s\n", uids[0], uids[1], verdict(uids[0], uids[1]))

	channel := "hosts/Node1/DeviceIpint.2/VideoChannel.0"
	for i := range uids {
		r, err := conn.ChangeConfig(ctx, []ngp.UnitAdd{{ParentUID: channel, Type: "AVDetector",
			Props: map[string]any{"detector": "MotionDetection", "display_name": "Проба С-UID"}}}, nil, nil)
		if err != nil || len(r.Failed) > 0 || len(r.Added) != 1 {
			fail("AVDetector: err=%v failed=%v added=%v", err, r.Failed, r.Added)
		}
		uids[i] = r.Added[0].UID
		removeUnit(ctx, conn, uids[i], "AVDetector")
	}
	fmt.Printf("детектор MotionDetection под %s: %s → %s: %s\n", channel, uids[0], uids[1], verdict(uids[0], uids[1]))

	guid := newGUID()
	member := "hosts/Node1/DeviceIpint.2/SourceEndpoint.video:0:0"
	group := ngp.Group{UID: guid, Name: "Проба С-UID"}
	if err := conn.ChangeGroups(ctx, []ngp.Group{group}, nil); err != nil {
		fail("ChangeGroups: %v", err)
	}
	if _, err := conn.SetMembership(ctx, member, []string{guid}, nil); err != nil {
		fail("SetMembership: %v", err)
	}
	if err := conn.ChangeGroups(ctx, nil, []ngp.Group{group}); err != nil {
		fail("удаление папки: %v", err)
	}
	if err := conn.ChangeGroups(ctx, []ngp.Group{group}, nil); err != nil {
		fail("повторное ChangeGroups: %v", err)
	}
	groups, err := conn.ListGroups(ctx)
	if err != nil {
		fail("ListGroups: %v", err)
	}
	found := false
	for _, g := range groups {
		found = found || g.UID == guid
	}
	members, err := conn.ListCamerasByGroups(ctx, []string{guid}, 100)
	if err != nil {
		fail("ListCamerasByGroups: %v", err)
	}
	fmt.Printf("папка GUID %s: после пересоздания найдена=%v, членов %d (до удаления было 1)\n", guid, found, len(members))
	if err := conn.ChangeGroups(ctx, nil, []ngp.Group{group}); err != nil {
		fail("удаление пробной папки: %v", err)
	}
}

// dumpStreams печатает потоки каналов камер желаемого состояния: folder — путь к видеоролику камеры
// Virtual (/opt/AxxonSoft/Ipint.DriverPack/3.0.0/Ipint.Virtual.rep:316-317), и строку streams для desired.json.
func dumpStreams(ctx context.Context, conn *ngp.Conn) {
	var desired struct {
		Devices []struct {
			DisplayID string `json:"displayId"`
			Channel   string `json:"channel"`
		} `json:"devices"`
	}
	b, err := os.ReadFile("tests/stand/desired.json")
	if err != nil || json.Unmarshal(b, &desired) != nil {
		fail("tests/stand/desired.json: %v", err)
	}
	for _, d := range desired.Devices {
		units, _, _, err := conn.ListUnitsStream(ctx, []string{d.Channel}, 5)
		if err != nil || len(units) != 1 {
			fmt.Printf("камера %s: канал %s не прочитан: %v\n", d.DisplayID, d.Channel, err)
			continue
		}
		var out []map[string]any
		for _, child := range units[0].Children {
			if child.Type != "Streaming" {
				continue
			}
			fmt.Printf("камера %s %s: folder=%q resolution=%v fps=%v\n", d.DisplayID, child.UID,
				child.Properties["folder"], child.Properties["resolution"], child.Properties["fps"])
			out = append(out, map[string]any{"res": child.Properties["resolution"], "fps": child.Properties["fps"], "folder": child.Properties["folder"]})
		}
		js, _ := json.Marshal(out)
		fmt.Printf("камера %s streams: %s\n", d.DisplayID, js)
	}
}

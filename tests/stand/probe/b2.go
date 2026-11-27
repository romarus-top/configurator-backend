package main

// Волна Б2с, остаток Б2-2 (docs/dev-notes/стенд-проверки-находки.md): что NGP отвечает на добавление и
// удаление хранилища и тома под учёткой u1 без FEATURE_ACCESS_ARCHIVES_SETUP. ЗАПИСЬ: администратор создаёт
// на Node1 пробное хранилище T2b2x<метка> с block-томом /mnt/diskd/t2-b2-<метка>.afs без форматирования,
// затем u1 пробует добавить хранилище (с force_add_units и без), добавить том, удалить том и хранилище.
// После каждой попытки администратор читает хранилище. В конце администратор удаляет пробные объекты;
// файлы t2-* и хранилища T2* оставшиеся после обрыва убирает -z1 -z1-phases volrm. Желаемые хранилища
// стенда (AliceBlue, AntiqueWhite) проба не трогает. Печатаются uid, коды и тексты отказов, не пароли.
// Случаи 6–9 — смешанный запрос администратора с объектом без конфигуратора (Б2-2, отказ узла целиком).

import (
	"fmt"
	"strings"
	"time"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	securitypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/security"
	"google.golang.org/protobuf/types/known/emptypb"
)

func probeB2(nodes, creds map[string]string) {
	n := r2Dial(nodes, creds, "Node1")
	defer n.close()
	if n.u1 == "" {
		fail("нет входа u1: CONFIGURATOR_STAND_NARROW_NGP_* в deploy/stand.env")
	}
	tag := time.Now().Format("150405")
	fmt.Printf("== -b2 %s; метка %s\n", time.Now().Format(time.RFC3339), tag)
	cfg := configpb.NewConfigurationServiceClient(n.cc)
	sec := securitypb.NewSecurityServiceClient(n.cc)

	for _, who := range []string{"admin", "u1"} {
		c, cancel := n.ctx(who)
		resp, err := sec.ListUserGlobalPermissions(c, &emptypb.Empty{})
		cancel()
		if err != nil {
			fmt.Printf("права %s: ошибка %s\n", who, r1Err(err))
			continue
		}
		fmt.Printf("права %s: %s\n", who, z1JSON(resp))
	}

	change := func(who, label string, req *configpb.ChangeConfigRequest) *configpb.ChangeConfigResponse {
		c, cancel := n.ctx(who)
		defer cancel()
		t0 := time.Now()
		resp, err := cfg.ChangeConfig(c, req)
		took := time.Since(t0).Round(time.Millisecond)
		if err != nil {
			fmt.Printf("\n[%s] %s: ошибка %s (%v)\n", who, label, r1Err(err), took)
			return &configpb.ChangeConfigResponse{}
		}
		fmt.Printf("\n[%s] %s (%v): %s\n", who, label, took, z1JSON(resp))
		return resp
	}
	storageProps := func(color string) []*configpb.Property {
		return []*configpb.Property{
			t1S("color", color), t1S("display_name", "Б2 "+color), t1S("storage_type", "block"),
			{Id: "day_depth", Value: &configpb.Property_ValueInt32{ValueInt32: 30}},
		}
	}
	volumeProps := func(path string) []*configpb.Property {
		return []*configpb.Property{
			t1S("volume_type", "block", t1G("connection_params", t1S("path", path))), t1U("volume_size", t1GiB), t1B("format", false),
		}
	}
	addStorage := func(who, label, color string, force bool) *configpb.ChangeConfigResponse {
		return change(who, label, &configpb.ChangeConfigRequest{ForceAddUnits: force, Added: []*configpb.Unit{{
			Uid: "hosts/Node1", Type: "Node", Units: []*configpb.Unit{{Type: "MultimediaStorage", Properties: storageProps(color)}},
		}}})
	}
	addVolume := func(who, label, storage, path string) *configpb.ChangeConfigResponse {
		return change(who, label, &configpb.ChangeConfigRequest{ForceAddUnits: true, Added: []*configpb.Unit{{
			Uid: storage, Type: "MultimediaStorage", Units: []*configpb.Unit{{Type: "ArchiveVolume", Properties: volumeProps(path)}},
		}}})
	}
	remove := func(who, label string, units ...*configpb.Unit) *configpb.ChangeConfigResponse {
		return change(who, label, &configpb.ChangeConfigRequest{Removed: units})
	}
	show := func(label, storage string) {
		c, cancel := n.ctx("admin")
		defer cancel()
		resp, err := cfg.ListUnits(c, &configpb.ListUnitsRequest{UnitUids: []string{storage}})
		if err != nil {
			fmt.Printf("  администратор, %s: ошибка %s\n", label, r1Err(err))
			return
		}
		var kids []string
		for _, u := range resp.GetUnits() {
			for _, child := range u.GetUnits() {
				kids = append(kids, child.GetType()+" "+child.GetUid())
			}
		}
		var names []string
		for _, u := range resp.GetUnits() {
			names = append(names, fmt.Sprintf("%q", u.GetDisplayName()))
		}
		fmt.Printf("  администратор, %s: units=%d not_found=%v имя=%v дети=%v\n", label, len(resp.GetUnits()), resp.GetNotFoundObjects(), names, kids)
	}
	// Хранилище, которое u1 неожиданно смогла создать, удаляет администратор.
	cleanupAdded := func(resp *configpb.ChangeConfigResponse) {
		for _, uid := range resp.GetAdded() {
			if strings.Contains(uid, "/MultimediaStorage.T2") {
				remove("admin", "уборка неожиданно созданного "+uid, &configpb.Unit{Uid: uid, Type: "MultimediaStorage"})
			}
		}
	}

	storage := ""
	if r := addStorage("admin", "подготовка: пробное хранилище", "T2b2x"+tag, true); len(r.GetAdded()) == 1 {
		storage = r.GetAdded()[0]
	}
	if storage == "" {
		fail("пробное хранилище не создано")
	}
	volume := ""
	if r := addVolume("admin", "подготовка: пробный том", storage, "/mnt/diskd/t2-b2-"+tag+".afs"); len(r.GetAdded()) == 1 {
		volume = r.GetAdded()[0]
	}
	if volume == "" {
		remove("admin", "уборка: хранилище", &configpb.Unit{Uid: storage, Type: "MultimediaStorage"})
		fail("пробный том не создан")
	}
	time.Sleep(2 * time.Second)
	show("после подготовки", storage)

	cleanupAdded(addStorage("u1", "1 добавить хранилище, force_add_units=true", "T2b2u"+tag, true))
	cleanupAdded(addStorage("u1", "2 добавить хранилище, force_add_units=false", "T2b2v"+tag, false))
	r := addVolume("u1", "3 добавить том", storage, "/mnt/diskd/t2-b2u-"+tag+".afs")
	show("после 3", storage)
	for _, uid := range r.GetAdded() {
		remove("admin", "уборка неожиданно созданного тома", &configpb.Unit{Uid: uid, Type: "ArchiveVolume"})
	}
	remove("u1", "4 удалить том", &configpb.Unit{Uid: volume, Type: "ArchiveVolume"})
	show("после 4", storage)
	remove("u1", "5 удалить хранилище", &configpb.Unit{Uid: storage, Type: "MultimediaStorage"})
	show("после 5", storage)

	// Б2-2, смешанный запрос (6–8): объект без конфигуратора в changed или removed — исключение при
	// планировании (../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2810-2814, :2850-2855), и разветвитель
	// отказывает всем added/changed/removed узла (:146-174). Права тут ни при чём — механизм тот же, что у u1
	// без права архивов, поэтому запросы шлёт администратор, а права роли u1 проба не меняет.
	bogus := &configpb.Unit{Uid: "hosts/Node1/B2NoConfigurator.1", Type: "B2NoConfigurator"}
	rename := func(name string) *configpb.Unit {
		return &configpb.Unit{Uid: storage, Type: "MultimediaStorage", Properties: []*configpb.Property{t1S("display_name", name)}}
	}
	change("admin", "6 changed: имя хранилища + removed: объект без конфигуратора",
		&configpb.ChangeConfigRequest{Changed: []*configpb.Unit{rename("Б2 смешанный 6")}, Removed: []*configpb.Unit{bogus}})
	show("после 6", storage)
	// changed без свойств, детей и шаблонов NGP отбрасывает до планирования (ConfigurationService.cpp:252-267),
	// поэтому у объекта без конфигуратора в changed есть свойство.
	bogusChanged := &configpb.Unit{Uid: bogus.Uid, Type: bogus.Type, Properties: []*configpb.Property{t1S("display_name", "Б2")}}
	change("admin", "7 changed: имя хранилища + changed: объект без конфигуратора",
		&configpb.ChangeConfigRequest{Changed: []*configpb.Unit{rename("Б2 смешанный 7"), bogusChanged}})
	show("после 7", storage)
	change("admin", "8 added: том + removed: объект без конфигуратора", &configpb.ChangeConfigRequest{ForceAddUnits: true,
		Added: []*configpb.Unit{{Uid: storage, Type: "MultimediaStorage", Units: []*configpb.Unit{{
			Type: "ArchiveVolume", Properties: volumeProps("/mnt/diskd/t2-b2m-" + tag + ".afs")}}}},
		Removed: []*configpb.Unit{bogus}})
	show("после 8", storage)
	change("admin", "9 контроль: только имя хранилища", &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{rename("Б2 контроль 9")}})
	show("после 9", storage)

	// Как phaseVolRm (t1.go): хранилище с remove_file и erase_volume_data удаляет и файл тома.
	remove("admin", "уборка: хранилище с файлом тома", &configpb.Unit{Uid: storage, Type: "MultimediaStorage",
		Properties: []*configpb.Property{t1B("remove_file", true), t1B("erase_volume_data", true)}})
	show("после уборки", storage)
	fmt.Println("\nостатки T2*, t2-* после обрыва убирает: go run ./tests/stand/probe -z1 -z1-phases volrm")
}

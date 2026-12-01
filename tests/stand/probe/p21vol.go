package main

// UNVERIFIED: ответы живого NGP на подключение, AES и удаление здесь не запускались; их зафиксирует стендовый прогон.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	archivepb "configurator-backend/gen/ngp/axxonsoft/bl/archive"
	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	"configurator-backend/internal/ngp"
)

var p21VolPhaseOrder = []string{"vol21attach", "vol21dir", "vol21aes", "vol21keep", "vol21label", "vol21rm"}

func p21VolPhaseSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, ph := range strings.Split(s, ",") {
		ph = strings.TrimSpace(ph)
		for _, known := range p21VolPhaseOrder {
			if ph == known {
				out[ph] = true
			}
		}
	}
	return out
}

// p21VolProps создаёт новый том при format=true и подключает существующий при format=false.
func p21VolProps(volumeType, path string, size uint64, format bool, label, aesKey string) map[string]any {
	if !format {
		size = 0
	}
	props := ngp.VolumeProps(volumeType, path, size)
	props["format"] = format
	if volumeType == "object" {
		nested := props["volume_type"].(ngp.Nested)
		nested.Props["label"] = label
		props["volume_type"] = nested
	}
	if aesKey != "" {
		props["aes_key_hex"] = aesKey
	}
	return props
}

// p21VolRemoveUnit: keepFiles=true — без флагов; keepFiles=false — оба известных NGP флага.
func p21VolRemoveUnit(uid, typ string, keepFiles bool) *configpb.Unit {
	u := &configpb.Unit{Uid: uid, Type: typ}
	if !keepFiles {
		u.Properties = []*configpb.Property{t1B("remove_file", true), t1B("erase_volume_data", true)}
	}
	return u
}

// p21VolMine ограничивает уборку корневыми пробными хранилищами T21v* на Node1.
func p21VolMine(uid string) bool {
	const prefix = "hosts/Node1/MultimediaStorage.T21v"
	return strings.HasPrefix(uid, prefix) && !strings.Contains(uid[len(prefix):], "/")
}

func (z *z1Probe) phaseVol21(ph, tag string) {
	switch ph {
	case "vol21attach":
		z.phaseVol21Attach(tag)
	case "vol21dir":
		z.phaseVol21Dir(tag)
	case "vol21aes":
		z.phaseVol21AES(tag)
	case "vol21keep":
		z.phaseVol21Keep(tag)
	case "vol21label":
		z.phaseVol21Label(tag)
	case "vol21rm":
		z.phaseVol21Rm()
	}
}

func (z *z1Probe) vol21Storage(letter, tag, typ string) string {
	name := "T21v" + letter + tag
	return z.add(z.n1, "vol21: создать "+name+" "+typ, "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": name, "display_name": name, "storage_type": typ})
}

func (z *z1Probe) vol21Volume(label, storage, typ, path string, size uint64, format bool, volumeLabel, aesKey string) string {
	uid, res, err := z.n1.conn.AddVolume(z.t2Ctx(), storage, p21VolProps(typ, path, size, format, volumeLabel, aesKey))
	z.say("%s: AddVolume storage=%q type=%q path=%q size=%d format=%v: uid=%q failed=%+v gRPC %s",
		label, storage, typ, path, size, format, uid, res.Failed, grpcText(err))
	return uid
}

// vol21Remove вызывает ChangeConfig.removed напрямую и не считает ошибку gRPC успешным удалением.
func (z *z1Probe) vol21Remove(label, uid, typ string, keepFiles bool) bool {
	req := &configpb.ChangeConfigRequest{Removed: []*configpb.Unit{p21VolRemoveUnit(uid, typ, keepFiles)}}
	var resp *configpb.ChangeConfigResponse
	_, callErr := z.do(z.n1, label, func(c context.Context) (any, error) {
		r, err := configpb.NewConfigurationServiceClient(z.n1.cc).ChangeConfig(c, req)
		resp = r
		if err != nil {
			return fmt.Sprintf("ChangeConfig removed uid=%q type=%q keepFiles=%v: gRPC %s", uid, typ, keepFiles, grpcText(err)), err
		}
		return fmt.Sprintf("ChangeConfig removed uid=%q type=%q keepFiles=%v: gRPC OK response=%s", uid, typ, keepFiles, z1JSON(r)), nil
	})
	ok := callErr == nil && len(resp.GetFailed()) == 0
	z.say("%s: uid=%q keepFiles=%v итог ok=%v gRPC %s failed=%s", label, uid, keepFiles, ok, grpcText(callErr), z1JSON(resp))
	if ok {
		z.forget(uid)
	}
	return ok
}

func (z *z1Probe) vol21Bind(storage string) string {
	uid := z.add(z.n1, "vol21: привязка камеры 2 → "+storage, storage, "MultimediaStorage", "ArchiveContext",
		map[string]any{"camera_ref": volrecAP, "constant_recording": true})
	if uid == "" {
		uid = ngp.ArchiveContextUID(storage, volrecAP)
	}
	z.say("vol21: ArchiveContext storage=%q camera=%q constant_recording=true: uid=%q", storage, volrecAP, uid)
	return uid
}

func (z *z1Probe) vol21Unbind(storage, uid string) {
	if uid != "" {
		z.vol21Remove("vol21: отвязка камеры 2 от "+storage, uid, "ArchiveContext", true)
	}
	z.bindings21(z.n1, "vol21: камера 2 после отвязки от "+storage, volrecAP)
}

// vol21Record40 пишет камеру 2 во все перечисленные новые хранилища и обязательно снимает привязки.
func (z *z1Probe) vol21Record40(storages ...string) {
	contexts := make([]string, len(storages))
	for i, storage := range storages {
		contexts[i] = z.vol21Bind(storage)
	}
	z.say("vol21: постоянная запись камеры 2, ожидание 40 с")
	time.Sleep(40 * time.Second)
	for _, storage := range storages {
		z.recState("vol21: запись 40 с "+storage, storage)
	}
	for i, storage := range storages {
		z.vol21Unbind(storage, contexts[i])
	}
}

// vol21History читает старые интервалы через новую привязку камеры 2.
func (z *z1Probe) vol21History(storage string) {
	ctx := z.vol21Bind(storage)
	found := false
	// bindings21 кладёт в описание точку хранилища «<uid>/MultimediaStorage|…», а не uid.
	for _, wait := range []time.Duration{0, 10 * time.Second} {
		time.Sleep(wait)
		now := time.Now()
		for src, desc := range z.bindings21(z.n1, "vol21: источники новой привязки "+storage, volrecAP) {
			if !strings.HasPrefix(desc, storage+"/") {
				continue
			}
			found = true
			z.hist21(z.n1, fmt.Sprintf("vol21: старые интервалы после format=false %s (+%s)", storage, wait), src,
				ntpMs(now.Add(-time.Hour)), ntpMs(now.Add(time.Minute)), 100, archivepb.GetHistory2Request_SM_EXACT)
		}
	}
	if !found {
		z.say("vol21: источник камеры 2 для нового хранилища %s не найден", storage)
	}
	z.vol21Unbind(storage, ctx)
}

// vol21ProbeVolume не печатает сам AES-ключ: keyName описывает проверяемый случай.
func (z *z1Probe) vol21ProbeVolume(label, node, typ, path, aesKey, keyName string) *archivepb.ProbeVolumeResponse {
	c, cancel := z.n1.ctx()
	defer cancel()
	params := map[string]string{"path": path}
	if typ == "object" {
		params["schema"] = "file"
	}
	req := &archivepb.ProbeVolumeRequest{VolumeType: typ, ConnectionParams: params, AesKeyHex: aesKey, NodeName: node}
	t0 := time.Now()
	resp, err := archivepb.NewArchiveVolumeServiceClient(z.n1.cc).ProbeVolume(c, req)
	z.j.write(map[string]any{"kind": "probe_volume_21", "stream": "R", "label": label, "node": node,
		"volume_type": typ, "path": path, "key": keyName, "key_len": len(aesKey), "grpc": grpcText(err), "resp": z1JSON(resp)})
	if err != nil {
		z.say("%s: ProbeVolume node=%q type=%q path=%q key=%s: gRPC %s", label, node, typ, path, keyName, grpcText(err))
		return nil
	}
	z.say("%s: ProbeVolume node=%q type=%q path=%q key=%s (%d мс): gRPC OK status=%v error=%q label=%q create=%v capacity=%d used=%d details=%v",
		label, node, typ, path, keyName, time.Since(t0).Milliseconds(), resp.GetStatusCode(), resp.GetErrorDetails(), resp.GetLabel(),
		resp.GetCreateTime(), resp.GetCapacityBytes(), resp.GetUsedBytes(), resp.GetDetails())
	return resp
}

func (z *z1Probe) vol21ConfigState(label, storage string) {
	us, nf := z.tree(z.n1, label+": ListUnitsStream", []string{storage}, z1Mask5)
	if len(us) == 0 {
		z.say("%s: ListUnitsStream uid=%q: объектов=0 not_found=%v", label, storage, nf)
		return
	}
	for _, u := range us {
		var volumes []string
		for _, ch := range u.GetUnits() {
			if ch.GetType() == "ArchiveVolume" {
				volumes = append(volumes, ch.GetUid())
			}
		}
		z.say("%s: ListUnitsStream uid=%q type=%q volumes=%v not_found=%v", label, u.GetUid(), u.GetType(), volumes, nf)
	}
}

func (z *z1Probe) vol21DiskState(label string, paths ...string) {
	for _, path := range paths {
		z.say("%s: os.Stat %q: %s", label, path, t1Stat(path))
	}
}

// phaseVol21Attach — П-С-51: записи сохраняются, тома подключаются без форматирования.
func (z *z1Probe) phaseVol21Attach(tag string) {
	dirA := "/mnt/diskf/t21v-a-" + tag
	fileB := "/mnt/diske/t21v-b-" + tag + ".afs"
	a := z.vol21Storage("A", tag, "object")
	b := z.vol21Storage("B", tag, "block")
	if a != "" {
		z.vol21Volume("vol21attach A", a, "object", dirA, t1GiB, true, "", "")
	}
	if b != "" {
		z.vol21Volume("vol21attach B", b, "block", fileB, t1GiB, true, "", "")
	}
	for _, storage := range []string{a, b} {
		if storage != "" {
			z.watch(z.n1, "vol21attach: том до MOUNTED "+storage, storage, 40*time.Second)
		}
	}
	var record []string
	for _, storage := range []string{a, b} {
		if storage != "" {
			record = append(record, storage)
		}
	}
	if len(record) > 0 {
		z.vol21Record40(record...)
	}
	for _, storage := range []string{a, b} {
		if storage != "" {
			z.vol21Remove("vol21attach: удалить с сохранением файлов", storage, "MultimediaStorage", true)
			z.vol21DiskState("vol21attach: после keepFiles=true", dirA, fileB)
		}
	}
	z.vol21ProbeVolume("vol21attach: object-каталог после удаления", "Node1", "object", dirA, "", "нет")
	z.vol21ProbeVolume("vol21attach: .afs после удаления", "Node1", "block", fileB, "", "нет")

	a2 := z.vol21Storage("C", tag, "object")
	b2 := z.vol21Storage("D", tag, "block")
	if a2 != "" {
		z.vol21Volume("vol21attach A2: тот же object-путь", a2, "object", dirA, 0, false, "", "")
	}
	if b2 != "" {
		z.vol21Volume("vol21attach B2: тот же block-путь", b2, "block", fileB, 0, false, "", "")
	}
	for _, storage := range []string{a2, b2} {
		if storage != "" {
			z.watch(z.n1, "vol21attach: подключённый том до MOUNTED "+storage, storage, 40*time.Second)
			z.vol21History(storage)
		}
	}

	empty := "/mnt/diskf/t21v-empty-" + tag
	absent := "/mnt/diskf/t21v-absent-" + tag
	file := "/mnt/diske/t21v-file-" + tag
	z.say("vol21attach: MkdirAll %q: %v", empty, os.MkdirAll(empty, 0o755))
	z.say("vol21attach: RemoveAll несуществующего пути %q: %v", absent, os.RemoveAll(absent))
	z.say("vol21attach: WriteFile %q: %v", file, os.WriteFile(file, []byte("t21v"), 0o644))
	z.vol21ProbeVolume("vol21attach: пустой каталог", "Node1", "object", empty, "", "нет")
	z.vol21ProbeVolume("vol21attach: несуществующий путь", "Node1", "object", absent, "", "нет")
	z.vol21ProbeVolume("vol21attach: обычный файл", "Node1", "object", file, "", "нет")
}

// vol21ListDirectory печатает и внешний gRPC-статус, и FSError из успешного ответа.
func (z *z1Probe) vol21ListDirectory(n *m1Node, label, node, path string) {
	c, cancel := n.ctx()
	defer cancel()
	req := &configpb.ListDirectoryRequest{NodeName: node, Path: path, PageSize: 100}
	resp, err := configpb.NewFileSystemBrowserClient(n.cc).ListDirectory(c, req)
	if err != nil {
		z.say("%s: ListDirectory через %s node=%q path=%q: gRPC %s", label, n.name, node, path, grpcText(err))
		return
	}
	rows := make([]string, 0, len(resp.GetEntries()))
	for _, e := range resp.GetEntries() {
		rows = append(rows, fmt.Sprintf("%q type=%v size=%d", e.GetPath(), e.GetType(), e.GetSizeBytes()))
	}
	z.j.write(map[string]any{"kind": "listdir21", "stream": "R", "via": n.name, "node": node, "path": path, "resp": z1JSON(resp)})
	z.say("%s: ListDirectory через %s node=%q path=%q: gRPC OK FSError=%v %q entries=%v next=%q",
		label, n.name, node, path, resp.GetError().GetStatus(), resp.GetError().GetMessage(), rows, resp.GetNextPageToken())
}

// phaseVol21Dir — локальные пути П-С-55 и два SMB-отказа из П-С-52, без учётных данных.
func (z *z1Probe) phaseVol21Dir(tag string) {
	file := "/mnt/diske/t21v-dir-" + tag
	z.say("vol21dir: WriteFile %q: %v", file, os.WriteFile(file, []byte("t21v"), 0o644))
	paths := []string{"/mnt/diske", "/mnt/diske/", "/MNT/DISKE", "", "/mnt/diske/t21v-absent-" + tag, file}
	for _, n := range []*m1Node{z.n1, z.n2} {
		for _, path := range paths {
			z.vol21ListDirectory(n, "vol21dir", "Node1", path)
		}
	}
	z.vol21ListDirectory(z.n1, "vol21dir SMB без ресурса", "Node1", `\\192.168.1.138`)
	z.vol21ListDirectory(z.n1, "vol21dir SMB без учётки", "Node1", `\\192.168.1.138\D`)
}

// vol21AESRead читает сырой ListUnitsStream, но значение aes_key_hex заменяет до записи в журнал.
func (z *z1Probe) vol21AESRead(label, storage, expected string) {
	c, cancel := z.n1.ctx()
	defer cancel()
	stream, err := configpb.NewConfigurationServiceClient(z.n1.cc).ListUnitsStream(c,
		&configpb.ListUnitsStreamRequest{UnitUids: []string{storage}, DisplayMode: z1Mask5})
	var units []*configpb.UnitDescriptor
	var notFound []string
	if err == nil {
		for {
			resp, recvErr := stream.Recv()
			if errors.Is(recvErr, io.EOF) {
				break
			}
			if recvErr != nil {
				err = recvErr
				break
			}
			units = append(units, resp.GetUnits()...)
			notFound = append(notFound, resp.GetNotFoundObjects()...)
		}
	}
	found := false
	var walk func([]*configpb.UnitDescriptor)
	walk = func(items []*configpb.UnitDescriptor) {
		for _, u := range items {
			for _, p := range u.GetProperties() {
				if p.GetId() != "aes_key_hex" {
					continue
				}
				found = true
				value := p.GetValueString()
				z.say("%s: ListUnitsStream uid=%q aes_key_hex присутствует, длина=%d, совпадает с ожидаемым=%v", label, u.GetUid(), len(value), value == expected)
				if v, ok := p.GetValue().(*configpb.PropertyDescriptor_ValueString); ok {
					v.ValueString = fmt.Sprintf("<скрыт: длина %d>", len(value))
				}
			}
			walk(u.GetUnits())
		}
	}
	walk(units)
	if !found {
		z.say("%s: ListUnitsStream uid=%q aes_key_hex не найден; units=%d not_found=%v gRPC %s", label, storage, len(units), notFound, grpcText(err))
	}
	rawUnits := make([]json.RawMessage, 0, len(units))
	for _, u := range units {
		rawUnits = append(rawUnits, z1JSON(u))
	}
	z.j.write(map[string]any{"kind": "aes_read_21", "stream": "R", "label": label, "storage": storage,
		"grpc": grpcText(err), "not_found": notFound, "key_found": found, "units": rawUnits})
}

func (z *z1Probe) vol21AESStates(label, storage string) {
	states := z.states(z.n1, label+": GetVolumesState", storage)
	if len(states) == 0 {
		z.say("%s: GetVolumesState storage=%q: состояний нет", label, storage)
	}
	keys := make([]string, 0, len(states))
	for id := range states {
		keys = append(keys, id)
	}
	sort.Strings(keys)
	for _, id := range keys {
		s := states[id]
		z.say("%s: GetVolumesState id=%q state=%v encrypted=%v validKey=%v used=%d capacity=%d", label, id,
			s.GetState(), s.GetIsEncrypted(), s.GetIsValidEncryptedKey(), s.GetUsedBytes(), s.GetCapacityBytes())
	}
}

// vol21WaitUsed ждёт, пока object-том сбросит записанное на диск: до этого used=0 и ProbeVolume
// ключ не проверяет (первый прогон, stand_p21_vol.out.txt:305, :317-319).
func (z *z1Probe) vol21WaitUsed(label, storage string, above uint64) uint64 {
	deadline := time.Now().Add(90 * time.Second)
	for {
		var used uint64
		for _, s := range z.states(z.n1, label+": GetVolumesState", storage) {
			used += s.GetUsedBytes()
		}
		if used > above || time.Now().After(deadline) {
			z.say("%s: used=%d (порог %d)", label, used, above)
			return used
		}
		time.Sleep(5 * time.Second)
	}
}

// vol21AESProbe проверяет ключи 1 и 2, неверный и пустой.
func (z *z1Probe) vol21AESProbe(label, dir string, keys [][2]string) {
	for _, k := range keys {
		z.vol21ProbeVolume(label+": ключ "+k[1], "Node1", "object", dir, k[0], k[1])
	}
}

// phaseVol21AES — П-С-53, второй прогон: проверка ключей только после сброса данных на диск,
// запись до и после смены ключа.
func (z *z1Probe) phaseVol21AES(tag string) {
	const key1 = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	const key2 = "ffeeddccbbaa99887766554433221100ffeeddccbbaa99887766554433221100"
	wrong := strings.Repeat("ab", 32)
	keys := [][2]string{{key1, "ключ 1"}, {key2, "ключ 2"}, {wrong, "неверный"}, {"", "пустой"}}
	dir := "/mnt/diskf/t21v-e-" + tag
	storage := z.vol21Storage("E", tag, "object")
	if storage == "" {
		return
	}
	uid := z.vol21Volume("vol21aes: зашифрованный object-том", storage, "object", dir, t1GiB, true, "", key1)
	z.watch(z.n1, "vol21aes: том до MOUNTED", storage, 40*time.Second)
	z.vol21AESProbe("vol21aes: пустой том", dir, keys)
	z.vol21AESRead("vol21aes: конфигурация = ключ 1?", storage, key1)
	z.vol21AESStates("vol21aes: до записи", storage)

	z.vol21Record40(storage)
	used := z.vol21WaitUsed("vol21aes: сброс записи 1", storage, 0)
	z.vol21AESProbe("vol21aes: после записи 1", dir, keys)
	z.vol21AESStates("vol21aes: после записи 1", storage)
	if uid == "" {
		z.say("vol21aes: uid тома пуст, ChangeConfig пропущен")
		return
	}

	resp := z.change(z.n1, "vol21aes: смена aes_key_hex на ключ 2", uid, "ArchiveVolume", map[string]any{"aes_key_hex": key2})
	z.say("vol21aes: ChangeConfig смена ключа uid=%q: response=%s", uid, z1JSON(resp))
	z.vol21AESRead("vol21aes: конфигурация после смены = ключ 1?", storage, key1)
	z.vol21AESRead("vol21aes: конфигурация после смены = ключ 2?", storage, key2)
	z.vol21AESStates("vol21aes: сразу после смены", storage)
	z.vol21AESProbe("vol21aes: сразу после смены", dir, keys)

	z.vol21Record40(storage)
	z.vol21WaitUsed("vol21aes: сброс записи 2", storage, used)
	z.vol21AESProbe("vol21aes: после записи 2", dir, keys)
	z.vol21AESStates("vol21aes: после записи 2", storage)
	z.vol21History(storage)

	resp = z.change(z.n1, "vol21aes: попытка снять шифрование пустым aes_key_hex", uid, "ArchiveVolume", map[string]any{"aes_key_hex": ""})
	z.say("vol21aes: ChangeConfig пустой ключ uid=%q: response=%s", uid, z1JSON(resp))
	z.vol21AESRead("vol21aes: после попытки снятия = ключ 2?", storage, key2)
	z.vol21AESStates("vol21aes: после попытки снятия", storage)
}

func (z *z1Probe) vol21AfterRemove(label, storage string, paths ...string) {
	z.vol21DiskState(label, paths...)
	z.vol21ConfigState(label, storage)
}

// phaseVol21Keep — П-С-54: keepFiles инвертируется в remove_file/erase_volume_data.
func (z *z1Probe) phaseVol21Keep(tag string) {
	// Два тома: первый удаляется с сохранением, второй (последний) — со стиранием.
	k := z.vol21Storage("K", tag, "object")
	k1 := "/mnt/diskf/t21v-k1-" + tag
	k2 := "/mnt/diskf/t21v-k2-" + tag
	var v1, v2 string
	if k != "" {
		v1 = z.vol21Volume("vol21keep K1", k, "object", k1, t1GiB, true, "", "")
		v2 = z.vol21Volume("vol21keep K2", k, "object", k2, t1GiB, true, "", "")
	}
	if v1 != "" {
		z.vol21Remove("vol21keep: первый из двух, keepFiles=true", v1, "ArchiveVolume", true)
		z.vol21AfterRemove("vol21keep: после первого keepFiles=true", k, k1, k2)
	}
	if v2 != "" {
		z.vol21Remove("vol21keep: последний том, keepFiles=false", v2, "ArchiveVolume", false)
		z.vol21AfterRemove("vol21keep: после последнего keepFiles=false", k, k1, k2)
	}

	// Отдельный последний том с сохранением: NGP не должен подменять проверку LAST_VOLUME бакенда.
	l := z.vol21Storage("L", tag, "object")
	lp := "/mnt/diskf/t21v-l-" + tag
	if l != "" {
		if v := z.vol21Volume("vol21keep L", l, "object", lp, t1GiB, true, "", ""); v != "" {
			z.vol21Remove("vol21keep: отдельный последний том, keepFiles=true", v, "ArchiveVolume", true)
			z.vol21AfterRemove("vol21keep: после отдельного последнего", l, lp)
		}
	}

	// Два тома при удалении всего хранилища со стиранием: здесь проявляется ACR-85002.
	m := z.vol21Storage("M", tag, "object")
	m1 := "/mnt/diskf/t21v-m1-" + tag
	m2 := "/mnt/diskf/t21v-m2-" + tag
	if m != "" {
		z.vol21Volume("vol21keep M1", m, "object", m1, t1GiB, true, "", "")
		z.vol21Volume("vol21keep M2", m, "object", m2, t1GiB, true, "", "")
		z.vol21Remove("vol21keep: всё хранилище с двумя томами, keepFiles=false", m, "MultimediaStorage", false)
		z.vol21AfterRemove("vol21keep: после удаления хранилища со стиранием", m, m1, m2)
	}

	n := z.vol21Storage("N", tag, "object")
	np := "/mnt/diskf/t21v-n-" + tag
	if n != "" {
		z.vol21Volume("vol21keep N", n, "object", np, t1GiB, true, "", "")
		z.vol21Remove("vol21keep: всё хранилище, keepFiles=true", n, "MultimediaStorage", true)
		z.vol21AfterRemove("vol21keep: после удаления хранилища с сохранением", n, np)
	}
}

// phaseVol21Label — П-С-55: метка не обязана совпадать с именем хранилища.
func (z *z1Probe) phaseVol21Label(tag string) {
	storage := z.vol21Storage("P", tag, "object")
	if storage == "" {
		return
	}
	explicit := "/mnt/diskf/t21v-p1-" + tag
	empty := "/mnt/diskf/t21v-p2-" + tag
	label := "Пробная метка " + tag
	z.vol21Volume("vol21label: явная метка", storage, "object", explicit, t1GiB, true, label, "")
	z.vol21Volume("vol21label: пустая метка", storage, "object", empty, t1GiB, true, "", "")
	z.vol21ProbeVolume("vol21label: явная метка после создания", "Node1", "object", explicit, "", "нет")
	z.vol21ProbeVolume("vol21label: пустая метка после создания", "Node1", "object", empty, "", "нет")

	resp := z.change(z.n1, "vol21label: переименование хранилища", storage, "MultimediaStorage",
		map[string]any{"display_name": "T21vR" + tag})
	z.say("vol21label: ChangeConfig display_name=%q: response=%s", "T21vR"+tag, z1JSON(resp))
	z.vol21ProbeVolume("vol21label: явная метка после переименования", "Node1", "object", explicit, "", "нет")
	z.vol21ProbeVolume("vol21label: пустая метка после переименования", "Node1", "object", empty, "", "нет")

	z.vol21Remove("vol21label: удалить хранилище с сохранением файлов", storage, "MultimediaStorage", true)
	z.vol21AfterRemove("vol21label: после удаления хранилища", storage, explicit, empty)
	z.vol21ProbeVolume("vol21label: явная метка после удаления", "Node1", "object", explicit, "", "нет")
	z.vol21ProbeVolume("vol21label: пустая метка после удаления", "Node1", "object", empty, "", "нет")
}

func (z *z1Probe) vol21ExistingVolumes(storage string) (bool, []string) {
	us, nf := z.tree(z.n1, "vol21rm: ListUnitsStream "+storage, []string{storage}, 4)
	if len(us) == 0 {
		z.say("vol21rm: хранилище %q отсутствует, not_found=%v", storage, nf)
		return false, nil
	}
	var volumes []string
	for _, u := range us {
		for _, ch := range u.GetUnits() {
			if ch.GetType() == "ArchiveVolume" {
				volumes = append(volumes, ch.GetUid())
			}
		}
	}
	sort.Strings(volumes)
	z.say("vol21rm: хранилище %q существует, тома=%v", storage, volumes)
	return true, volumes
}

// phaseVol21Rm удаляет только T21v* на Node1 и только t21v-* на разрешённых дисках.
func (z *z1Probe) phaseVol21Rm() {
	us, nf := z.tree(z.n1, "vol21rm: дети hosts/Node1", []string{"hosts/Node1"}, 4)
	var storages []string
	for _, u := range us {
		for _, ch := range u.GetUnits() {
			if p21VolMine(ch.GetUid()) {
				storages = append(storages, ch.GetUid())
			}
		}
	}
	sort.Strings(storages)
	z.say("vol21rm: найдены хранилища=%v not_found=%v", storages, nf)
	for _, storage := range storages {
		z.vol21Remove("vol21rm: хранилище со стиранием", storage, "MultimediaStorage", false)
		exists, volumes := z.vol21ExistingVolumes(storage)
		if !exists {
			z.forget(storage)
			continue
		}
		// Обход ACR-85002: сначала каждый object-том отдельно, затем пустое хранилище.
		for _, volume := range volumes {
			z.vol21Remove("vol21rm: отдельный том со стиранием", volume, "ArchiveVolume", false)
		}
		z.vol21Remove("vol21rm: пустое хранилище после томов", storage, "MultimediaStorage", false)
	}
	// Стирание object-тома — post-commit задача NGP; даём ей завершиться до контрольной уборки файлов.
	time.Sleep(3 * time.Second)
	for _, root := range []string{"/mnt/diske", "/mnt/diskf"} {
		matches, err := filepath.Glob(filepath.Join(root, "t21v-*"))
		z.say("vol21rm: Glob %q: matches=%v err=%v", filepath.Join(root, "t21v-*"), matches, err)
		for _, path := range matches {
			err := os.RemoveAll(path)
			z.say("vol21rm: RemoveAll %q: err=%v", path, err)
		}
	}
	left, leftNF := z.tree(z.n1, "vol21rm: контроль hosts/Node1", []string{"hosts/Node1"}, 4)
	var remaining []string
	for _, u := range left {
		for _, ch := range u.GetUnits() {
			if p21VolMine(ch.GetUid()) {
				remaining = append(remaining, ch.GetUid())
			}
		}
	}
	z.say("vol21rm: остались T21v=%v not_found=%v", remaining, leftNF)
}

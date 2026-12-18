// Проба стенда этапа С (С-ДЫМ): вход, узлы домена, версия NGP, роли в токене.
// Только читает NGP. Пароли берёт из deploy/stand.env и не печатает; токен не печатает.
//
//	go run ./tests/stand/probe [-node Node1]
package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"

	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	licensepb "configurator-backend/gen/ngp/axxonsoft/bl/license"
	maintpb "configurator-backend/gen/ngp/axxonsoft/bl/maintenance"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	genericpb "configurator-backend/gen/ngp/axxonsoft/bl/settings/generic"
	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
	"google.golang.org/protobuf/types/known/structpb"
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

func dial(addr, serverName, caFile string) *grpc.ClientConn {
	return dialOpts(addr, serverName, caFile)
}

func dialOpts(addr, serverName, caFile string, extra ...grpc.DialOption) *grpc.ClientConn {
	pemData, err := os.ReadFile(caFile)
	if err != nil {
		fail("корневой сертификат: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pemData)
	opts := append([]grpc.DialOption{grpc.WithTransportCredentials(credentials.NewTLS(
		&tls.Config{MinVersion: tls.VersionTLS12, ServerName: serverName, RootCAs: pool}))}, extra...)
	cc, err := grpc.NewClient(addr, opts...)
	if err != nil {
		fail("клиент: %v", err)
	}
	return cc
}

func show(title string, m proto.Message, err error) {
	fmt.Printf("== %s\n", title)
	if err != nil {
		fmt.Printf("ошибка: %v\n", err)
		return
	}
	fmt.Println(protojson.Format(m))
}

// jwtClaims — полезная нагрузка JWT без подписи; не JWT — nil.
func jwtClaims(token string) map[string]any {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil
	}
	var out map[string]any
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

func login(ctx context.Context, auth authpb.AuthenticationServiceClient, who, user, password string) string {
	fmt.Printf("== вход %s (логин %q)\n", who, user)
	t0 := time.Now()
	resp, err := auth.AuthenticateEx2(ctx, &authpb.AuthenticateRequest{UserName: user, Password: password})
	if err != nil {
		fmt.Printf("ошибка gRPC: %v\n", err)
		return ""
	}
	fmt.Printf("error_code=%v за %v; user_id=%s; expires_at=%s; expires_in=%d; roles_ids=%v; длина токена=%d\n",
		resp.GetErrorCode(), time.Since(t0).Round(time.Millisecond), resp.GetUserId(), resp.GetExpiresAt(),
		resp.GetExpiresIn(), resp.GetRolesIds(), len(resp.GetTokenValue()))
	printClaims(resp.GetTokenValue())
	return resp.GetTokenValue()
}

func printClaims(token string) {
	claims := jwtClaims(token)
	if claims == nil {
		fmt.Println("токен не JWT")
		return
	}
	keys := make([]string, 0, len(claims))
	for k := range claims {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Printf("  claim %s = %v\n", k, claims[k])
	}
}

func main() {
	node := flag.String("node", "", "узел из deploy/stand-nodes.env; пусто — CONFIGURATOR_NGP_ADDR")
	units := flag.Bool("units", false, "только корень ListUnitsStream без uid (как internal/index/load.go:25)")
	mask := flag.Int("mask", 0, "display_mode для -units")
	generic := flag.Bool("generic", false, "ЗАПИСЬ: пробное сохранение, чтение, обновление и удаление GenericSettingsService")
	kvRead := flag.Bool("kv-read", false, "только чтение SharedKV: корневые имена и ревизии ключей, как клиент AxxonNext")
	kvChars := flag.Bool("kv-chars", false, "ЗАПИСЬ: какие символы ключа SharedKV проходят запись и чтение без искажений; пробные ключи удаляются")
	kvK1 := flag.String("kv-k1", "", "ЗАПИСЬ: волна К1 — SharedKV под configurator/probe/k1/ с ModifyIndex Consul: table (П11-1, П11-7), series (Д11-2), repl (П-С-15, П12-3); пробные ключи удаляются")
	kvK1N := flag.Int("kv-k1-n", 200, "число записей для -kv-k1 series и repl")
	kvK1KB := flag.Int("kv-k1-kb", 1, "размер значения, КиБ, для -kv-k1 series")
	kvK1Out := flag.String("kv-k1-out", "", "журнал JSONL для -kv-k1; пусто — .run/k1/<сценарий>.jsonl")
	scA2 := flag.Bool("sc-a2", false, "ЗАПИСЬ: волна А2 части «расхождения событий» — П-С-20 (фильтры типа 44 по subject; имя устройства 1 меняется и возвращается) и П-С-21 (занятость subscription_id после разрыва); журнал .run/sca2/")
	scA2Repeats := flag.Int("sc-a2-repeats", 12, "повторов разрыва в П-С-21")
	m1 := flag.Bool("m1", false, "ЗАПИСЬ: волна М1 — подписки PullEvents на Node1 и Node2, правки камер, SharedKV, групп, привязки, детектора и охраны через оба узла; журнал .run/m1/; затем docs/dev-notes/работа/stand_reset.sh")
	m1Phases := flag.String("m1-phases", "", "фазы -m1 через запятую: token,edit,kv,pages,groups,binding,arm,offline,rearm; пусто — все")
	z1 := flag.Bool("z1", false, "ЗАПИСЬ: волна З1 — создание, правка и удаление пробных устройств, хранилищ, потоков, привязок и шаблона через Node1 и Node2 с журналом PullEvents в .run/z1/; затем docs/dev-notes/работа/stand_reset.sh")
	z1Phases := flag.String("z1-phases", "", "фазы -z1 через запятую: template,create,streams,edit,bind,remove,dup,mainst,batch,multi,detmask,lic,vol,voli,volrm,num1,num2 (multi — волна З2, detmask — волна З4, lic — волна З3, relay — остаток П13-10 на TestDevice, только явно, stalearch — камера с привязкой к удалённому хранилищу (вопрос В3 ADR-024), только явно, stalearchnf — то же без force_add_units (ACR-89595), только явно, vol — волна Т1: тома в /mnt/disk{d,e,f}, после неё сама идёт volrm — уборка хранилищ T1* и файлов t1-*; voli — волна Т1и: тома кодом бакенда и чтение индексом, затем volrm; volrec — запись камеры 2 во время удаления тома, последнего тома и хранилища, затем volrm; volst — волна Т2: состояния тома, хранилища T2* и файлы t2-*, затем volrm; volfmt — волна Т3: FormatVolumes в разных состояниях тома, хранилища T3* и файлы t3-*, паузы для sudo владельца с меткой .run/t3/continue, затем volrm; volfmto — только object-том волны Т3, затем volrm; volfmtro — П-С-40: ERROR_STATE readonly block-тома, хранилище T3rx*, затем volrm; volfmttr — П-С-39: «в» и «г» Т3 в разных хранилищах при TRACE на Node1, только явно, затем volrm; grpmove, iss, space, volro — волна 0 этапа 1.3б (П-С-46, 48, 49 и 56, 50), только явно, после space и volro — volrm); пусто — все, кроме multi, detmask, lic, vol, voli, volrec, volst, volfmt, volfmto, volfmtro, volrm, num1 и num2")
	t2Manual := flag.String("t2-manual", "", "с -z1 -z1-phases volst: только ручные сценарии волны Т2 через запятую — «в», «д» или «в,д»; проба печатает команды sudo для владельца и ждёт файла-метки .run/t2/continue")
	kvTest := flag.Bool("kv", false, "ЗАПИСЬ: пробные коммиты SharedKV под configurator/probe/ и их удаление")
	catalog := flag.String("catalog", "", "каталог устройств: производители и модели, где встречается подстрока")
	r1 := flag.Bool("r1", false, "только чтение: волна Р1 — пределы сообщений: ListUnitsByAccessPoints и поток около 4 МиБ запроса и ответа, ListCameras page_size; узел -node, по умолчанию Node1")
	b2 := flag.Bool("b2", false, "ЗАПИСЬ: волна Б2с — добавление и удаление хранилища и тома под u1 без права архивов (Б2-2); пробные T2b2x* и t2-b2-* на Node1 удаляются, остатки — -z1 -z1-phases volrm")
	lc := flag.Bool("lc", false, "ЗАПИСЬ: П-С-137 (С-Н4 доводки 0.11.1) — пересечение линии парой SceneDescription → CrossOneLine на -lc-channel; созданное удаляется")
	lcChannel := flag.String("lc-channel", "hosts/Node1/DeviceIpint.1/VideoChannel.0", "видеоканал для -lc")
	p21dev := flag.Bool("p21dev", false, "ЗАПИСЬ: проба 2.1 — PTZ, POS и выгрузки (П-С-63…67); сессии и пробный пресет удаляются, права не меняются")
	p31 := flag.Bool("p31", false, "ЗАПИСЬ: проба 3.1 (S2) — поиск устройств на -p31-node (гаснет сам), лицензии, GetSelfInfo по адресу, сервер 1.4 (уровень журнала меняется и возвращается), имя домена (меняется и возвращается)")
	p31Phases := flag.String("p31-phases", "", "фазы -p31 через запятую: nodes,disc,lic,self,srv,name; только явно: snap (снимок итога поиска), srvset (только чтение сервера), licdev (камера -p31-cam включается и возвращается), lost (узел -p31-lost останавливается и запускается супервизором)")
	p31Node := flag.String("p31-node", "Node2", "узел поиска и записи уровня журнала для -p31")
	p31Cam := flag.String("p31-cam", "", "uid устройства для -p31 licdev")
	p31Lost := flag.String("p31-lost", "", "узел для -p31 lost")
	p31Via := flag.String("p31-via", "Node1", "узел подключения пробы -p31")
	fv1 := flag.Bool("fv1", false, "ЗАПИСЬ: проба ФВ-1 — учётки visindex и visnarrow с ролями и правами (П-С-179; пароли дописываются в deploy/stand.env), roles_ids входа и продления, сверка чтений, формы канала О/R/W (П-С-180), время чтения всех AP под visnarrow (П-С-181)")
	fv1Phases := flag.String("fv1-phases", "", "фазы -fv1 через запятую: setup,roles,reads,forms,timing,perms,grant; пусто — все")
	p32 := flag.Bool("p32", false, "ЗАПИСЬ: проба 3.2 (S3) — права, пользователи, ревизии, пароли и блокировка П-С-92…104; создаются только probe-объекты, политика и ACL возвращаются")
	p32Phases := flag.String("p32-phases", "", "фазы -p32 через запятую: snap,rev,race,pwdfail,encpwd,lastadmin,lock,inherit,clean; только явно: fanout (стоп/старт -p32-node2), bulk (9 ролей и 387 пользователей), stuck (ПС-1 3.2: цикл ChangeConfig + SetGlobalPermissions до застревания и толчки); clean всегда последняя")
	p33 := flag.Bool("p33", false, "ЗАПИСЬ: проба 3.3 (S4) — макросы NGP П-С-113…116, 119; создаются и удаляются только макросы probe-p33-*, без действий над устройствами")
	p33Phases := flag.String("p33-phases", "", "фазы -p33 через запятую: list,noop,tomb,launch,check; clean всегда последняя; пусто — все")
	p33Via := flag.String("p33-via", "Node1", "узел подключения пробы -p33")
	p33b := flag.Bool("p33b", false, "ЗАПИСЬ: проба перед 3.4 — запись по событию (post_event_timeout_ms), П-С-121, П-С-114 и П-С-117 (часть); макросы probe-p33-*, группа probe-p33b-*, охрана камер набора ставится и снимается")
	p33bPhases := flag.String("p33b-phases", "", "фазы -p33b через запятую: rec,canon,chk,area; clean всегда последняя; пусто — все")
	p33bVia2 := flag.String("p33b-via2", "Node2", "второй узел (наблюдатель) для -p33b")
	p4 := flag.Bool("p4", false, "проба этапа 4 «Журнал» (S1): ReadEvents домена; фазы read, rights — чтение; late, emit — ЗАПИСЬ аудита и тревоги; down — ЗАПИСЬ: остановка и запуск Node2; origin, volume, gap — T2 через бакенд (p4t2.go)")
	p4Phases := flag.String("p4-phases", "", "фазы -p4 через запятую: read,late,rights,emit,down,origin,volume,gap; пусто — read,late,rights,emit")
	p34 := flag.Bool("p34", false, "ЗАПИСЬ: проба 3.4 — временные зоны NGP: события границ, режим time_zone макроса, старт по границе; зоны probe-p34-*, макросы probe-p33-*, охрана камеры 1 ставится и снимается")
	flag.BoolVar(&p34Raw, "p34-raw", false, "-p34: печатать MacroEvent целиком")
	flag.StringVar(&p34Backend, "p34-backend", "http://127.0.0.1:18081", "-p34 t14 и -p4 origin, volume, gap: экземпляр A бакенда на стенде")
	flag.StringVar(&p34Backend2, "p34-backend2", "http://127.0.0.1:18082", "-p34 t14: экземпляр B бакенда на стенде")
	p34Phases := flag.String("p34-phases", "", "фазы -p34 через запятую: read,zone,gate,start,rewrite,gatestart,t14; clean всегда последняя; пусто — все")
	p32Via := flag.String("p32-via", "Node1", "узел подключения пробы -p32")
	p32Node2 := flag.String("p32-node2", "Node2", "второй узел для -p32 fanout; задача останавливается и запускается, узел остаётся в домене")
	p32Cam := flag.String("p32-cam", "", "uid устройства камеры для -p32 inherit; пусто — первая камера ListCameras на -p32-via")
	p21devPhases := flag.String("p21dev-phases", "", "фазы -p21dev через запятую: ptz,pos,export,exportnodes,exportrights; пусто — все; отдельно presetpos (П-С-78: положение пресета при переименовании, savePresetsOnDevice меняется и возвращается)")
	e2 := flag.Bool("e2", false, "ЗАПИСЬ: волна Е2 плана С-пробы-П-С-29-36 — PullEvents на Node1 и Node2; arch — устройство «Е2 …» Virtual IP server и BatchGetArchives(FULL) встроенного архива (П-С-34, право u1 к каналу 3 возвращается); kv — по 30 созданий, перезаписей и удалений SharedKV через каждый узел (П-С-35); cache — RenewCachedEvent и WithdrawCachedEvent при удалении устройства (П-С-36); журнал .run/e2/")
	e2Phases := flag.String("e2-phases", "", "фазы -e2 через запятую: arch,kv,cache; пусто — все")
	e2CacheWait := flag.Duration("e2-cache-wait", 6*time.Minute+30*time.Second, "сколько -e2 cache держит подписки от открытия до разбора продлений")
	edge := flag.Bool("edge", false, "ЗАПИСЬ: волна Е1 — встроенное хранилище пробных устройств «Е1 …» на Node1: свойства, границы, added/removed, П-С-22, П-С-23, П-С-24 (права роли u1 выдаются и возвращаются, В-Е2); устройства удаляются")
	streamBind := flag.Bool("streambind", false, "ЗАПИСЬ: пробное устройство SB* модели Virtual several streams с привязкой к AliceBlue, свойства потоков и привязки, правка stream_index и streaming_id привязки; устройство удаляется")
	archCtxProbe := flag.Bool("actx", false, "ЗАПИСЬ: пробное устройство ACTX* с привязкой к AliceBlue, правка привязки с прежним prerecord_sec по uid ArchiveContext с сырой точкой камеры и по base32-uid NGP; устройство удаляется")
	rightsDel := flag.Bool("rightsdel", false, "ЗАПИСЬ: П-С-27, П-С-28 — права роли u1 к пробным камерам RD* на Node1 при удалении устройства и VideoChannel, запись права к точке без пакета; права возвращаются в UNSPECIFIED, устройства удаляются")
	rightsDrop := flag.Bool("rightsdrop", false, "ЗАПИСЬ: П-С-183 — какой одиночный ChangeConfig.removed (устройство, том, привязка, хранилище) снимает явные права u1 и visNarrow к уцелевшим пробным камерам RX* на Node1; права возвращаются в UNSPECIFIED, камеры и хранилище T1rx* удаляются")
	rightsDropTwo := flag.Bool("rightsdrop-two", false, "с -rightsdrop: вариант теста consolem api-bulk «хранилище» — камера с двумя хранилищами, основное удаляется томом и хранилищем, как бакенд")
	rightsDropEmb := flag.Bool("rightsdrop-emb", false, "с -rightsdrop: удаление и повторное добавление EmbeddedStorage пробной камеры (том камеры 2 из теста api-bulk «устройства, папка, том»)")
	rightsDelNode2 := flag.Bool("rightsdel-node2", false, "с -rightsdel: ещё сценарий 4 — устройство на Node2 и его удаление через Node1 при остановленной задаче Node2 (супервизор), затем запуск Node2; после — python3 scripts/stand-nodes.py")
	edgeUnsetAPs := flag.String("edge-unset", "", "ЗАПИСЬ: точки доступа камер через запятую — вернуть праву роли u1 к ним CAMERA_ACCESS_UNSPECIFIED («наследуется»)")
	r2 := flag.Bool("r2", false, "только чтение: волна Р2 — форма not_found_objects для точек доступа (П-С-25): четыре RPC ListUnits* под администратором и u1 на Node1 и Node2, затем адаптер бакенда с журналом кругов")
	r1CC := flag.Bool("r1-cc", false, "ЗАПИСЬ (попытка): с -r1 — ChangeConfig changed около 4 МиБ на несуществующие uid DeviceIpint.99999 узлов")
	licRead := flag.Bool("lic-read", false, "только чтение: волна З3 — GetNodeRestrictions Node1 и Node2, IsPossibleToLaunch DeviceIpint и DeviceNVR")
	license := flag.Bool("license", false, "только лицензия домена (GetDomainLicenseKeyInfo); серийный номер не печатается")
	drvParams := flag.String("drvparams", "", "только чтение: ListUnits с VM_WITH_PROPERTY_RANGES и без по uid через запятую — параметры драйвера, категории и ограничения без значений")
	drvParamsNew := flag.String("drvparams-new", "", "ЗАПИСЬ: пробное выключенное устройство Virtual этой модели на Node1, его параметры драйвера с VM_WITH_PROPERTY_RANGES до правки; устройство удаляется")
	factory := flag.String("factory", "", "только чтение: factory объекта (VM_WITH_FACTORY) и перечисления его свойств; пример -factory hosts/Node1 -factory-type DeviceIpint -factory-prop archiveBinding")
	factoryType := flag.String("factory-type", "", "тип factory для -factory; пусто — все")
	factoryProp := flag.String("factory-prop", "", "свойство factory для -factory; пусто — все")
	addNode := flag.String("add-node", "", "ЗАПИСЬ: ввести свободный узел в домен (DomainManager.AddNode) и выйти")
	users := flag.Bool("users", false, "только чтение: роли и их пользователи (ListRoles, ListUsers); затем вход учёток прогона из deploy/stand.env")
	backupNode := flag.String("backup", "", "резервная копия CollectBackup (LOCAL и SHARED) узла в файл -backup-out; копия может содержать учётки камер, в git не кладётся")
	meTiming := flag.Int("me-timing", 0, "только чтение: N раз замерить вызовы /me — GetRestrictedConfig и GetTimeZone (находка Г-2)")
	authWave := flag.Bool("auth", false, "только чтение: волна Ч1 — срок токена, RenewSession2, PullEvents за сроком токена; идёт срок токена + 15 с + -auth-hold")
	authHold := flag.Duration("auth-hold", 60*time.Second, "сколько держать потоки после срока исходного токена для -auth")
	dumpDir := flag.String("dump", "", "только чтение: волна Ч2 — снимок ответов ListUnits, ListCameras, ListGroups, BatchGetCameras, EnumerateNodes в каталог (под .run/, в ответах могут быть пароли)")
	dumpAs := flag.String("as", "", "учётка для -dump и -perms: пусто — администратор З-1, narrow — узкая учётка из CONFIGURATOR_STAND_NARROW_NGP_* (волна Ч3)")
	perms := flag.Bool("perms", false, "только чтение: волна Ч3 — ListUserGlobalPermissions и GetRestrictedConfig под администратором и узкой учёткой")
	events := flag.Bool("events", false, "только чтение: волна Е1, шаг 1 — журнал PullEvents (JSONL) в -events-out, keepalive простаивающего соединения, переоткрытие с тем же subscription_id")
	eventsOut := flag.String("events-out", ".run/e1", "каталог журнала -events")
	eventsFilter := flag.String("events-filter", "adapter", "фильтр -events: adapter (белый список адаптера и тип 4) или all (все типы)")
	eventsDur := flag.Duration("events-dur", 10*time.Minute, "длительность -events")
	eventsWrite := flag.String("events-write", "", "ЗАПИСЬ: волна Е1, шаг 2 — правки объектов Node1 при журнале PullEvents: main (правки, разрыв, адрес вне сети, срок токена) или flood (серия правок при непрочитанной подписке); затем POST /test/reset")
	floodN := flag.Int("flood-n", 1500, "число правок для -events-write flood")
	eventsKA := flag.Duration("keepalive", 60*time.Second, "keepalive клиента gRPC для -events")
	o1 := flag.Bool("o1", false, "ЗАПИСЬ: волна О1 — остановка задачи Node2 через супервизор при открытых PullEvents, чтения и правки через Node1, запуск Node2 и ответы NativeBL до входа в домен; журнал .run/o1/; затем scripts/stand-nodes.py и docs/dev-notes/работа/stand_reset.sh")
	licEdge := flag.Bool("lic-edge", false, "ЗАПИСЬ: граница окна демо-ключа (Л-1) — потоки событий и раз в 5 с состояние лицензии, камер и архива AliceBlue через Node1; в -lic-edge-enable включает камеру 4, в конце выключает; журнал .run/licedge/")
	licEdgeEnable := flag.String("lic-edge-enable", "18:01:30", "время стенда, когда -lic-edge включает камеру 4")
	licEdgeUntil := flag.String("lic-edge-until", "18:07:00", "время стенда, до которого работает -lic-edge")
	o1Live := flag.Bool("o1-live", false, "ЗАПИСЬ: волна И2 — живой индекс бакенда через Node1, остановка Node2 через супервизор на 60 с и запуск; связь Node2 и камер в индексе; затем python3 scripts/stand-nodes.py")
	d1Live := flag.Bool("d1-live", false, "ЗАПИСЬ: волна И1 — живой индекс бакенда через Node1, AddNode и DropNode Node3; изменения узлов в потоке и allocated Node3; Node3 после пробы свободен, иначе .run/nodeflip drop Node3")
	d1 := flag.Bool("d1", false, "ЗАПИСЬ: волна Д1 — AddNode Node3 через Node1 (узкая учётка, неверный адрес, штатно, повтор), DropNode Node3 и повтор при открытых PullEvents на Node1, Node2, Node3; журнал .run/d1/; Node3 после пробы свободен, иначе .run/nodeflip drop Node3")
	d2 := flag.Bool("d2", false, "ЗАПИСЬ: волна Д2 плана С-пробы-П-С-29-36 — PullEvents на Node1 и Node2 всю пробу; auth — циклы AddNode/DropNode Node3 с опросом входа root и системной учётки на Node3 раз в 2 с до 180 с (П-С-30); cycles — циклы AddNode → пауза → DropNode → пауза (П-С-29); журнал .run/d2/; Node3 после пробы свободен, иначе .run/nodeflip drop Node3")
	d2Phases := flag.String("d2-phases", "", "фазы -d2 через запятую: auth,cycles,restart,chpass; пусто — auth и cycles (restart и chpass только явно: перезапуск задачи Node3 супервизором; ChangeConfig u1 тем же паролем, П-С-37)")
	d2Auth := flag.Int("d2-auth-cycles", 5, "число циклов фазы auth для -d2")
	d2Cycles := flag.Int("d2-cycles", 20, "число циклов фазы cycles для -d2")
	d2Hold := flag.Duration("d2-hold", 45*time.Second, "пауза после AddNode и после DropNode в фазе cycles для -d2")
	d1Ident := flag.Bool("d1-ident", false, "ЗАПИСЬ: волна Д1 — AddNode с именем Node3 и CORBA-адресами Node4, AddNode неизвестного имени; вошедший узел проба сразу исключает; журнал .run/d1/")
	c2 := flag.Bool("c2", false, "ЗАПИСЬ: волна С2 плана С-пробы-П-С-29-36 (П-С-33) — Commit ключа configurator/probe/c2/… через Node1, перезапуск задачи Node1 супервизором, то же через Node2; снимки частей Consul с ModifyIndex, GetRecordsStream и записи ключа в CollectBackup SHARED обоих узлов; ключи удаляются; после пробы — python3 scripts/stand-nodes.py")
	c1 := flag.String("c1", "", "волна С1 (П-С-7): before — состояние через Node1, ключи Consul, POST /v1/config/backup с копией в .run/c1/ и CollectBackup Node1, Node2; restore — ЗАПИСЬ, все узлы останавливаются: POST /v1/config/restore снимком фазы before, запуск задач, ожидание NativeBL и сравнение состояний; только после «да» владельца")
	c1Wait := flag.Duration("c1-wait", 2*time.Minute, "сколько -c1 restore ждёт, что супервизор сам запустит задачи")
	o1Hold := flag.Duration("o1-hold", 90*time.Second, "сколько держать Node2 остановленным для -o1")
	volRead := flag.Bool("vol-read", false, "только чтение: находка Т1и-2 — тома в индексе бакенда: disk, mode, dir, file, наличие секретов")
	w5 := flag.Bool("w5", false, "только чтение: волна В5 С-ADR-024 — цена чтения ключа history (признак недавней записи) и привязки ArchiveContext (ListUnitsStream 0x1); узел -node, по умолчанию Node1")
	w5N := flag.Int("w5-n", 50, "число чтений каждого вида для -w5")
	w5Bind := flag.Bool("w5-bind", false, "ЗАПИСЬ: с -w5 — если у AliceBlue нет привязок, создать на Node1 пробное устройство W5* с привязкой к AliceBlue и удалить его после замера")
	backupOut := flag.String("backup-out", "", "файл для -backup, например .run/stand-backup/Node1.backup")
	flag.Parse()
	creds := readEnv("deploy/stand.env")
	nodes := readEnv("deploy/stand-nodes.env")
	addr, name := nodes["CONFIGURATOR_NGP_ADDR"], nodes["CONFIGURATOR_NGP_SERVER_NAME"]
	if *node != "" {
		addr, name = nodes["STAND_NODE_"+strings.ToUpper(*node)+"_ADDR"], *node
		if addr == "" {
			fail("узла %s нет в deploy/stand-nodes.env", *node)
		}
	}
	fmt.Printf("узел %s, адрес %s\n", name, addr)
	if *volRead {
		n := *node
		if n == "" {
			n = "Node1"
		}
		probeVolRead(nodes, creds, n)
		return
	}
	if *b2 {
		probeB2(nodes, creds)
		return
	}
	if *p31 {
		probeP31(nodes, creds, *p31Phases, *p31Node, *p31Cam, *p31Lost, *p31Via)
		return
	}
	if *p33 {
		probeP33(nodes, creds, *p33Phases, *p33Via)
		return
	}
	if *p4 {
		probeP4(nodes, creds, *p4Phases)
		return
	}
	if *p34 {
		probeP34(nodes, creds, *p34Phases, *p33Via, *p33bVia2)
		return
	}
	if *p33b {
		probeP33b(nodes, creds, *p33bPhases, *p33Via, *p33bVia2)
		return
	}
	if *fv1 {
		probeFV1(nodes, creds, *fv1Phases, *p32Via)
		return
	}
	if *p32 {
		probeP32(nodes, creds, *p32Phases, *p32Via, *p32Node2, *p32Cam)
		return
	}
	if *p21dev {
		probeP21Dev(nodes, creds, *p21devPhases)
		return
	}
	if *lc {
		probeLineCross(nodes, creds, *lcChannel)
		return
	}
	if *w5 {
		probeW5(nodes, creds, *node, *w5N, *w5Bind)
		return
	}
	if *archCtxProbe {
		probeArchiveContextUID(nodes, creds)
		return
	}
	if *drvParamsNew != "" {
		probeDrvParamsNew(nodes, creds, *drvParamsNew)
		return
	}
	if *streamBind {
		probeStreamBinding(nodes, creds)
		return
	}
	if *rightsDrop {
		probeRightsDrop(nodes, creds, *rightsDropTwo, *rightsDropEmb)
		return
	}
	if *rightsDel {
		probeRightsDel(nodes, creds, *rightsDelNode2)
		return
	}
	if *edgeUnsetAPs != "" {
		edgeUnset(nodes, creds, strings.Split(*edgeUnsetAPs, ","))
		return
	}
	if *e2 {
		probeE2(nodes, creds, *e2Phases, *e2CacheWait)
		return
	}
	if *edge {
		probeEdge(nodes, creds)
		return
	}
	if *r2 {
		probeR2(nodes, creds)
		return
	}
	if *r1 {
		n := *node
		if n == "" {
			n = "Node1"
		}
		probeR1(nodes, creds, n, *r1CC)
		return
	}
	if *licEdge {
		probeLicEdge(nodes, creds, ".run/licedge", *licEdgeEnable, *licEdgeUntil)
		return
	}
	if *d1Ident {
		probeD1Ident(nodes, creds, ".run/d1")
		return
	}
	if *c2 {
		probeC2(nodes, creds)
		return
	}
	if *d2 {
		probeD2(nodes, creds, ".run/d2", *d2Phases, *d2Auth, *d2Cycles, *d2Hold)
		return
	}
	if *d1 {
		probeD1(nodes, creds, ".run/d1")
		return
	}
	if *o1Live {
		probeO1Live(nodes, creds)
		return
	}
	if *d1Live {
		probeD1Live(nodes, creds)
		return
	}
	switch *c1 {
	case "before":
		probeC1Before(nodes, creds, ".run/c1")
		return
	case "restore":
		probeC1Restore(nodes, creds, ".run/c1", *c1Wait)
		return
	case "":
	default:
		fail("-c1: before или restore")
	}
	if *o1 {
		probeO1(nodes, creds, ".run/o1", *o1Hold)
		return
	}
	if *licRead {
		probeLicRead(nodes, creds)
		return
	}
	if *scA2 {
		probeSCA2(nodes, creds, ".run/sca2", *scA2Repeats)
		return
	}
	if *m1 {
		probeM1(nodes, creds, ".run/m1", *m1Phases)
		return
	}
	if *z1 {
		z1T2Manual = *t2Manual
		ph := *z1Phases
		if ph == "" {
			ph = "template,create,streams,edit,bind,remove,dup,mainst,batch"
		}
		probeZ1(nodes, creds, ".run/z1", ph)
		return
	}
	if *kvK1 != "" {
		out := *kvK1Out
		if out == "" {
			out = ".run/k1/" + *kvK1 + ".jsonl"
		}
		probeKVK1(nodes, creds, *kvK1, out, *kvK1N, *kvK1KB)
		return
	}
	if *eventsWrite != "" {
		probeEventsWrite(addr, name, nodes["CONFIGURATOR_NGP_CA_FILE"], creds, *eventsOut, *eventsWrite, *floodN)
		return
	}
	if *events {
		probeEvents(addr, name, nodes["CONFIGURATOR_NGP_CA_FILE"], creds, *eventsOut, *eventsFilter, *eventsDur, *eventsKA)
		return
	}
	cc := dial(addr, name, nodes["CONFIGURATOR_NGP_CA_FILE"])
	defer cc.Close()
	if *authWave {
		probeAuth(cc, creds, *authHold)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	auth := authpb.NewAuthenticationServiceClient(cc)

	token := login(ctx, auth, "администратор З-1", creds["CONFIGURATOR_DEV_NGP_USER"], creds["CONFIGURATOR_DEV_NGP_PASSWORD"])
	sysToken := login(ctx, auth, "системный аккаунт К-32", creds["CONFIGURATOR_SYSTEM_NGP_USER"], creds["CONFIGURATOR_SYSTEM_NGP_PASSWORD"])
	if token == "" {
		fail("вход администратора не удался")
	}
	actx := metadata.AppendToOutgoingContext(ctx, "auth_token", token)
	narrow := func() string {
		u, pw := creds["CONFIGURATOR_STAND_NARROW_NGP_USER"], creds["CONFIGURATOR_STAND_NARROW_NGP_PASSWORD"]
		if u == "" || pw == "" {
			fail("узкая учётка: логин или пароль не заданы в deploy/stand.env")
		}
		t := login(ctx, auth, "узкая учётка С-7", u, pw)
		if t == "" {
			fail("вход узкой учётки не удался")
		}
		return t
	}
	if *perms {
		sec := securitypb.NewSecurityServiceClient(cc)
		probePerms(actx, sec, "администратор З-1")
		probePerms(metadata.AppendToOutgoingContext(ctx, "auth_token", narrow()), sec, "узкая учётка С-7")
		return
	}
	if *dumpDir != "" {
		dumpToken, who := token, name
		switch *dumpAs {
		case "":
		case "narrow":
			dumpToken, who = narrow(), name+".u1"
		default:
			fail("-as: неизвестная учётка %q", *dumpAs)
		}
		dctx, dcancel := context.WithTimeout(metadata.AppendToOutgoingContext(context.Background(), "auth_token", dumpToken), 5*time.Minute)
		defer dcancel()
		probeDump(dctx, cc, who, *dumpDir)
		return
	}
	if *meTiming > 0 {
		probeMeTiming(actx, securitypb.NewSecurityServiceClient(cc), tzpb.NewTimeZoneManagerClient(cc), *meTiming)
		return
	}
	if *generic {
		probeGeneric(actx, genericpb.NewGenericSettingsServiceClient(cc))
		return
	}
	if *kvRead {
		probeKVRead(actx, configpb.NewSharedKVStorageServiceClient(cc))
		return
	}
	if *kvChars {
		probeKVChars(actx, configpb.NewSharedKVStorageServiceClient(cc))
		return
	}
	if *kvTest {
		probeKV(actx, configpb.NewSharedKVStorageServiceClient(cc))
		return
	}
	if *catalog != "" {
		dc := configpb.NewDevicesCatalogClient(cc)
		vendors, err := dc.ListVendors(actx, &configpb.ListVendorsRequest{Filter: *catalog, PageSize: 1000})
		if err != nil {
			fail("ListVendors: %v", err)
		}
		fmt.Printf("== DevicesCatalog.ListVendors filter=%q: %v\n", *catalog, vendors.GetVendors())
		for _, v := range vendors.GetVendors() {
			d, err := dc.ListDevices(actx, &configpb.ListDevicesRequest{Vendor: v, PageSize: 1000})
			if err != nil {
				fmt.Printf("ListDevices %s: %v\n", v, err)
				continue
			}
			for _, dev := range d.GetDevices() {
				fmt.Printf("  %s / %s categories=%v traits=%v\n", dev.GetVendor(), dev.GetModel(), dev.GetCategories(), dev.GetTraits())
			}
		}
		return
	}
	if *license {
		r, err := licensepb.NewLicenseServiceClient(cc).GetDomainLicenseKeyInfo(actx, &licensepb.GetDomainLicenseKeyInfoRequest{})
		if err != nil {
			fail("GetDomainLicenseKeyInfo: %v", err)
		}
		fmt.Println("== LicenseService.GetDomainLicenseKeyInfo")
		for _, n := range r.GetResponses() {
			if f := n.GetRpcFailure(); f != nil {
				fmt.Printf("узел %s: ошибка %d %s\n", n.GetNode(), f.GetCode(), f.GetMessage())
				continue
			}
			k := n.GetKeyInfo()
			serial := k.GetSerialNumber() != ""
			k.SerialNumber = ""
			fmt.Printf("узел %s: серийный номер задан=%v\n%s\n", n.GetNode(), serial, protojson.Format(k))
		}
		return
	}
	if *users {
		probeUsers(actx, securitypb.NewSecurityServiceClient(cc))
		actas := creds["CONFIGURATOR_TEST_ACTAS_PASSWORD"]
		if actas == "" {
			fmt.Println("пароль второго администратора не задан: вход с паролем З-1 (В-82)")
			actas = creds["CONFIGURATOR_DEV_NGP_PASSWORD"]
		}
		if u := creds["CONFIGURATOR_TEST_ACTAS_USER"]; u != "" {
			login(ctx, auth, "второй администратор actAs", u, actas)
		}
		if u, pw := creds["CONFIGURATOR_STAND_NARROW_NGP_USER"], creds["CONFIGURATOR_STAND_NARROW_NGP_PASSWORD"]; u != "" && pw != "" {
			login(ctx, auth, "узкая учётка С-7", u, pw)
		} else {
			fmt.Println("узкая учётка: логин или пароль не заданы в deploy/stand.env, вход не проверен")
		}
		return
	}
	if *backupNode != "" {
		if *backupOut == "" {
			fail("для -backup нужен -backup-out")
		}
		probeBackup(actx, maintpb.NewConfigurationManagerClient(cc), *backupNode, *backupOut)
		return
	}
	if *drvParams != "" {
		probeDrvParams(actx, configpb.NewConfigurationServiceClient(cc), strings.Split(*drvParams, ","))
		return
	}
	if *factory != "" {
		probeFactory(actx, configpb.NewConfigurationServiceClient(cc), *factory, *factoryType, *factoryProp)
		return
	}
	if *addNode != "" {
		dm := domainpb.NewDomainManagerClient(cc)
		r, err := dm.AddNode(actx, &domainpb.AddNodeRequest{NodeName: *addNode})
		show("DomainManager.AddNode "+*addNode, r, err)
		en, err := dm.EnumerateNodes(actx, &domainpb.EnumerateNodesRequest{})
		show("DomainManager.EnumerateNodes после AddNode", en, err)
		return
	}
	if *units {
		cfg := configpb.NewConfigurationServiceClient(cc)
		listRoot(actx, cfg, int32(*mask), nil)
		listRoot(actx, cfg, int32(*mask), []string{"root"})
		fmt.Printf("== ConfigurationService.ListUnits unit_uids=[] display_mode=%d (унарный)\n", *mask)
		r, err := cfg.ListUnits(actx, &configpb.ListUnitsRequest{DisplayMode: int32(*mask)})
		if err != nil {
			fail("ListUnits: %v", err)
		}
		fmt.Printf("units=%d not_found=%v unreachable=%v\n", len(r.GetUnits()), r.GetNotFoundObjects(), r.GetUnreachableObjects())
		for _, u := range r.GetUnits() {
			printUnit(u, 0)
		}
		return
	}

	dom := domainpb.NewDomainServiceClient(cc)
	v, err := dom.GetVersion(actx, &domainpb.GetVersionRequest{})
	show("DomainService.GetVersion", v, err)
	hp, err := dom.GetHostPlatformInfo(actx, &domainpb.GetHostPlatformInfoRequest{})
	if hp != nil {
		hp.HostSystemIntegrityInfo = nil // длинный список файлов; к П-С-1 не относится
	}
	show("DomainService.GetHostPlatformInfo (без host_system_integrity_info)", hp, err)
	checkStandPin(hp.GetServerVersion())
	ln, err := dom.ListNodes(actx, &domainpb.ListNodesRequest{})
	show("DomainService.ListNodes", ln, err)
	en, err := domainpb.NewDomainManagerClient(cc).EnumerateNodes(actx, &domainpb.EnumerateNodesRequest{})
	show("DomainManager.EnumerateNodes", en, err)

	for who, tok := range map[string]string{"администратор З-1": token, "системный аккаунт К-32": sysToken} {
		if tok == "" {
			continue
		}
		fmt.Printf("== продление %s (RenewSession)\n", who)
		r, err := auth.RenewSession(metadata.AppendToOutgoingContext(ctx, "auth_token", tok), &authpb.RenewSessionRequest{})
		if err != nil {
			fmt.Printf("ошибка gRPC: %v\n", err)
			continue
		}
		fmt.Printf("error_code=%v; roles_ids=%v; expires_in=%d\n", r.GetErrorCode(), r.GetRolesIds(), r.GetExpiresIn())
		printClaims(r.GetTokenValue())
	}
}

// listRoot повторяет запрос индекса: ListUnitsStream без uid (internal/ngp/units.go:57-63).
func listRoot(ctx context.Context, cfg configpb.ConfigurationServiceClient, mask int32, rootUIDs []string) {
	fmt.Printf("== ConfigurationService.ListUnitsStream unit_uids=%v display_mode=%d\n", rootUIDs, mask)
	stream, err := cfg.ListUnitsStream(ctx, &configpb.ListUnitsStreamRequest{UnitUids: rootUIDs, PortionSize: 1000, DisplayMode: mask})
	if err != nil {
		fail("открытие потока: %v", err)
	}
	for n := 1; ; n++ {
		resp, err := stream.Recv()
		if err != nil {
			fmt.Printf("конец потока после %d сообщений: %v\n", n-1, err)
			return
		}
		fmt.Printf("сообщение %d: units=%d not_found=%v unreachable=%v\n", n, len(resp.GetUnits()),
			resp.GetNotFoundObjects(), resp.GetUnreachableObjects())
		for _, u := range resp.GetUnits() {
			printUnit(u, 0)
		}
	}
}

func printUnit(u *configpb.UnitDescriptor, depth int) {
	fmt.Printf("%s- type=%q uid=%q display_name=%q children=%d\n", strings.Repeat("  ", depth+1),
		u.GetType(), u.GetUid(), u.GetDisplayName(), len(u.GetUnits()))
	if depth < 2 {
		for _, c := range u.GetUnits() {
			printUnit(c, depth+1)
		}
	}
}

// checkStandPin сверяет server_version стенда с tests/stand/PIN (В-83: пин стенда
// закрепляется отдельно от proto/ngp/PIN).
func checkStandPin(serverVersion string) {
	pin := readEnv("tests/stand/PIN")
	want := pin["server_version"]
	if serverVersion == want {
		fmt.Printf("пин стенда: совпадает (%s)\n", want)
		return
	}
	fmt.Printf("пин стенда: НЕ совпадает — стенд %q, tests/stand/PIN %q; сборку стенда обновил владелец? обнови пин и сверь proto\n",
		serverVersion, want)
}

// probeKV проверяет, какие коммиты SharedKV реальный NGP принимает (BUSY при захвате операции, С0).
func probeKV(ctx context.Context, kv configpb.SharedKVStorageServiceClient) {
	commitPrefix := func(title, prefix string, set []*configpb.SharedKVRecord, removed []*configpb.SharedKVRecordInfo) {
		r, err := kv.Commit(ctx, &configpb.SharedKVCommitRequest{Prefix: prefix, Set: set, Removed: removed})
		if err != nil {
			fmt.Printf("%s: ошибка gRPC %v\n", title, err)
			return
		}
		fmt.Printf("%s: error_code=%v updated=%v\n", title, r.GetErrorCode(), r.GetUpdated())
	}
	commit := func(title string, set []*configpb.SharedKVRecord, removed []*configpb.SharedKVRecordInfo) *configpb.SharedKVCommitResponse {
		r, err := kv.Commit(ctx, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: set, Removed: removed})
		if err != nil {
			fmt.Printf("%s: ошибка gRPC %v\n", title, err)
			return nil
		}
		fmt.Printf("%s: error_code=%v updated=%v\n", title, r.GetErrorCode(), r.GetUpdated())
		return r
	}
	rec := func(key, rev, val string) *configpb.SharedKVRecord {
		return &configpb.SharedKVRecord{Key: key, Revision: rev, Value: []byte(val)}
	}
	r1 := commit("1. новый ключ, пустая ревизия", []*configpb.SharedKVRecord{rec("probe/a", "", `{"v":1}`)}, nil)
	commit("2. тот же ключ снова с пустой ревизией", []*configpb.SharedKVRecord{rec("probe/a", "", `{"v":2}`)}, nil)
	if r1 != nil && len(r1.GetUpdated()) == 1 {
		commit("3. тот же ключ с верной ревизией", []*configpb.SharedKVRecord{rec("probe/a", r1.GetUpdated()[0].GetRevision(), `{"v":3}`)}, nil)
	}
	commit("4. два новых ключа одним коммитом", []*configpb.SharedKVRecord{rec("probe/b", "", `{}`), rec("probe/c", "", `{}`)}, nil)
	commit("5. новый ключ во вложенном пути", []*configpb.SharedKVRecord{rec("probe/op/x-1", "", `{}`)}, nil)
	flat := commit("7. плоский ключ без /, пустая ревизия", []*configpb.SharedKVRecord{rec("probe-flat", "", `{"v":1}`)}, nil)
	commit("8. плоский ключ, ревизия 0.0.0.0.0", []*configpb.SharedKVRecord{rec("probe-zero", "0.0.0.0.0", `{"v":1}`)}, nil)
	commit("9. вложенный ключ, ревизия 0.0.0.0.0", []*configpb.SharedKVRecord{rec("probe/zero", "0.0.0.0.0", `{"v":1}`)}, nil)
	if flat != nil && len(flat.GetUpdated()) == 1 {
		commit("10. плоский ключ с верной ревизией", []*configpb.SharedKVRecord{rec("probe-flat", flat.GetUpdated()[0].GetRevision(), `{"v":2}`)}, nil)
	}
	dot := commit("13. ключ с точкой: probe.a", []*configpb.SharedKVRecord{rec("probe.a", "", `{"v":1}`)}, nil)
	if dot != nil && len(dot.GetUpdated()) == 1 {
		commit("14. probe.a с верной ревизией", []*configpb.SharedKVRecord{rec("probe.a", dot.GetUpdated()[0].GetRevision(), `{"v":2}`)}, nil)
		commit("15. probe.a с устаревшей ревизией (ждём EConflict)", []*configpb.SharedKVRecord{rec("probe.a", dot.GetUpdated()[0].GetRevision(), `{"v":3}`)}, nil)
	}
	commit("16. две точки: op.x.1", []*configpb.SharedKVRecord{rec("op.x.1", "", `{}`)}, nil)
	commit("17. точка и /: probe/x.y", []*configpb.SharedKVRecord{rec("probe/x.y", "", `{}`)}, nil)
	commit("18. два ключа с точкой одним коммитом", []*configpb.SharedKVRecord{rec("multi.1", "", `{}`), rec("multi.2", "", `{}`)}, nil)
	commit("19. удаление ключей с точкой", nil, []*configpb.SharedKVRecordInfo{{Key: "probe.a"}, {Key: "op.x.1"}, {Key: "multi.1"}, {Key: "multi.2"}})
	commitPrefix("11. как клиент AxxonNext: префикс AppData, плоский ключ", "AppData", []*configpb.SharedKVRecord{rec("configurator-probe", "", `{}`)}, nil)
	commitPrefix("12. удаление ключа под AppData", "AppData", nil, []*configpb.SharedKVRecordInfo{{Key: "configurator-probe"}})
	commit("6. удаление пробных ключей", nil, []*configpb.SharedKVRecordInfo{{Key: "probe/a"}, {Key: "probe/b"}, {Key: "probe/c"}, {Key: "probe/op/x-1"}, {Key: "probe-flat"}, {Key: "probe-zero"}, {Key: "probe/zero"}})
}

// probeKVRead повторяет чтения клиента AxxonNext (axxonnext.ui SharedKVStorage.cs:53-64):
// имена под пустым префиксом и ревизии ключей в урезанном виде.
func probeKVRead(ctx context.Context, kv configpb.SharedKVStorageServiceClient) {
	read := func(title, prefix string, view configpb.ESharedKVRecordView, keys ...string) {
		req := &configpb.GetRecordsStreamRequest{Prefix: prefix, View: view, ChunkSizeKb: 1024}
		for _, k := range keys {
			req.Items = append(req.Items, &configpb.SharedKVRecordInfo{Key: k})
		}
		stream, err := kv.GetRecordsStream(ctx, req)
		if err != nil {
			fmt.Printf("%s: ошибка %v\n", title, err)
			return
		}
		fmt.Printf("== %s (prefix=%q, keys=%v)\n", title, prefix, keys)
		for n := 0; n < 200; n++ {
			r, err := stream.Recv()
			if err != nil {
				fmt.Printf("  конец: %v\n", err)
				return
			}
			if r.GetChunkIndex() == 0 {
				fmt.Printf("  key=%q revision=%q total=%d\n", r.GetInfo().GetKey(), r.GetInfo().GetRevision(), r.GetTotalSizeBytes())
			}
		}
	}
	read("все имена", "", configpb.ESharedKVRecordView_ESHKV_STRIPPED)
	read("ревизия несуществующего ключа", "configurator", configpb.ESharedKVRecordView_ESHKV_STRIPPED, "probe/a")
}

// probeGeneric проверяет запись GenericSettingsService на стенде с хранилищем Consul (Ф-7).
func probeGeneric(ctx context.Context, gs genericpb.GenericSettingsServiceClient) {
	const probeContext = "5f0c1e2a-7b3d-4c8e-9a10-c0f1g0000001"
	ctxID := strings.Replace(probeContext, "g", "a", 1) // UUID пробы, заведомо не занятый
	values := func(n float64) *structpb.Struct {
		s, _ := structpb.NewStruct(map[string]any{"probe": "configurator", "n": n, "nested": map[string]any{"ok": true}})
		return s
	}
	save := func(title, rev string, n float64) string {
		r, err := gs.SaveSettings(ctx, &genericpb.SaveSettingsRequest{
			Settings: &genericpb.Settings{Info: &genericpb.SettingsInfo{Context: ctxID, Revision: rev}, Values: values(n)},
			Scope:    genericpb.ESettingsScope_SETTINGS_SCOPE_GLOBAL,
		})
		if err != nil {
			fmt.Printf("%s: ошибка gRPC %v\n", title, err)
			return ""
		}
		fmt.Printf("%s: result=%v updated=%v\n", title, r.GetResult(), r.GetUpdated())
		return r.GetUpdated().GetRevision()
	}
	get := func(title string) {
		r, err := gs.GetSettings(ctx, &genericpb.GetSettingsRequest{Context: ctxID, Scope: genericpb.ESettingsScope_SETTINGS_SCOPE_GLOBAL})
		if err != nil {
			fmt.Printf("%s: ошибка gRPC %v\n", title, err)
			return
		}
		fmt.Printf("%s: info=%v values=%v\n", title, r.GetSettings().GetInfo(), r.GetSettings().GetValues().AsMap())
	}
	fmt.Printf("context=%s\n", ctxID)
	get("0. чтение до записи")
	rev1 := save("1. новая запись, пустая ревизия", "", 1)
	get("2. чтение")
	save("3. повтор с пустой ревизией (ждём CONFLICT)", "", 2)
	save("4. повтор со старой ревизией (ждём CONFLICT после шага 5)", rev1, 3)
	save("5. повтор с устаревшей ревизией", rev1, 4)
	get("6. чтение")
	r, err := gs.RemoveSettings(ctx, &genericpb.RemoveSettingsRequest{
		ToRemove: &genericpb.SettingsInfo{Context: ctxID}, Scope: genericpb.ESettingsScope_SETTINGS_SCOPE_GLOBAL})
	fmt.Printf("7. удаление: result=%v err=%v\n", r.GetResult(), err)
	get("8. чтение после удаления")
}

// probeKVChars пишет по одному ключу на символ и сверяет имена при чтении (кодирование ключей, Ф-7).
func probeKVChars(ctx context.Context, kv configpb.SharedKVStorageServiceClient) {
	keys := []string{"k.plain", "k.ops%2Fop-1", "k.a_b", "k.a-b", "k.a:b", "k.a~b", "k.A=B", "k.a+b", "k.a b", "k.0123abcdef", "k.a%2Eb", "k.a,b"}
	written := map[string]bool{}
	for _, key := range keys {
		r, err := kv.Commit(ctx, &configpb.SharedKVCommitRequest{Prefix: "configurator",
			Set: []*configpb.SharedKVRecord{{Key: key, Value: []byte("{}")}}})
		switch {
		case err != nil:
			fmt.Printf("%-16q ошибка gRPC %v\n", key, err)
		case r.GetErrorCode() != configpb.SharedKVCommitResponse_EOK:
			fmt.Printf("%-16q %v\n", key, r.GetErrorCode())
		default:
			got := ""
			if len(r.GetUpdated()) == 1 {
				got = r.GetUpdated()[0].GetKey()
			}
			written[key] = true
			fmt.Printf("%-16q EOK, ответ Commit — %q\n", key, got)
		}
	}
	stream, err := kv.GetRecordsStream(ctx, &configpb.GetRecordsStreamRequest{Prefix: "configurator", View: configpb.ESharedKVRecordView_ESHKV_STRIPPED})
	if err != nil {
		fail("чтение: %v", err)
	}
	var removed []*configpb.SharedKVRecordInfo
	for {
		r, err := stream.Recv()
		if err != nil {
			break
		}
		if r.GetChunkIndex() == 0 {
			k := r.GetInfo().GetKey()
			fmt.Printf("чтение: %q записан=%v\n", k, written[k])
			removed = append(removed, &configpb.SharedKVRecordInfo{Key: k})
		}
	}
	r, err := kv.Commit(ctx, &configpb.SharedKVCommitRequest{Prefix: "configurator", Removed: removed})
	fmt.Printf("удаление %d ключей: %v %v\n", len(removed), r.GetErrorCode(), err)
}

// probeFactory печатает свойства factory объекта и значения их перечислений.
// NGP: ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:681-712 — перечисление archiveBinding.
func probeFactory(ctx context.Context, cfg configpb.ConfigurationServiceClient, uid, unitType, prop string) {
	stream, err := cfg.ListUnitsStream(ctx, &configpb.ListUnitsStreamRequest{
		UnitUids: []string{uid}, DisplayMode: int32(configpb.EUnitDisplayMode_VM_WITH_FACTORY),
	})
	if err != nil {
		fail("ListUnitsStream: %v", err)
	}
	for {
		resp, err := stream.Recv()
		if err != nil {
			if err != io.EOF {
				fail("ListUnitsStream: %v", err)
			}
			return
		}
		for _, unit := range resp.GetUnits() {
			for _, f := range unit.GetFactory() {
				if unitType != "" && f.GetType() != unitType {
					continue
				}
				fmt.Printf("== factory %s у %s\n", f.GetType(), unit.GetUid())
				for _, p := range f.GetProperties() {
					if prop != "" && p.GetId() != prop {
						continue
					}
					fmt.Printf("  %s\n", p.GetId())
					for _, item := range p.GetEnumConstraint().GetItems() {
						fmt.Printf("    %q — %q\n", item.GetValueString(), item.GetName())
					}
				}
			}
		}
	}
}

// probeBackup сохраняет резервную копию узла частями потока CollectBackup.
// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationManager.cpp:106-126,172-207 — копия создаётся синхронно и отдаётся частями.
func probeBackup(ctx context.Context, cm maintpb.ConfigurationManagerClient, node, out string) {
	stream, err := cm.CollectBackup(ctx, &maintpb.CollectBackupRequest{
		Type: []maintpb.CollectBackupRequest_EBackupType{maintpb.CollectBackupRequest_LOCAL, maintpb.CollectBackupRequest_SHARED},
		Node: node,
	})
	if err != nil {
		fail("CollectBackup: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
		fail("каталог копии: %v", err)
	}
	f, err := os.OpenFile(out, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		fail("файл копии: %v", err)
	}
	defer f.Close()
	var total, written uint64
	chunks := 0
	for {
		resp, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			fail("CollectBackup: %v", err)
		}
		total = resp.GetTotalSizeBytes()
		n, err := f.Write(resp.GetChunkData())
		if err != nil {
			fail("запись копии: %v", err)
		}
		written += uint64(n)
		chunks++
	}
	fmt.Printf("CollectBackup %s: частей %d, записано %d байт из %d, файл %s\n", node, chunks, written, total, out)
}

// probeUsers печатает роли и пользователей каждой роли. Пароли NGP не отдаёт.
func probeUsers(ctx context.Context, sec securitypb.SecurityServiceClient) {
	roles, err := sec.ListRoles(ctx, &securitypb.ListRolesRequest{PageSize: 100})
	if err != nil {
		fail("ListRoles: %v", err)
	}
	for _, role := range roles.GetRoles() {
		fmt.Printf("роль %q id=%s timezone=%q\n", role.GetName(), role.GetIndex(), role.GetTimezoneId())
		list, err := sec.ListUsers(ctx, &securitypb.ListUsersRequest{RoleIds: []string{role.GetIndex()}, PageSize: 100})
		if err != nil {
			fmt.Printf("  ListUsers: %v\n", err)
			continue
		}
		for _, u := range list.GetUsers() {
			fmt.Printf("  пользователь %q id=%s enabled=%v expires=%q locked_till=%q\n",
				u.GetLogin(), u.GetIndex(), u.GetEnabled(), u.GetDateExpires(), u.GetLockedTill())
		}
	}
}

// probeMeTiming замеряет оба вызова ngp.Conn.Me (internal/ngp/me.go:30, :34) по отдельности.
func probeMeTiming(ctx context.Context, sec securitypb.SecurityServiceClient, tz tzpb.TimeZoneManagerClient, n int) {
	fmt.Println("== /me: время вызовов")
	for i := range n {
		start := time.Now()
		_, errCfg := sec.GetRestrictedConfig(ctx, &securitypb.GetRestrictedConfigRequest{})
		cfg := time.Since(start)
		start = time.Now()
		resp, errTZ := tz.GetTimeZone(ctx, &tzpb.GetTimeZoneRequest{})
		zone := time.Since(start)
		fmt.Printf("%d: GetRestrictedConfig %v (%v), GetTimeZone %v (%v) timezone_id=%q timezone_name=%q\n", i+1,
			cfg.Round(time.Millisecond), errCfg, zone.Round(time.Millisecond), errTZ,
			resp.GetCurrentTimezone().GetTimezoneId(), resp.GetCurrentTimezone().GetTimezoneName())
	}
}

// probePerms печатает глобальные права и ограниченную конфигурацию текущей учётки (волна Ч3, П11-8).
func probePerms(ctx context.Context, sec securitypb.SecurityServiceClient, who string) {
	fmt.Printf("== %s: ListUserGlobalPermissions\n", who)
	gp, err := sec.ListUserGlobalPermissions(ctx, &emptypb.Empty{})
	if err != nil {
		fmt.Printf("ошибка gRPC: %v\n", err)
	} else {
		fmt.Println(protojson.Format(gp))
	}
	fmt.Printf("== %s: GetRestrictedConfig\n", who)
	rc, err := sec.GetRestrictedConfig(ctx, &securitypb.GetRestrictedConfigRequest{})
	if err != nil {
		fmt.Printf("ошибка gRPC: %v\n", err)
	} else {
		fmt.Println(protojson.Format(rc))
	}
}

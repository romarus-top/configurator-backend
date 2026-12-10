package opstep

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/opplan"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/unitid"
)

type createHeader struct {
	Kind       string         `json:"kind"`
	Name       string         `json:"name"`
	Properties map[string]any `json:"properties"`
}

func parseCreateHeader(item oprec.Item) (createHeader, error) {
	var body createHeader
	if err := json.Unmarshal(item.Req, &body); err != nil {
		return createHeader{}, err
	}
	if body.Properties == nil {
		body.Properties = map[string]any{}
	}
	return body, nil
}

func (s *Stepper) prepareCamera(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, body createHeader) (oprun.Prepared, error) {
	owner := "op/" + op.ID
	identifier, _ := body.Properties["identifier"].(string)
	auto := identifier == ""
	// З1-1: номер мог занять объект, которого индекс не видит (индекс устарел, камеру создал другой
	// клиент). NGP такое создание отклоняет через ~14 с, после таймаута вызова 3 с исход неизвестен,
	// а поиск по display_id (findCreatedRoot) принял бы чужое устройство за созданное.
	// Поэтому номера устройств узла читаются из NGP до резерва.
	taken, err := s.nodeDisplayIDs(ctx, conn, item.TargetID)
	if errors.Is(err, errNodeUnreachable) {
		// В-Б4: индекс считает узел живым, а NGP — нет. Шаг отвечает, как при выпавшем узле.
		result := failResult(item, "SERVER_OFFLINE", nil)
		return oprun.Prepared{Final: &result}, nil
	}
	if err != nil {
		return oprun.Prepared{}, err
	}
	if missing, err := s.archiveRemovedInNGP(ctx, conn, body.Properties); err != nil {
		return oprun.Prepared{}, err
	} else if missing {
		result := failResult(item, "VALIDATION_FAILED", map[string]any{"field": "/properties/archiveId"})
		return oprun.Prepared{Final: &result}, nil
	}
	reserved := 0
	if auto {
		// Номер, занятый в NGP, держится резервом шага, пока NextFree не предложит свободный:
		// иначе NextFree отдавал бы его снова. Резервы пропущенных номеров снимаются.
		var skipped []int
		defer func() {
			for _, n := range skipped {
				_ = unitid.Release(ctx, conn, n, owner)
			}
		}()
		for {
			n, err := unitid.NextFree(ctx, s.idx, conn)
			if err != nil {
				return oprun.Prepared{}, err
			}
			if err := unitid.Reserve(ctx, conn, n, owner); err != nil {
				if !errors.Is(err, unitid.ErrConflict) {
					return oprun.Prepared{}, err
				}
				continue
			}
			if taken[strconv.Itoa(n)] {
				skipped = append(skipped, n)
				continue
			}
			reserved = n
			break
		}
	} else {
		n, err := strconv.Atoi(identifier)
		if err != nil || n < 1 {
			result := failResult(item, "VALIDATION_FAILED", map[string]any{"field": "/properties/identifier"})
			return oprun.Prepared{Final: &result}, nil
		}
		if s.identifierExists(identifier) || taken[strconv.Itoa(n)] {
			result := failResult(item, "IDENTIFIER_TAKEN", map[string]any{"field": "/properties/identifier"})
			return oprun.Prepared{Final: &result}, nil
		}
		if err := unitid.Reserve(ctx, conn, n, owner); err != nil {
			if errors.Is(err, unitid.ErrConflict) {
				result := failResult(item, "IDENTIFIER_TAKEN", map[string]any{"field": "/properties/identifier"})
				return oprun.Prepared{Final: &result}, nil
			}
			return oprun.Prepared{}, err
		}
		reserved = n
	}
	// ADR-020, п. 6: Probe не резервирует лицензию и выполняется до added.
	// З3-2 (решение владельца 2026-11-30): выключенной камере лицензия не нужна — её берёт запуск
	// драйвера, а не запись конфигурации (../ngp.axxon/mmss/DeviceIpint_3/DeviceIpintApp.cpp:127-160).
	if !boolOr(body.Properties["enabled"], true) {
		return oprun.Prepared{Before: []string{"identifier:" + strconv.Itoa(reserved)}}, nil
	}
	possible, err := conn.IsPossibleToLaunch(ctx, "DeviceIpint", 1)
	if errors.Is(err, ngp.ErrLicenseInactive) {
		// З3-2: служба лицензий не работает — не исчерпание; удаление камер пользователю не поможет.
		_ = unitid.Release(ctx, conn, reserved, owner)
		result := failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "licenseServiceInactive"})
		return oprun.Prepared{Final: &result}, nil
	}
	if err != nil {
		return oprun.Prepared{}, err
	}
	if !possible {
		_ = unitid.Release(ctx, conn, reserved, owner)
		result := failResult(item, "LICENSE_EXCEEDED", nil)
		return oprun.Prepared{Final: &result}, nil
	}
	return oprun.Prepared{Before: []string{"identifier:" + strconv.Itoa(reserved)}}, nil
}

// archiveRemovedInNGP — хранилище archiveId есть в индексе шага, но NGP его не знает (вопрос В3
// ADR-024, решение владельца 2026-11-30). Так бывает, когда хранилище удалили на другом экземпляре,
// а событие ещё не дошло. AddDevice с archiveBinding удалённого хранилища роняет NativeBL узла:
// AcquireExistingState оставляет пустое состояние (../ngp.axxon/BL/NativeBL/BatchLoader.h:185-192),
// force_add_units проглатывает отказ (../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2779-2785),
// а FlushChangedStates разыменовывает пустой указатель (../ngp.axxon/BL/NativeBL/BatchLoader.cpp:527-530;
// стенд — docs/dev-notes/работа/stalearch_stand.out.txt:33-37). Окно между чтением и AddDevice остаётся.
// Хранилище, которого нет в индексе, отклоняет ещё проверка запроса (unitcreate, x-ref).
func (s *Stepper) archiveRemovedInNGP(ctx context.Context, conn *ngp.Conn, properties map[string]any) (bool, error) {
	archiveID, _ := properties["archiveId"].(string)
	if archiveID == "" {
		return false, nil
	}
	entry, err := s.idx.Get(archiveID)
	if err != nil || entry.Kind != "archive.local" || entry.NGPUID == "" {
		return false, nil
	}
	units, notFound, _, err := conn.ListUnitsStream(ctx, []string{entry.NGPUID}, 0)
	if err != nil {
		return false, err
	}
	return len(notFound) > 0 && len(units) == 0, nil
}

// errNodeUnreachable — NGP отдал узел шага в unreachable_objects.
var errNodeUnreachable = errors.New("узел NGP недоступен")

// nodeDisplayIDs — номера устройств узла target по чтению NGP, а не по индексу (З1-1).
// Номер — display_id дескриптора (../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:307)
// либо свойство display_id, как его сверяет findCreatedRoot.
// Выпавший и свободный узел NGP по uid отдаёт в unreachable_objects (Ч2-2,
// docs/dev-notes/работа/stand_ch2_read.out.txt:23-24): тогда errNodeUnreachable, а не пустой
// список, иначе проверка З1-1 молча не работает (В-Б4).
func (s *Stepper) nodeDisplayIDs(ctx context.Context, conn *ngp.Conn, targetID string) (map[string]bool, error) {
	units, _, unreachable, err := conn.ListUnitsStream(ctx, []string{s.serverNode(targetID)}, 5)
	if err != nil {
		return nil, err
	}
	if len(unreachable) > 0 {
		return nil, errNodeUnreachable
	}
	taken := map[string]bool{}
	for _, root := range units {
		for _, child := range root.Children {
			if child.Type != "DeviceIpint" {
				continue
			}
			if id := deviceDisplayID(child); id != "" {
				taken[id] = true
			}
		}
	}
	return taken, nil
}

// deviceDisplayID — номер устройства NGP: поле дескриптора, а без него — свойство display_id.
func deviceDisplayID(unit ngp.Unit) string {
	if unit.DisplayID != "" {
		return unit.DisplayID
	}
	id, _ := unit.Properties["display_id"].(string)
	return id
}

func (s *Stepper) identifierExists(identifier string) bool {
	cursor := ""
	for {
		page, err := s.idx.List(index.Filter{}, cursor, 1000)
		if err != nil {
			return false
		}
		for _, item := range page.Items {
			if item.Entry.Kind != "camera" {
				continue
			}
			value, _ := item.Entry.Properties["identifier"].(string)
			if value == "" {
				value, _ = item.Entry.Properties["short"].(string)
			}
			if value == identifier {
				return true
			}
		}
		if page.NextCursor == "" {
			return false
		}
		cursor = page.NextCursor
	}
}

func reservedIdentifier(before []string) string {
	for _, value := range before {
		if n, ok := strings.CutPrefix(value, "identifier:"); ok {
			return n
		}
	}
	return ""
}

func (s *Stepper) execCreateAny(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, prepared oprun.Prepared) oprun.StepResult {
	body, err := parseCreateHeader(item)
	if err != nil {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	if body.Kind == "det" {
		return s.execCreate(ctx, conn, op, item, prepared)
	}
	if identifier := reservedIdentifier(prepared.Before); identifier != "" {
		body.Properties["identifier"] = identifier
		item.Undo.Before = rawJSON(map[string]any{"identifier": identifier})
	}
	return s.execCreateRoot(ctx, conn, op, item, body)
}

// serverNode переводит внешний uid сервера в uid узла NGP. На стенде внешний uid сервера —
// хэш uid узла (ADR-015, extid.FromNGP), и NGP его не знает (Ф-8,
// docs/dev-notes/работа/стенд-подготовка.md). Остальные uid возвращаются как есть.
func (s *Stepper) serverNode(uid string) string {
	if entry, err := s.idx.Get(uid); err == nil && entry.Kind == "server" && entry.NGPUID != "" {
		return entry.NGPUID
	}
	return uid
}

// archiveAccessPoint переводит внешний uid архива в точку доступа хранилища NGP: её ждёт свойство
// archiveBinding (../ngp.axxon/BL/NativeBL/NodesConfigurator.cpp:306-310, перечисление factory —
// docs/dev-notes/работа/stand_probe_factory_archivebinding.out.txt). Неизвестный uid уходит как есть,
// и NGP отвечает CONFIG_ERROR_NOT_FOUND.
func (s *Stepper) archiveAccessPoint(uid string) string {
	if entry, err := s.idx.Get(uid); err == nil && entry.Kind == "archive.local" && entry.NGPUID != "" {
		return entry.NGPUID + "/MultimediaStorage"
	}
	return uid
}

func (s *Stepper) execCreateRoot(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, body createHeader) oprun.StepResult {
	name := body.Name
	if name == "" {
		name = s.defaultName(body.Kind)
	}
	switch body.Kind {
	case "camera":
		props := cameraCreateProperties(body.Properties, name)
		if archiveID, ok := props["archiveBinding"].(string); ok {
			props["archiveBinding"] = s.archiveAccessPoint(archiveID)
		}
		uid, created, err := conn.AddDevice(ctx, s.serverNode(item.TargetID), props)
		if err != nil {
			return addCallFailure(item, err)
		}
		return s.creationCallResult(ctx, conn, op, item, uid, created.Failed)
	case "archive.local":
		color := stringOr(body.Properties["color"], "")
		if color == "" {
			color = "archive-" + op.ID + "-" + strconv.Itoa(item.Index)
		}
		body.Properties["color"] = color
		item.Undo.Before = rawJSON(map[string]any{"color": color})
		props := map[string]any{
			"color": color, "display_name": name,
			"storage_type": stringOr(body.Properties["storage"], "block"),
			"day_depth":    int32Or(body.Properties["retentionDays"], 30),
			"encrypted":    body.Properties["encrypted"],
		}
		if props["encrypted"] == nil {
			delete(props, "encrypted")
		}
		uid, created, err := conn.AddStorage(ctx, s.serverNode(item.TargetID), props)
		if err != nil {
			return addCallFailure(item, err)
		}
		return s.creationCallResult(ctx, conn, op, item, uid, created.Failed)
	case "volume":
		parent, err := s.createdParent(ctx, conn, op, item)
		if err != nil {
			return parentFailure(item, err)
		}
		storageType := stringOr(parent.root.Properties["storage_type"], "block")
		props := ngp.VolumeProps(storageType,
			volumePath(body.Properties, storageType, parent.root.UID),
			uint64Or(body.Properties["sizeBytes"], 1<<30))
		if key, _ := body.Properties["encryptionKey"].(string); key != "" && storageType == "object" &&
			(body.Properties["encrypted"] == true || body.Properties["attachExisting"] == true) {
			// Ключ задаётся только при создании object-тома (стенд-2.1-пробы.md:150); NGP его не отдаёт обратно.
			props["aes_key_hex"] = key
		}
		if body.Properties["attachExisting"] == true {
			// Том с записями подключается без форматирования: format=false (стенд-2.1-пробы.md:147).
			delete(props, "format")
		}
		uid, created, err := conn.AddVolume(ctx, parent.root.UID, props)
		if err != nil {
			return addCallFailure(item, err)
		}
		return s.creationCallResult(ctx, conn, op, item, uid, created.Failed)
	case "stream":
		parent, err := s.createdParent(ctx, conn, op, item)
		if err != nil {
			return parentFailure(item, err)
		}
		if parent.channel.UID == "" {
			return failResult(item, problem.CodeNotSupported, map[string]any{"reason": "notSent", "description": "у родителя нет VideoChannel"})
		}
		streamingID := int32Or(body.Properties["streaming_id"], -1)
		if streamingID < 0 {
			streamingID = nextStreamingID(parent.channel.Children)
		}
		// AddVideoStream берёт из запроса только streaming_id, имя и параметры — по умолчанию
		// модели (../ngp.axxon/BL/NativeBL/IpintAddUnit.cpp:71-90). Имя потока NGP не хранит
		// (IpintListUnit.cpp:184-189), поэтому name строки не отправляется: поток получает имя NGP
		// (решение владельца 2026-11-28, А-24-1). Разрешение и fps — второй правкой нового потока.
		call, err := conn.ChangeConfig(ctx, []ngp.UnitAdd{{
			ParentUID: parent.channel.UID, ParentType: "VideoChannel", Type: "Streaming",
			Props: map[string]any{"streaming_id": streamingID},
		}}, nil, nil)
		if err != nil || len(call.Failed) != 0 {
			return unknownResult(item)
		}
		find := func() (ngp.Unit, bool) {
			for _, child := range parent.channel.Children {
				if child.Type == "Streaming" && child.DisplayID == strconv.Itoa(int(streamingID)) {
					return child, true
				}
			}
			units, _, _, readErr := conn.ListUnitsStream(ctx, []string{parent.channel.UID}, 5)
			if readErr == nil && len(units) == 1 {
				for _, child := range units[0].Children {
					if child.Type == "Streaming" && child.DisplayID == strconv.Itoa(int(streamingID)) {
						return child, true
					}
				}
			}
			return ngp.Unit{}, false
		}
		child, found := find()
		if !found {
			return unknownResult(item)
		}
		if settings := streamSettings(body.Properties); len(settings) > 0 {
			changed, changeErr := conn.ChangeConfig(ctx, nil, []ngp.UnitChange{{UID: child.UID, Type: "Streaming", Props: settings}}, nil)
			if changeErr != nil || len(changed.Failed) != 0 {
				// Поток создан, а параметры не записаны: исход строки неизвестен, разбор найдёт поток.
				return unknownResult(item)
			}
		}
		return createdResult(ctx, conn, item, child, false)
	case "folder":
		id := folderGUID(op, item)
		parent := ""
		if item.ParentRef != nil {
			parent = item.TargetID
		} else if entry, getErr := s.idx.Get(item.TargetID); getErr == nil && entry.Kind == "folder" {
			parent = entry.NGPUID
		}
		err := conn.ChangeGroups(ctx, []ngp.Group{{UID: id, Name: name, ParentID: parent}}, nil)
		if err != nil {
			return unknownResult(item)
		}
		item.CreatedID = &id
		item.Undo.CreatedVersion = new(string)
		return okResult(item)
	default:
		return unsupported(item, body.Kind)
	}
}

// streamSettings — свойства NGP нового потока из строки создания: resolution и fps (int32).
func streamSettings(properties map[string]any) map[string]any {
	settings := map[string]any{}
	for _, key := range []string{"res", "fps"} {
		if value, ok := properties[key]; ok {
			if source, found := kinds.Source("stream", key); found {
				settings[source.Name] = kinds.NGPStreamValue(key, value)
			}
		}
	}
	return settings
}

func nextStreamingID(children []ngp.Unit) int32 {
	used := map[int]bool{}
	for position, child := range children {
		if child.Type != "Streaming" {
			continue
		}
		id, err := strconv.Atoi(child.DisplayID)
		if err != nil {
			id = position
		}
		used[id] = true
	}
	for id := 0; ; id++ {
		if !used[id] {
			return int32(id)
		}
	}
}

func (s *Stepper) execCreatedFolders(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item) oprun.StepResult {
	parent, err := s.createdParent(ctx, conn, op, item)
	if err != nil || parent.channel.AccessPoint == "" {
		return unknownResult(item)
	}
	desired := withoutDefault(parseFolders(item))
	current, err := conn.GroupIDs(ctx, parent.channel.AccessPoint)
	if err != nil {
		return unknownResult(item)
	}
	item.Undo.Before = rawJSON(map[string]any{"folders": withoutDefault(current)})
	item.Undo.After = rawJSON(map[string]any{"folders": desired})
	add, remove := folderDiff(current, desired)
	failed, err := conn.SetMembership(ctx, parent.channel.AccessPoint, add, remove)
	if err != nil || failed {
		return unknownResult(item)
	}
	return okResult(item)
}

func (s *Stepper) resolveCreatedFolders(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, intent oprec.Intent, now, waitUntil time.Time) oprun.StepResult {
	parent, err := s.createdParent(ctx, conn, op, item)
	if err == nil {
		current, readErr := conn.GroupIDs(ctx, parent.channel.AccessPoint)
		if readErr == nil {
			before := asStrings(decodeFields(item.Undo.Before)["folders"])
			after := asStrings(decodeFields(item.Undo.After)["folders"])
			if folderSetsEqual(current, after) {
				return okResult(item)
			}
			if !folderSetsEqual(current, before) {
				return failResult(item, "VERSION_MISMATCH", nil)
			}
		}
	}
	if now.Before(waitUntil) {
		return waitResult(item, waitUntil)
	}
	return reexecResult()
}

// addCallFailure разбирает ошибку AddDevice, AddStorage и AddVolume. До ChangeConfig NGP ничего
// не создал — шаг падает сразу с кодом ошибки; иначе исход неизвестен и решает Resolve (ADR-010).
func addCallFailure(item oprec.Item, err error) oprun.StepResult {
	if !errors.Is(err, ngp.ErrNotSent) {
		return unknownResult(item)
	}
	code := problem.CodeUpstreamUnavailable
	var p *problem.Problem
	if errors.As(err, &p) && p.Code != "" {
		code = p.Code
	}
	return failResult(item, code, map[string]any{"reason": "notSent", "description": err.Error()})
}

// fanoutFailure — текст отказа, которым внешний ChangeConfig подменяет любой неуспех узла: правка могла
// примениться позже ответа (../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:146-174; Н-92).
const fanoutFailure = "fanout request has failed"

func (s *Stepper) creationCallResult(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, uid string, failed []ngp.ChangeFailure) oprun.StepResult {
	if len(failed) == 0 && uid != "" {
		return createdResultByUID(ctx, conn, item, uid)
	}
	for _, failure := range failed {
		slog.Warn("NGP отказал в создании объекта", "op", op.ID, "step", item.Index, "type", failure.Type,
			"reason", failure.Reason, "description", failure.Description)
	}
	var answered *ngp.ChangeFailure
	for i, failure := range failed {
		if failure.Reason != "CONFIG_ERROR_UNKNOWN" {
			continue
		}
		// Отказ fanout или отказ без failed_reason — правка могла примениться позже ответа: срок Q.
		if failure.Description == fanoutFailure || failure.Description == "" {
			return unknownResult(item)
		}
		if answered == nil {
			answered = &failed[i]
		}
	}
	if answered != nil {
		// Р3-3: отказ узла с общим кодом пришёл после фиксации пакета — исход неизвестен только
		// из-за возможного частичного создания, его проверяет короткое окно Resolve.
		result := unknownResult(item)
		if first, ok := s.markAnswered(op, *answered); ok {
			result.WaitUntil = first
		}
		return result
	}
	if len(failed) > 0 {
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": failed[0].Reason, "description": failed[0].Description})
	}
	return unknownResult(item)
}

func cameraCreateProperties(properties map[string]any, name string) map[string]any {
	props := map[string]any{
		"vendor": properties["vendor"], "model": properties["model"],
		"display_id": properties["identifier"], "display_name": name,
		"address": properties["ip"], "port": int32Or(properties["port"], 80),
		"mac_address": properties["mac"],
		"user":        properties["login"], "password": properties["password"],
		"enabled":        boolOr(properties["enabled"], true),
		"archiveBinding": properties["archiveId"], "recordingMode": recordingMode(properties["recordMode"]),
	}
	for key, value := range props {
		if value == nil {
			delete(props, key)
		}
	}
	return props
}

// recordingMode переводит recordMode в значение NGP: «без записи» — пустая строка, запись по движению —
// on_motion, NGP сам заводит детектор и макрос (../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:617-620,
// :984-1008, :1113-1133; стенд — docs/dev-notes/работа/stand_p21_motion.out.txt).
func recordingMode(mode any) any {
	switch mode {
	case "none":
		return ""
	case "motion":
		return "on_motion"
	}
	return mode
}

// ngpMotionDetector — детектор движения, который NGP завёл вместе с камерой recordMode: motion. Дочерняя строка
// det этого вида берёт его, а не создаёт второй. Берёт одна строка: занятые строками операции детекторы не
// подходят.
func ngpMotionDetector(op oprec.Op, item oprec.Item, spec opplan.CreateUnit, channel ngp.Unit) (ngp.Unit, bool) {
	if item.ParentRef == nil || spec.Detector != ngpMotionFactory {
		return ngp.Unit{}, false
	}
	taken := map[string]bool{}
	motion := false
	for _, other := range op.Items {
		if other.CreatedID != nil {
			taken[*other.CreatedID] = true
		}
		if other.Index == *item.ParentRef {
			body, err := parseCreateHeader(other)
			motion = err == nil && body.Properties["recordMode"] == "motion"
		}
	}
	if !motion {
		return ngp.Unit{}, false
	}
	for _, child := range detectorChildren(channel) {
		if child.Properties["detector"] == ngpMotionFactory && !taken[extid.FromNGP(child.UID)] {
			return child, true
		}
	}
	return ngp.Unit{}, false
}

// ngpMotionFactory — детектор, который NGP заводит при recordingMode on_motion
// (../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:1116).
const ngpMotionFactory = "MotionDetection"

func (s *Stepper) defaultName(kind string) string {
	label := kind
	if raw, ok := kinds.Default().Kind(kind); ok {
		var document struct {
			Label struct {
				Text string `json:"text"`
			} `json:"label"`
		}
		if json.Unmarshal(raw, &document) == nil && document.Label.Text != "" {
			label = document.Label.Text
		}
	}
	count := 0
	cursor := ""
	for {
		page, err := s.idx.List(index.Filter{Kinds: []string{kind}}, cursor, 1000)
		if err != nil {
			break
		}
		count += len(page.Items)
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	// Шаблон consolem: <label вида> <число объектов вида + 1> (api/server.js:3509,3520).
	return label + " " + strconv.Itoa(count+1)
}

// errNoParentRef — родитель не создан в этой операции. createdParent знает только такого родителя:
// поток и том под существующим объектом шагом не создаются.
var errNoParentRef = errors.New("opstep: родитель не из этой операции (нет parentRef)")

// parentFailure — createdParent не нашёл родителя. ChangeConfig не отправлен, исход известен:
// шаг падает сразу, а не ждёт Resolve.
func parentFailure(item oprec.Item, err error) oprun.StepResult {
	code := problem.CodeUpstreamUnavailable
	if errors.Is(err, errNoParentRef) {
		code = problem.CodeNotSupported
	}
	return failResult(item, code, map[string]any{"reason": "notSent", "description": err.Error()})
}

type createdParent struct {
	root    ngp.Unit
	channel ngp.Unit
}

func (s *Stepper) createdParent(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item) (createdParent, error) {
	if item.ParentRef == nil {
		body, parseErr := parseCreateHeader(item)
		if parseErr == nil && body.Kind == "stream" {
			_, channel, err := s.freshChannel(ctx, conn, item.TargetID)
			return createdParent{channel: channel}, err
		}
		return createdParent{}, fmt.Errorf("%w: шаг %d", errNoParentRef, item.Index)
	}
	for _, parent := range op.Items {
		if parent.Index != *item.ParentRef {
			continue
		}
		if parent.CreatedID == nil {
			return createdParent{}, fmt.Errorf("opstep: родитель шага %d не создан", parent.Index)
		}
		units, _, _, err := conn.ListUnitsStream(ctx, []string{s.serverNode(parent.TargetID)}, 5)
		if err != nil {
			return createdParent{}, err
		}
		for _, root := range units {
			for _, child := range root.Children {
				if extid.FromNGP(child.UID) != *parent.CreatedID && !createdCamera(ctx, conn, parent, child) {
					continue
				}
				result := createdParent{root: child}
				for _, channel := range child.Children {
					if channel.Type == "VideoChannel" {
						result.channel = channel
						break
					}
				}
				if child.Type == "DeviceIpint" || child.Type == "MultimediaStorage" {
					full, _, _, readErr := conn.ListUnitsStream(ctx, []string{child.UID}, 5)
					if readErr != nil {
						return createdParent{}, readErr
					}
					if len(full) == 1 {
						result.root = full[0]
						for _, channel := range full[0].Children {
							if channel.Type == "VideoChannel" {
								result.channel = channel
								break
							}
						}
					}
				}
				if result.channel.UID != "" {
					full, _, _, readErr := conn.ListUnitsStream(ctx, []string{result.channel.UID}, 5)
					if readErr != nil {
						return createdParent{}, readErr
					}
					if len(full) == 1 {
						result.channel = full[0]
					}
				}
				return result, nil
			}
		}
	}
	return createdParent{}, fmt.Errorf("opstep: созданный родитель шага %d не найден", item.Index)
}

func (s *Stepper) resolveCreatedRoot(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, intent oprec.Intent, now, waitUntil time.Time) oprun.StepResult {
	body, err := parseCreateHeader(item)
	if err != nil {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	if body.Kind == "det" {
		if item.ParentRef != nil {
			return s.resolveCreatedDetector(ctx, conn, op, item, intent, now, waitUntil)
		}
		return s.resolveCreate(ctx, conn, item, intent, now, waitUntil)
	}
	if identifier := reservedIdentifier(intent.Before); identifier != "" {
		body.Properties["identifier"] = identifier
		item.Undo.Before = rawJSON(map[string]any{"identifier": identifier})
	}
	if body.Kind == "folder" {
		groups, err := conn.ListGroups(ctx)
		if err == nil {
			id := folderGUID(op, item)
			for _, group := range groups {
				if group.UID == id {
					item.CreatedID = &id
					item.Undo.CreatedVersion = new(string)
					return okResult(item)
				}
			}
		}
	} else {
		unit, found, err := s.findCreatedRoot(ctx, conn, op, item, body)
		if err == nil && found {
			return createdResult(ctx, conn, item, unit, true)
		}
		if err != nil && !now.Before(waitUntil) {
			return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
		}
	}
	if now.Before(waitUntil) {
		return waitResult(item, waitUntil)
	}
	// ADR-020, п. 4: added после неизвестного исхода не повторяется.
	return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
}

func (s *Stepper) resolveCreatedDetector(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, intent oprec.Intent, now, waitUntil time.Time) oprun.StepResult {
	spec, err := parseCreate(item)
	if err != nil {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	parent, err := s.createdParent(ctx, conn, op, item)
	if err == nil {
		matches := matchingChildren(detectorChildren(parent.channel), intent.Before, spec)
		if len(matches) == 1 {
			return pairedCreated(ctx, conn, item, spec, matches[0], true)
		}
		if len(matches) > 1 {
			return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
		}
	}
	if now.Before(waitUntil) {
		return waitResult(item, waitUntil)
	}
	return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
}

func (s *Stepper) findCreatedRoot(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, body createHeader) (ngp.Unit, bool, error) {
	if body.Kind == "camera" && (body.Properties["identifier"] == nil || body.Properties["identifier"] == "") {
		var undo map[string]any
		if json.Unmarshal(item.Undo.Before, &undo) == nil {
			if identifier, _ := undo["identifier"].(string); identifier != "" {
				body.Properties["identifier"] = identifier
			}
		}
	}
	if body.Kind == "archive.local" && (body.Properties["color"] == nil || body.Properties["color"] == "") {
		body.Properties["color"] = "archive-" + op.ID + "-" + strconv.Itoa(item.Index)
		var undo map[string]any
		if json.Unmarshal(item.Undo.Before, &undo) == nil {
			if color, _ := undo["color"].(string); color != "" {
				body.Properties["color"] = color
			}
		}
	}
	if item.ParentRef != nil {
		parent, err := s.createdParent(ctx, conn, op, item)
		if err != nil {
			return ngp.Unit{}, false, err
		}
		if body.Kind == "volume" {
			for _, child := range parent.root.Children {
				storageType := stringOr(parent.root.Properties["storage_type"], "block")
				if child.Type == "ArchiveVolume" &&
					(ngpVolumePath(child) == volumePath(body.Properties, storageType, parent.root.UID) ||
						child.Properties["volume_id"] == body.Properties["volume_id"]) {
					return child, true, nil
				}
			}
		}
		if body.Kind == "stream" {
			for _, child := range parent.channel.Children {
				if child.Type == "Streaming" && child.DisplayID == strconv.Itoa(int(int32Or(body.Properties["streaming_id"], 1))) {
					return child, true, nil
				}
			}
		}
		return ngp.Unit{}, false, nil
	}
	targetID := item.TargetID
	if item.Action == "removed" {
		for _, parent := range op.Items {
			if sameCreationRow(parent.Row, item.Row) && parent.Action == "createUnit" {
				targetID = parent.TargetID
				break
			}
		}
	}
	units, _, _, err := conn.ListUnitsStream(ctx, []string{s.serverNode(targetID)}, 5)
	if err != nil {
		return ngp.Unit{}, false, err
	}
	for _, root := range units {
		for _, child := range root.Children {
			switch body.Kind {
			case "camera":
				if child.Type == "DeviceIpint" && child.Properties["display_id"] == body.Properties["identifier"] {
					return child, true, nil
				}
			case "archive.local":
				if child.Type == "MultimediaStorage" {
					full, _, _, readErr := conn.ListUnitsStream(ctx, []string{child.UID}, 5)
					if readErr != nil {
						return ngp.Unit{}, false, readErr
					}
					// Цвет — id хранилища в uid; свойством color NGP его не отдаёт (ngp.StorageColor).
					if len(full) == 1 && ngp.StorageColor(full[0].UID) == body.Properties["color"] {
						return full[0], true, nil
					}
				}
			}
		}
	}
	return ngp.Unit{}, false, nil
}

func sameCreationRow(a, b *int) bool {
	return a != nil && b != nil && *a == *b
}

func folderGUID(op oprec.Op, item oprec.Item) string {
	digest := sha256.Sum256([]byte(op.ID + "\x00" + strconv.Itoa(item.Index)))
	value := digest[:16]
	value[6] = value[6]&0x0f | 0x40
	value[8] = value[8]&0x3f | 0x80
	hexValue := hex.EncodeToString(value)
	return hexValue[0:8] + "-" + hexValue[8:12] + "-" + hexValue[12:16] + "-" + hexValue[16:20] + "-" + hexValue[20:32]
}

func stringOr(value any, fallback string) string {
	if text, ok := value.(string); ok && text != "" {
		return text
	}
	return fallback
}

func int32Or(value any, fallback int32) int32 {
	switch value := value.(type) {
	case int:
		return int32(value)
	case int32:
		return value
	case int64:
		return int32(value)
	case float64:
		return int32(value)
	default:
		return fallback
	}
}

func uint64Or(value any, fallback uint64) uint64 {
	switch value := value.(type) {
	case uint64:
		return value
	case int:
		return uint64(value)
	case int64:
		return uint64(value)
	case float64:
		return uint64(value)
	default:
		return fallback
	}
}

func boolOr(value any, fallback bool) bool {
	if result, ok := value.(bool); ok {
		return result
	}
	return fallback
}

func (s *Stepper) execRemoveRoot(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item) oprun.StepResult {
	body, err := parseCreateHeader(item)
	if err != nil {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	if body.Kind == "det" {
		return s.execRevertCreated(ctx, conn, item)
	}
	if body.Kind == "folder" {
		id := ""
		if item.CreatedID != nil {
			id = *item.CreatedID
		} else {
			id = folderGUID(op, item)
		}
		groups, readErr := conn.ListGroups(ctx)
		if readErr != nil {
			return unknownResult(item)
		}
		exists := false
		if readErr == nil {
			for _, group := range groups {
				if group.UID == id {
					exists = true
				}
			}
		}
		if !exists {
			return okResult(item)
		}
		if err := conn.ChangeGroups(ctx, nil, []ngp.Group{{UID: id}}); err != nil {
			return unknownResult(item)
		}
		return okResult(item)
	}
	unit, found, err := s.findCreatedRoot(ctx, conn, op, item, body)
	if err != nil {
		return unknownResult(item)
	}
	if !found {
		return okResult(item)
	}
	// Объект создан этой операцией: данные его томов стираются вместе с ним (Р3-2, решение владельца 2026-11-29).
	// Тома хранилища удаляются первым вызовом: хранилище с двумя object-томами и erase_volume_data
	// NGP не удаляет (Р3-4, ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1205-1210).
	if unit.Type == "MultimediaStorage" {
		var volumes []ngp.UnitRemove
		for _, child := range unit.Children {
			if child.Type == "ArchiveVolume" {
				volumes = append(volumes, ngp.RemoveErasingData(child.UID, child.Type))
			}
		}
		if len(volumes) > 0 {
			result, err := conn.Remove(ctx, volumes)
			if err != nil || len(result.Failed) > 0 {
				return unknownResult(item)
			}
		}
	}
	result, err := conn.Remove(ctx, []ngp.UnitRemove{ngp.RemoveErasingData(unit.UID, unit.Type)})
	if err != nil || len(result.Failed) > 0 {
		return unknownResult(item)
	}
	return okResult(item)
}

func (s *Stepper) resolveRemoveRoot(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, intent oprec.Intent, now, waitUntil time.Time) oprun.StepResult {
	body, err := parseCreateHeader(item)
	if err != nil {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	if body.Kind == "det" {
		return s.resolveRemoved(ctx, conn, op, item, intent, now, waitUntil)
	}
	if body.Kind == "folder" {
		groups, err := conn.ListGroups(ctx)
		if err != nil {
			if now.Before(waitUntil) {
				return waitResult(item, waitUntil)
			}
			return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
		}
		if err == nil {
			found := false
			id := folderGUID(op, item)
			for _, group := range groups {
				if group.UID == id {
					found = true
				}
			}
			if !found {
				return okResult(item)
			}
		}
	} else {
		_, found, err := s.findCreatedRoot(ctx, conn, op, item, body)
		if err != nil {
			if now.Before(waitUntil) {
				return waitResult(item, waitUntil)
			}
			return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
		}
		if !found {
			return okResult(item)
		}
	}
	if now.Before(waitUntil) {
		return waitResult(item, waitUntil)
	}
	return reexecResult()
}

// createdCamera узнаёт устройство камеры, чей createdId — uid камеры (точка доступа видеоканала).
// Полностью читается только устройство с номером строки: display_id уникален на узле (В-57).
func createdCamera(ctx context.Context, conn *ngp.Conn, parent oprec.Item, device ngp.Unit) bool {
	if device.Type != "DeviceIpint" || parent.CreatedID == nil {
		return false
	}
	identifier := createdIdentifier(parent)
	if identifier == "" || device.DisplayID != identifier {
		return false
	}
	accessPoint := deviceChannelAccessPoint(ctx, conn, device)
	return accessPoint != "" && extid.FromNGP(accessPoint) == *parent.CreatedID
}

// createdIdentifier — номер камеры строки: из запроса или из резерва (Undo.Before, ADR-020, п. 5).
func createdIdentifier(item oprec.Item) string {
	body, err := parseCreateHeader(item)
	if err == nil {
		if identifier, _ := body.Properties["identifier"].(string); identifier != "" {
			return identifier
		}
	}
	var undo map[string]any
	if json.Unmarshal(item.Undo.Before, &undo) == nil {
		identifier, _ := undo["identifier"].(string)
		return identifier
	}
	return ""
}

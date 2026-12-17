package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"

	"configurator-backend/internal/drvparams"
	"configurator-backend/internal/index"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/serverdisks"
	"configurator-backend/internal/unitpatch"
	"configurator-backend/internal/unitver"
)

// maxPatchBody — предел тела UnitPatch; правка камеры — несколько полей.
const maxPatchBody = 1 << 20

// WriteNGP — вызовы NGP, которые нужны записи камеры (W1); *ngp.Conn подходит.
type WriteNGP interface {
	index.CameraSource
	index.SnapshotSource
	unitver.KV
	ChangeConfig(ctx context.Context, added []ngp.UnitAdd, changed []ngp.UnitChange, removed []ngp.UnitRemove) (ngp.ChangeResult, error)
	VolumesState(ctx context.Context, storageAccessPoint string, volumeIDs []string) (map[string]ngp.VolumeState, error)
	KVRemove(ctx context.Context, keys []string) (ngp.KVCommitResult, error)
	CanSetupDevices(ctx context.Context) (bool, error)
	// IsAdmin — у сеанса встроенная роль «Администратор» (роль контракта с unr): папки ведёт только она.
	IsAdmin(ctx context.Context) (bool, error)
	// ProbeVolume — keyRequired тома в карточке (vms.volume/1 1.6, units.go markKeyRequired).
	ProbeVolume(ctx context.Context, node, path, key string) (ngp.VolumeProbe, error)
	// recordDepthReader — depthDays камеры в карточке (vms.camera/1 1.3, record_depth.go).
	recordDepthReader
	// TelemetryPresets — presets камеры в карточке (vms.ptz/1 1.1, preset.go).
	TelemetryPresets(ctx context.Context, accessPoint string) ([]ngp.TelemetryPresetInfo, error)
}

// ChangePublisher отдаёт разницу индекса потокам пользователя; *sse.Hub подходит.
type ChangePublisher interface {
	Publish(user string, changes []index.Change)
}

// IndexUpdater подставляет итог записи в кэш индекса пользователя; источник NewLiveIndexSource подходит.
type IndexUpdater interface {
	Update(ctx context.Context, session ngp.Session, fn func(*index.Index) *index.Index) (old, updated *index.Index, err error)
}

// IndexRebuilder перестраивает общий индекс системным сеансом и подставляет итог в кэш (ФВ-7).
// Источник NewSystemIndexSource подходит.
type IndexRebuilder interface {
	Rebuild(ctx context.Context, session ngp.Session, previous *index.Index,
		build func(context.Context, *index.Index) (*index.Index, error)) (old, updated *index.Index, err error)
}

// rebuildIndex — пересборка общего индекса после записи или промаха. Источник с IndexRebuilder строит
// её системным сеансом от общего индекса, иначе build идёт контекстом запроса, а итог подставляет
// IndexUpdater. Итог для запроса сужен областью previous: без этого ответ показал бы скрытое
// фильтром видимости. updated == nil — build не удался; иначе err — ошибка подстановки в кэш.
// old и updated годятся для index.Diff общего потока только через Shared.
func rebuildIndex(ctx context.Context, src any, session ngp.Session, previous *index.Index,
	build func(context.Context, *index.Index) (*index.Index, error)) (old, updated *index.Index, err error) {
	scope := previous.Scope()
	if r, ok := src.(IndexRebuilder); ok {
		old, updated, err = r.Rebuild(ctx, session, previous, build)
		return old, updated.ForScope(scope), err
	}
	built, err := build(ctx, previous)
	if err != nil {
		return nil, nil, err
	}
	old = previous
	if u, ok := src.(IndexUpdater); ok {
		prev, next, err := u.Update(ctx, session, func(*index.Index) *index.Index { return built })
		if err != nil {
			return previous, built.ForScope(scope), err
		}
		old, built = prev, next
	}
	return old, built.ForScope(scope), nil
}

// IndexEditor — точечная правка общего индекса, которую пересборка наблюдателя не теряет
// (index.Cache.Edit); fn годится для повторного вызова на другом индексе. Источник NewSystemIndexSource подходит.
type IndexEditor interface {
	Edit(ctx context.Context, fn index.EditFunc) (old, updated *index.Index, err error)
}

// UnitWriter — зависимости PATCH /units/{uid} (план 1.1, задача W1). nil в Deps — запись не настроена: 503.
type UnitWriter struct {
	NGP      WriteNGP
	Versions *unitver.Store
	// Instance — имя экземпляра в owner захвата: <Instance>/<id запроса> (план 1.1, раздел 6.2).
	Instance string
	// Publisher — куда уходит разница индекса после записи; nil — Hub из Deps.
	Publisher ChangePublisher
	// Operations — история одиночных правок; nil — запись single не ведётся.
	Operations *oprec.Store
	Disks      *serverdisks.Cache
	Now        func() time.Time
	// Miss — ожидание индекса при промахе (ADR-024): правка объекта или ссылки x-ref, созданных
	// мгновение назад на другом экземпляре. nil — не ждать.
	Miss *MissWaiter
}

// patchOutcome — ответ записи. Шаги после захвата не возвращают ошибку в Sessions.Do:
// иначе повтор на UNAUTHENTICATED прошёл бы протокол записи второй раз.
type patchOutcome struct {
	problem *problem.Problem
	entry   index.Entry
	idx     *index.Index
	retry   bool // 503 с Retry-After
}

func patchUnit(src IndexSource, sessions Sessions, catalog *kinds.Catalog, wr *UnitWriter, hub ChangePublisher, operations *OperationService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Шаг 1: 428 → 404 → 422 (план 1.1, раздел 3.4). Без If-Match тело не читается.
		ifMatch, ok := parseIfMatch(r.Header.Get("If-Match"))
		if !ok {
			problem.Write(w, problem.New(http.StatusPreconditionRequired, problem.CodePreconditionRequired,
				"Нужен заголовок If-Match с версией объекта"))
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, maxPatchBody+1))
		if err != nil || len(body) > maxPatchBody {
			problem.Write(w, invalid("", "Тело правки не прочитано или слишком велико"))
			return
		}
		if wr == nil || wr.NGP == nil || wr.Versions == nil {
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "запись объектов не настроена"))
			return
		}
		publisher := wr.Publisher
		if publisher == nil {
			publisher = hub
		}
		uid := r.PathValue("uid")
		var out patchOutcome
		var driver []drvparams.Field
		err = sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			out, driver = patchOutcome{}, nil
			p := &patchRun{
				w: wr, src: src, catalog: catalog, publisher: publisher, session: session, operations: operations,
				uid: uid, ifMatch: ifMatch, body: body, owner: wr.Instance + "/" + requestID(),
			}
			if err := p.run(ctx, &out); err != nil || out.problem != nil {
				return err
			}
			out.entry = readRecordDepth(ctx, wr.NGP, out.idx, out.entry, time.Now())
			out.entry = readPresets(ctx, wr.NGP, out.entry)
			driver = cameraDriverValues(ctx, wr.NGP, out.idx, out.entry)
			return nil
		})
		if err != nil {
			writeIndexProblem(w, err, "Объект")
			return
		}
		if out.problem != nil {
			if out.retry {
				w.Header().Set("Retry-After", "1")
			}
			problem.Write(w, out.problem)
			return
		}
		w.Header().Set("ETag", `"`+out.entry.Version+`"`)
		writeHandlerJSON(w, withDriverValues(renderUnitWithSummary(out.entry, out.idx, time.Now(), standState(r.Context())), driver, out.idx.ReadOnly(out.entry.UID)))
	})
}

// parseIfMatch — версия из If-Match, как parseMatch мок-сервера: без W/ и кавычек
// (../consolem/api/server.js:1244). Пустая — false (428).
func parseIfMatch(header string) (string, bool) {
	v := strings.TrimSpace(strings.ReplaceAll(strings.TrimPrefix(strings.TrimSpace(header), "W/"), `"`, ""))
	return v, v != ""
}

func requestID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

type patchRun struct {
	w             *UnitWriter
	operations    *OperationService
	src           IndexSource
	catalog       *kinds.Catalog
	publisher     ChangePublisher
	session       ngp.Session
	uid           string
	ifMatch       string
	body          []byte
	owner         string
	streamChanged bool
	// drv — правка параметров драйвера камеры (drv.*), проверенная по схеме объекта; пишется тем же ChangeConfig.
	drv []drvparams.Change
}

// writeTarget — что правка пишет: свойства видеоканала и устройства NGP и props записи SharedKV.
type writeTarget struct {
	channel map[string]any
	device  map[string]any
	stream  map[string]any
	binding map[string]any
	added   []ngp.UnitAdd
	changed []ngp.UnitChange
	removed []ngp.UnitRemove
	props   map[string]any // props камеры после правки
	setProp bool           // правка меняет props
}

func (p *patchRun) run(ctx context.Context, out *patchOutcome) error {
	idx, err := p.src.Index(ctx, p.session)
	if err != nil {
		return err
	}
	idx, _ = p.w.Miss.Await(ctx, p.src, p.session, idx, []string{p.uid})
	cached, err := idx.Get(p.uid)
	if err != nil {
		return err // 404
	}
	kindJSON, ok := p.catalog.Kind(cached.Kind)
	if !ok {
		pr := problem.New(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Вид объекта не пишется")
		pr.Field = "/kind"
		out.problem = pr
		return nil
	}
	if denied, err := p.folderRights(ctx, cached); err != nil || denied != nil {
		out.problem = denied
		return err
	}
	// Поля драйвера камеры (drv.*) проверяет схема объекта, а не вида: из тела для проверки по виду они уходят.
	body, drvProps := p.body, map[string]any(nil)
	if cached.Kind == "camera" {
		body, drvProps = drvparams.SplitBody(p.body)
	}
	lookup := indexLookup{idx: idx, missing: new([]string)}
	patch, pr := unitpatch.Validate(kindJSON, patchWritable(cached.Kind), nil, cached.Properties, body, lookup)
	if pr != nil {
		// Ссылка x-ref правки не нашлась: объект мог создать другой экземпляр мгновение назад.
		if next, waited := p.w.Miss.Await(ctx, p.src, p.session, idx, *lookup.missing); waited {
			idx = next
			patch, pr = unitpatch.Validate(kindJSON, patchWritable(cached.Kind), nil, cached.Properties, body, indexLookup{idx: idx})
		}
	}
	if pr != nil {
		out.problem = pr
		return nil
	}
	// Вид без правимых полей (Unit.writable = []): поле правки Validate уже отклонил 422 NOT_SUPPORTED,
	// значит, правка пустая. Она ничего не пишет: ответ — объект из индекса после проверки If-Match,
	// как у мока (../consolem/api/server.js:4929-4944). Путь камеры ниже прочитал бы объект из NGP
	// как камеру и ответил 404.
	if len(kinds.Writable(cached.Kind)) == 0 {
		if cached.Version != p.ifMatch {
			out.problem = problem.New(http.StatusPreconditionFailed, problem.CodeVersionMismatch, "Объект изменился с момента чтения")
			return nil
		}
		// Том — с состоянием, как в GET /units/{uid} (units.go, ветка volume).
		if cached.Kind == "volume" {
			if cached, err = readVolumeState(ctx, p.w.NGP, idx, cached); err != nil {
				return err
			}
			if p.w.Operations != nil && formatRunning(ctx, p.w, cached.UID) {
				cached.Properties["state"] = "format"
			}
		}
		out.entry, out.idx = cached, idx
		return nil
	}

	if cached.Kind == "volume" {
		p.runVolume(ctx, out, idx, cached)
		return nil
	}
	if cached.Kind == "storage" || cached.Kind == "domain" {
		p.runSingle(ctx, out, idx, cached, patch)
		return nil
	}
	if cached.Kind == "camera" {
		if value, ok := patch.Properties["stream"]; ok && !cameraStreamExists(idx, cached.UID, value) {
			out.problem = invalid("/properties/stream", "Поток не принадлежит камере")
			return nil
		}
		if unitpatch.HasRecording(patch) {
			p.runSingle(ctx, out, idx, cached, patch)
			return nil
		}
	}
	if cached.Kind == "stream" {
		p.runStream(ctx, out, idx, cached, patch)
		return nil
	}
	// Состав папок — группы NGP (SetMembership), а не ChangeConfig устройства: его пишет шаг patch
	// операции (opstep, applyFolders), как у validateUnits и /operations (api-automation.js:381).
	if patch.Folders != nil {
		p.runSingle(ctx, out, idx, cached, patch)
		return nil
	}

	// Право на запись — до захвата (план 1.1, раздел 3.4): NGP отвечает на отказ прав тем же
	// CONFIG_ERROR_UNKNOWN, что на сбой узла.
	can, err := p.w.NGP.CanSetupDevices(ctx)
	if err != nil {
		return err
	}
	if !can {
		out.problem = permissionDenied()
		return nil
	}
	if len(drvProps) > 0 {
		// Схема объекта — из свежего ListUnits под сессией запроса, не из индекса: пределы и readonly NGP
		// зависят от модели и прав, а NGP сам пределы не проверяет.
		fields, err := drvparams.ReadCamera(ctx, p.w.NGP, idx, cached)
		if err != nil {
			return err
		}
		changes, pr := drvparams.Check(fields, drvProps)
		if pr != nil {
			out.problem = pr
			return nil
		}
		p.drv = changes
	}

	// Захват по устройству, если правка меняет поля устройства (ADR-008, шаг 5).
	targets := []string{p.uid}
	if _, login := patch.Properties["login"]; login || patch.PasswordSet {
		targets = idx.DeviceCameras(p.uid)
	}
	store := p.w.Versions
	kv := p.w.NGP
	busyUntil := time.Now().Add(store.Options().BusyWait)
	for attempt := 0; ; attempt++ {
		// Шаг 2: запись SharedKV, затем камера из NGP.
		recs, fresh, stale, err := p.readFresh(ctx, idx, targets)
		if err != nil {
			return err
		}
		if fresh[p.uid].Access < ngp.CameraAccessFull {
			out.problem = permissionDenied()
			return nil
		}
		for _, uid := range targets {
			if rec, ok := recs[uid]; ok && rec.Unknown {
				out.problem = problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable,
					"запись версии камеры в незнакомом формате")
				return nil
			}
		}
		foreign, opHeld, err := p.foreignPending(ctx, recs, targets)
		if err != nil {
			return err
		}
		if opHeld {
			out.problem = busyProblem(p.uid)
			return nil
		}
		if !stale && !foreign {
			// Шаг 3: версия.
			current := index.ApplyRecord(fresh[p.uid].Entry, recs[p.uid])
			if current.Version != p.ifMatch {
				pr := problem.New(http.StatusPreconditionFailed, problem.CodeVersionMismatch, "Объект изменился с момента чтения")
				pr.Current = renderUnit(current)
				out.problem = pr
				return nil
			}
			// Шаг 4: слияние со свежим объектом; без видимых изменений и секретов — 200 без записи.
			merged, changed := unitpatch.Merge(current, patch)
			if !changed && len(p.drv) == 0 {
				out.entry, out.idx = current, idx
				return nil
			}
			target := writeTargets(current, merged, patch, recs[p.uid].Props, fresh[p.uid].ChannelUID, fresh[p.uid].SingleChannel, fresh[p.uid].PrivacyMasks)
			target.addDriver(p.drv, fresh[p.uid])
			_, privacyChanged := patch.Properties["privacyMasks"]
			if (len(target.channel) > 0 || privacyChanged) && fresh[p.uid].ChannelUID == "" {
				out.problem = problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable,
					"видеоканал камеры не прочитан, повторите")
				out.retry = true
				return nil
			}
			// Шаг 5: захват.
			held, conflict, err := store.Acquire(ctx, kv, recs, targets, p.owner)
			if errors.Is(err, unitver.ErrUnknownFormat) {
				out.problem = problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, err.Error())
				return nil
			}
			if err != nil {
				return err
			}
			if !conflict {
				p.write(ctx, idx, held, fresh[p.uid], merged, patch, target, targets, out)
				return nil
			}
		}
		if time.Now().After(busyUntil) || attempt > 50 {
			out.problem = busyProblem(p.uid)
			return nil
		}
		select {
		case <-ctx.Done():
			return ngp.ToProblem(ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// busyProblem — 409 BUSY с объектом, который занят.
func busyProblem(uid string) *problem.Problem {
	pr := problem.New(http.StatusConflict, problem.CodeBusy, "Объект правит другой запрос, повторите")
	pr.Params = map[string]any{"targetId": uid}
	return pr
}

func (p *patchRun) runVolume(ctx context.Context, out *patchOutcome, idx *index.Index, cached index.Entry) error {
	if p.operations == nil || p.operations.Records == nil || p.operations.Runner == nil {
		out.problem = problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "операции не настроены")
		return nil
	}
	recs, err := p.w.Versions.ReadKeys(ctx, p.w.NGP, []string{p.uid})
	if err != nil {
		return err
	}
	current := index.ApplyRecord(cached, recs[p.uid])
	if current.Version != p.ifMatch {
		pr := problem.New(http.StatusPreconditionFailed, problem.CodeVersionMismatch, "Объект изменился с момента чтения")
		pr.Current = renderUnit(current)
		out.problem = pr
		return nil
	}
	op := oprec.Op{V: oprec.FormatV, ID: operationID(), Actor: p.session.Login, Single: true, CreatedAt: p.operations.now(), State: "running", Items: []oprec.Item{{
		Index: 0, TargetID: p.uid, Action: "patch", Req: json.RawMessage(p.body), State: "wait", Version: p.ifMatch,
	}}}
	_, existing, err := p.operations.Records.Create(ctx, p.operations.KV, op, oprec.Idem{}, recs, p.operations.Runner.Instance)
	if err != nil {
		return err
	}
	finished, err := p.operations.runDirect(*existing, idx, nil, p.session)
	if err != nil {
		return err
	}
	if failed := firstFailed(finished.Items); failed != nil {
		pr, _ := itemProblem(*failed).(*problem.Problem)
		out.problem = pr
		return nil
	}
	currentIndex, err := p.src.Index(ctx, p.session)
	if err != nil {
		return err
	}
	updated, err := currentIndex.Get(p.uid)
	if err != nil {
		return err
	}
	updated, err = readVolumeState(ctx, p.w.NGP, currentIndex, updated)
	if err != nil {
		return err
	}
	out.entry, out.idx = updated, currentIndex
	return nil
}

func (p *patchRun) runSingle(ctx context.Context, out *patchOutcome, idx *index.Index, cached index.Entry, patch unitpatch.Patch) error {
	if p.operations == nil || p.operations.Records == nil || p.operations.Runner == nil {
		out.problem = problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "операции не настроены")
		return nil
	}
	merged, _ := unitpatch.Merge(cached, patch)
	if validation := unitpatch.ValidateRecording(merged, operationPlanSource{idx: idx, catalog: p.catalog}); validation != nil {
		out.problem = validation
		return nil
	}
	recs, err := p.w.Versions.ReadKeys(ctx, p.w.NGP, []string{p.uid})
	if err != nil {
		return err
	}
	if _, ok := recs[p.uid]; !ok {
		recs[p.uid] = unitver.Record{}
	}
	current := index.ApplyRecord(cached, recs[p.uid])
	if current.Version != p.ifMatch {
		pr := problem.New(http.StatusPreconditionFailed, problem.CodeVersionMismatch, "Объект изменился с момента чтения")
		pr.Current = renderUnit(current)
		out.problem = pr
		return nil
	}
	op := oprec.Op{V: oprec.FormatV, ID: operationID(), Actor: p.session.Login, Single: true, CreatedAt: p.operations.now(), State: "running", Items: []oprec.Item{{
		Index: 0, TargetID: p.uid, Action: "patch", Req: json.RawMessage(p.body), State: "wait", Version: p.ifMatch,
	}}}
	_, existing, err := p.operations.Records.Create(ctx, p.operations.KV, op, oprec.Idem{}, recs, p.operations.Runner.Instance)
	if err != nil {
		return err
	}
	finished, err := p.operations.runDirect(*existing, idx, nil, p.session)
	if err != nil {
		return err
	}
	if failed := firstFailed(finished.Items); failed != nil {
		pr, _ := itemProblem(*failed).(*problem.Problem)
		out.problem = pr
		return nil
	}
	_, currentIndex, err := rebuildIndex(ctx, p.src, p.session, idx, func(ctx context.Context, previous *index.Index) (*index.Index, error) {
		return index.BuildVersioned(ctx, p.w.NGP, p.w.NGP, p.w.Versions, previous)
	})
	if err != nil {
		return err
	}
	updated, err := currentIndex.Get(p.uid)
	if err != nil {
		return err
	}
	finalRecords, err := p.w.Versions.ReadKeys(ctx, p.w.NGP, []string{p.uid})
	if err != nil {
		return err
	}
	updated = index.ApplyRecord(updated, finalRecords[p.uid])
	out.entry, out.idx = updated, currentIndex
	return nil
}

// readFresh — шаг 2: записи SharedKV, затем камеры из NGP и сверка наблюдателя: хэш полной группы
// свежего объекта не равен записанному — n поднимается до сверки If-Match; просроченный чужой захват
// восстанавливается (unitver.Observe). stale — запись сменилась во время чтения: читать заново.
func (p *patchRun) readFresh(ctx context.Context, idx *index.Index, targets []string) (map[string]unitver.Record, map[string]index.FreshCamera, bool, error) {
	store, kv := p.w.Versions, p.w.NGP
	read, err := store.ReadKeys(ctx, kv, targets)
	if err != nil {
		return nil, nil, false, err
	}
	fresh, err := index.LoadCameras(ctx, kv, idx, targets)
	if err != nil {
		return nil, nil, false, err
	}
	seen := make(map[string]unitver.Hashes, len(fresh))
	for uid, f := range fresh {
		if seen[uid], err = f.Hashes(read[uid].Props); err != nil {
			return nil, nil, false, err
		}
	}
	observed, err := store.Observe(ctx, kv, read, seen)
	if err != nil {
		return nil, nil, false, err
	}
	return observed.Records, fresh, len(observed.Stale) > 0, nil
}

// foreignPending сообщает, держит ли цели чужой захват. opHeld — захват операции (op/<id>): его не ждут,
// а сразу отвечают 409 BUSY (../consolem/api/BACKEND.md:117; Р-5, 2 = А). Короткий захват одиночной
// правки ждётся до BusyWait.
func (p *patchRun) foreignPending(ctx context.Context, recs map[string]unitver.Record, targets []string) (foreign, opHeld bool, err error) {
	for _, uid := range targets {
		rec, ok := recs[uid]
		if !ok {
			continue
		}
		switch p.w.Versions.State(rec, p.owner) {
		case unitver.PendingActive:
			foreign = true
		case unitver.PendingOp:
			busy, err := p.w.Versions.OpBusy(ctx, p.w.NGP, rec, uid)
			if err != nil {
				return false, false, err
			}
			if busy {
				return true, true, nil
			}
		}
	}
	return foreign, false, nil
}

// write — шаги 6–8 под своим захватом. Ошибок не возвращает: исход записан в out.
func (p *patchRun) write(ctx context.Context, idx *index.Index, held map[string]unitver.Record, fresh index.FreshCamera,
	merged index.Entry, patch unitpatch.Patch, target writeTarget, targets []string, out *patchOutcome) {
	store, kv := p.w.Versions, p.w.NGP
	// Шаг 6: только props — без ChangeConfig.
	if len(target.channel) == 0 && len(target.device) == 0 && len(target.stream) == 0 && len(target.binding) == 0 &&
		len(target.added) == 0 && len(target.changed) == 0 && len(target.removed) == 0 {
		hashes, err := fresh.Hashes(target.props)
		if err != nil {
			p.release(ctx, held, nil, out, err)
			return
		}
		recs, err := p.finishRecords(ctx, held, map[string]unitver.Update{
			p.uid: {Hashes: hashes, Props: target.props, SetProps: true, Bump: true},
		}, true, fresh.Entry, merged)
		if err != nil {
			p.finishFailed(err, out)
			return
		}
		p.publish(ctx, idx, map[string]index.FreshCamera{p.uid: fresh}, recs, out)
		return
	}

	// Шаг 7: ChangeConfig со сроком захвата.
	budget := store.CallBudget(held[p.uid].Pending)
	if budget <= 0 {
		p.release(ctx, held, nil, out, nil)
		out.problem = problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "срок захвата истёк до записи, повторите")
		out.retry = true
		return
	}
	changes := slices.Clone(target.changed)
	if len(target.channel) > 0 {
		changes = append(changes, ngp.UnitChange{UID: fresh.ChannelUID, Type: "VideoChannel", Props: target.channel})
	}
	if len(target.device) > 0 {
		changes = append(changes, ngp.UnitChange{UID: fresh.DeviceUID, Type: "DeviceIpint", Props: target.device})
	}
	var streamErr error
	if len(target.binding) > 0 {
		if len(fresh.Entry.Archives) == 0 {
			streamErr = errors.New("у камеры нет привязки архива")
		} else {
			archive, err := idx.Get(fresh.Entry.Archives[0])
			if err != nil {
				streamErr = err
			} else if stream, ok := cameraStreamByID(idx, fresh.Entry.UID, target.binding["stream_index"]); ok {
				target.binding["streaming_id"] = stream.NGPUID
				changes = append(changes, ngp.UnitChange{
					UID: ngp.ArchiveContextUID(archive.NGPUID, fresh.Entry.NGPUID), Type: "ArchiveContext", Props: target.binding,
				})
			} else {
				streamErr = errors.New("поток записи не найден")
			}
		}
	}
	if len(target.stream) > 0 {
		units, _, _, err := kv.ListUnitsStream(ctx, []string{fresh.ChannelUID}, 5)
		streamErr = err
		if err == nil && len(units) == 1 {
			for _, child := range units[0].Children {
				if child.Type == "Streaming" {
					changes = append(changes, ngp.UnitChange{UID: child.UID, Type: "Streaming", Props: target.stream})
					break
				}
			}
		}
	}
	changes = drvparams.MergeUnitChanges(changes)
	callCtx, cancel := context.WithTimeout(ctx, budget)
	result, callErr := kv.ChangeConfig(callCtx, target.added, changes, target.removed)
	cancel()
	if streamErr != nil {
		callErr = streamErr
	}
	ok := callErr == nil && len(result.Failed) == 0
	if !ok {
		slog.Warn("ChangeConfig камеры не подтверждён", "uid", p.uid, "error", callErr, "failed", result.Failed)
	}

	// Шаг 8: перечитать камеры и записать итог по таблице исходов.
	again, readErr := index.LoadCameras(ctx, kv, idx, targets)
	if readErr != nil {
		bump := make(map[string]unitver.Update, len(held))
		for uid := range held {
			bump[uid] = unitver.Update{Bump: true}
		}
		recs, err := store.Finish(ctx, kv, held, p.owner, bump)
		if err != nil {
			p.finishFailed(err, out)
			return
		}
		p.publish(ctx, idx, nil, recs, out)
		out.problem = problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, "исход записи неизвестен: камера не перечитана")
		return
	}
	// LoadCameras не читает хранилища и переносит поля архива из старого индекса
	// (internal/index/fresh.go:67-68). Правку привязки архива (stream) проверяем и хэшируем
	// по полному свежему чтению NGP, иначе наблюдатель увидит другой хэш archive и поднимет версию.
	var rebuilt *index.Index
	if len(target.binding) > 0 {
		if full, err := index.BuildVersioned(ctx, kv, nil, nil, idx); err == nil {
			rebuilt = full
			if entry, getErr := full.Get(p.uid); getErr == nil {
				fresh := again[p.uid]
				fresh.Entry.Properties = entry.Properties
				fresh.Entry.Archives = entry.Archives
				again[p.uid] = fresh
			}
		}
	}
	// Исход неизвестен: правка применена, если свежие поля и параметры драйвера равны желаемым.
	success := ok || !patch.PasswordSet && patchApplied(merged, again[p.uid].Entry, patch) && p.driverApplied(ctx, idx, fresh.Entry)
	updates := make(map[string]unitver.Update, len(held))
	for uid := range held {
		props := held[uid].Props
		u := unitver.Update{Bump: true}
		if uid == p.uid && success && target.setProp {
			props, u.Props, u.SetProps = target.props, target.props, true
		}
		hashes, err := again[uid].Hashes(props)
		if rebuilt != nil && err == nil {
			if groups, groupErr := rebuilt.HashGroups(map[string]map[string]any{uid: props}); groupErr != nil {
				err = groupErr
			} else if h, found := groups[uid]; found {
				hashes = h
			}
		}
		if err != nil {
			p.release(ctx, held, nil, out, err)
			return
		}
		u.Hashes = hashes
		updates[uid] = u
	}
	recs, err := p.finishRecords(ctx, held, updates, success, fresh.Entry, merged)
	if err != nil {
		p.finishFailed(err, out)
		return
	}
	if len(target.stream) > 0 || len(target.binding) > 0 {
		p.streamChanged = true
	}
	p.publish(ctx, idx, again, recs, out)
	if !success {
		out.problem = problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, "NGP не подтвердил запись, повторите")
	}
}

func (p *patchRun) finishRecords(ctx context.Context, held map[string]unitver.Record, updates map[string]unitver.Update,
	success bool, before, after index.Entry) (map[string]unitver.Record, error) {
	if p.w.Operations == nil || !success {
		return p.w.Versions.Finish(ctx, p.w.NGP, held, p.owner, updates)
	}
	undoBefore, undoAfter := patchFields(before, p.body), patchFields(after, p.body)
	// drv.*: значения «до» и «после» — из проверки (drvparams.Check); равное текущему в правку не вошло.
	for _, change := range p.drv {
		undoBefore[change.Field], undoAfter[change.Field] = change.Before, change.After
	}
	return p.finishItem(ctx, held, updates, oprec.Item{
		Index: 0, TargetID: p.uid, Action: "patch", Req: redactJSON(p.body), State: "ok",
		Undo: oprec.Undo{Before: rawJSONValue(undoBefore), After: rawJSONValue(undoAfter)},
	})
}

// finishItem записывает итог и одиночную операцию из одного шага.
func (p *patchRun) finishItem(ctx context.Context, held map[string]unitver.Record, updates map[string]unitver.Update,
	item oprec.Item) (map[string]unitver.Record, error) {
	if p.w.Operations == nil {
		return p.w.Versions.Finish(ctx, p.w.NGP, held, p.owner, updates)
	}
	now := time.Now()
	if p.w.Now != nil {
		now = p.w.Now()
	}
	op := oprec.Op{
		V: oprec.FormatV, ID: operationID(), Actor: p.session.Login, Single: true,
		CreatedAt: now, State: "done", FinishedAt: &now, Items: []oprec.Item{item},
	}
	history, err := p.w.Operations.ReadHistory(ctx, p.w.NGP)
	if err != nil {
		return nil, err
	}
	recs, err := p.w.Operations.FinishSingle(ctx, p.w.NGP, op, history, now, held, p.owner, updates)
	if !errors.Is(err, oprec.ErrConflict) {
		return recs, err
	}
	// history всё время перехватывал другой писатель (К1-3). Правка камеры уже в NGP: записываем
	// итог и снимаем захват без истории — правка не попадёт в стопку отката, но камера не будет
	// занята до конца срока захвата, а администратор не получит 502 за чужую правку другой камеры.
	slog.Warn("история правки не записана: конфликт CAS на history, итог записан без неё",
		"uid", p.uid, "operation", op.ID)
	return p.w.Versions.Finish(ctx, p.w.NGP, held, p.owner, updates)
}

func patchFields(entry index.Entry, body json.RawMessage) map[string]any {
	var patch unitpatch.Patch
	_ = json.Unmarshal(body, &patch)
	fields := map[string]any{}
	if patch.Name != nil {
		fields["name"] = entry.Name
	}
	if patch.Folders != nil {
		fields["folders"] = entry.Folders
	}
	for name := range patch.Properties {
		// drv.* в индексе нет: их значения кладёт finishRecords из проверки правки.
		if name != "password" && !drvparams.IsField(name) {
			fields[name] = entry.Properties[name]
		}
	}
	return fields
}

// driverApplied — значения drv.* правки уже в NGP (свежее чтение параметров драйвера); сбой чтения — нет.
func (p *patchRun) driverApplied(ctx context.Context, idx *index.Index, entry index.Entry) bool {
	if len(p.drv) == 0 {
		return true
	}
	wanted := make(map[string]any, len(p.drv))
	for _, change := range p.drv {
		wanted[change.Field] = change.After
	}
	fields, err := drvparams.ReadCamera(ctx, p.w.NGP, idx, entry)
	return err == nil && drvparams.Matches(fields, wanted)
}

// release снимает захват без итога (шаг 7: срок истёк) или после внутренней ошибки.
func (p *patchRun) release(ctx context.Context, held map[string]unitver.Record, upd map[string]unitver.Update, out *patchOutcome, cause error) {
	if _, err := p.w.Versions.Finish(ctx, p.w.NGP, held, p.owner, upd); err != nil {
		slog.Warn("не удалось снять захват записи камеры", "uid", p.uid, "error", err)
	}
	if cause != nil {
		slog.Error("запись камеры прервана", "uid", p.uid, "error", cause)
		out.problem = problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, "запись прервана, повторите")
	}
}

// finishFailed — итог не записан: захват перехвачен (ErrLost) или SharedKV недоступен — 502.
// Конфликт только на history сюда не доходит: finishRecords пишет итог без истории (К1-3).
func (p *patchRun) finishFailed(err error, out *patchOutcome) {
	slog.Warn("итог записи камеры не записан", "uid", p.uid, "error", err)
	out.problem = problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, "исход записи неизвестен, повторите")
}

// publish подставляет свежие камеры и новые версии в свой индекс, публикует разницу и готовит ответ.
func (p *patchRun) publish(ctx context.Context, idx *index.Index, fresh map[string]index.FreshCamera, recs map[string]unitver.Record, out *patchOutcome) {
	if p.streamChanged {
		_, updated, _ := rebuildIndex(ctx, p.src, p.session, idx, func(ctx context.Context, previous *index.Index) (*index.Index, error) {
			return index.BuildVersioned(ctx, p.w.NGP, p.w.NGP, p.w.Versions, previous)
		})
		if updated != nil {
			if p.publisher != nil {
				p.publisher.Publish(sharedStream, index.Diff(idx.Shared(), updated.Shared()))
			}
			if entry, getErr := updated.Get(p.uid); getErr == nil {
				out.entry = index.ApplyRecord(entry, recs[p.uid])
			}
			out.idx = updated
			return
		}
	}
	updated := applyToIndex(ctx, p.src, p.publisher, p.session, idx, fresh, recs)
	if f, ok := fresh[p.uid]; ok {
		out.entry = index.ApplyRecord(f.Entry, recs[p.uid])
	} else if entry, err := updated.Get(p.uid); err == nil {
		out.entry = index.ApplyRecord(entry, recs[p.uid])
	}
	out.idx = updated
}

// applyToIndex подставляет свежие камеры и записи SharedKV в кэш индекса пользователя и публикует
// разницу (ADR-008: писатель не ждёт события NGP). Источник без IndexUpdater или ключа без индекса — idx.
func applyToIndex(ctx context.Context, src IndexSource, publisher ChangePublisher, session ngp.Session,
	idx *index.Index, fresh map[string]index.FreshCamera, recs map[string]unitver.Record) *index.Index {
	apply := func(cur *index.Index) *index.Index {
		withVersions, _ := cur.WithCameras(fresh).WithVersions(recs, cur)
		return withVersions
	}
	var old, next *index.Index
	var err error
	if ed, ok := src.(IndexEditor); ok {
		old, next, err = ed.Edit(ctx, func(cur *index.Index) (*index.Index, []index.Change, error) {
			return apply(cur), nil, nil
		})
	} else if up, ok := src.(IndexUpdater); ok {
		old, next, err = up.Update(ctx, session, apply)
	} else {
		return idx
	}
	if err != nil {
		if !errors.Is(err, index.ErrGone) {
			slog.Warn("итог записи не подставлен в индекс", "error", err)
		}
		return idx
	}
	if publisher != nil {
		publisher.Publish(sharedStream, index.Diff(old, next))
	}
	return next
}

// catchUp — чтение камеры на экземпляре, который ещё не узнал о чужой записи: событие NGP и опрос
// записей приходят позже ответа писателя, а клиент читает через другой экземпляр (чередователь К-1,
// ../consolem/tests/api-hardware.js:42). Одна сверка записи SharedKV по ключу; версия записи новее
// индекса и хэши свежей камеры с ней сходятся — камера и версия подставляются в индекс.
// Любой сбой — запись индекса как есть: живой индекс догонит её сам.
func (wr *UnitWriter) catchUp(ctx context.Context, src IndexSource, publisher ChangePublisher, session ngp.Session,
	idx *index.Index, entry index.Entry) (index.Entry, *index.Index) {
	recs, err := wr.Versions.ReadKeys(ctx, wr.NGP, []string{entry.UID})
	if err != nil {
		slog.Warn("сверка версии камеры не выполнена", "uid", entry.UID, "error", err)
		return entry, idx
	}
	rec, ok := recs[entry.UID]
	version := unitver.Version(rec)
	if !ok || rec.Unknown || rec.Pending != nil || version == "" || version == entry.Version {
		return entry, idx
	}
	if epoch, n, ok := unitver.ParseVersion(entry.Version); ok && epoch == rec.Epoch && n > rec.N {
		return entry, idx
	}
	fresh, err := index.LoadCameras(ctx, wr.NGP, idx, []string{entry.UID})
	if err != nil {
		slog.Warn("свежее чтение камеры не выполнено", "uid", entry.UID, "error", err)
		return entry, idx
	}
	hashes, err := fresh[entry.UID].Hashes(rec.Props)
	if err != nil || rec.Hashes.Differs(hashes) {
		// NGP изменился после записи: версию поднимет наблюдатель при пересборке.
		return entry, idx
	}
	// LoadCameras берёт поля архива из индекса; их хэш разошёлся с записью — правка сменила архив камеры,
	// и новая версия со старым архивом попала бы в индекс (ПП-1, docs/dev-notes/приёмка-2.1-находки.md).
	if hashes, err = idx.FreshHashes(entry.UID, fresh[entry.UID], rec.Props); err != nil {
		return entry, idx
	}
	if rec.Hashes.Differs(hashes) {
		return wr.catchUpArchive(ctx, src, publisher, session, idx, entry, rec)
	}
	updated := applyToIndex(ctx, src, publisher, session, idx, fresh, map[string]unitver.Record{entry.UID: rec})
	return index.ApplyRecord(fresh[entry.UID].Entry, rec), updated
}

// catchUpArchive — catchUp камеры, у которой чужая правка сменила архив: привязки читаются из NGP, и камера
// подставляется в индекс, только если группа archive сошлась с записью.
func (wr *UnitWriter) catchUpArchive(ctx context.Context, src IndexSource, publisher ChangePublisher, session ngp.Session,
	idx *index.Index, entry index.Entry, rec unitver.Record) (index.Entry, *index.Index) {
	read, err := index.LoadCameraArchive(ctx, wr.NGP, idx, entry.UID)
	if err != nil {
		slog.Warn("свежее чтение архива камеры не выполнено", "uid", entry.UID, "error", err)
		return entry, idx
	}
	hashes, err := idx.FreshHashes(entry.UID, read.Fresh[entry.UID], rec.Props)
	if err != nil || rec.Hashes.Differs(hashes) {
		return entry, idx
	}
	read.Records = map[string]unitver.Record{entry.UID: rec}
	fresh := index.ApplyRecord(read.Fresh[entry.UID].Entry, rec)
	editor, ok := src.(IndexEditor)
	if !ok {
		return fresh, idx
	}
	old, next, err := editor.Edit(ctx, func(cur *index.Index) (*index.Index, []index.Change, error) {
		return cur.PatchRefresh(read)
	})
	if err != nil {
		if !errors.Is(err, index.ErrGone) {
			slog.Warn("чтение архива камеры не подставлено в индекс", "uid", entry.UID, "error", err)
		}
		return fresh, idx
	}
	if publisher != nil {
		publisher.Publish(sharedStream, index.Diff(old, next))
	}
	return fresh, next
}

// writeTargets раскладывает изменённые поля по объектам NGP (план 1.1, раздел 3.2).
func writeTargets(current, merged index.Entry, patch unitpatch.Patch, recProps map[string]any,
	channelUID string, singleChannel bool, currentMasks []index.PrivacyMask) writeTarget {
	t := writeTarget{channel: map[string]any{}, device: map[string]any{}, stream: map[string]any{}, binding: map[string]any{}}
	if merged.Name != current.Name {
		ngp.SetCameraName(t.channel, t.device, merged.Name, singleChannel)
	}
	for name := range patch.Properties {
		before, after := current.Properties[name], merged.Properties[name]
		if reflect.DeepEqual(before, after) {
			continue
		}
		switch name {
		case "identifier":
			ngp.SetCameraIdentifier(t.channel, t.device, stringOrEmpty(after), singleChannel)
		case "login":
			t.device["user"] = stringOrEmpty(after)
		case "fps", "res":
			if source, ok := kinds.Source(merged.Kind, name); ok {
				t.stream[source.Name] = kinds.NGPStreamValue(name, after)
			}
		case "stream":
			t.binding["stream_index"] = after
		case "privacyMasks":
			t.privacyMasks(channelUID, currentMasks, after)
		default:
			if source, ok := kinds.Source(merged.Kind, name); ok && source.From == kinds.SourceServiceData {
				t.setProp = true
			}
		}
	}
	if patch.PasswordSet {
		t.device["password"] = ""
		if patch.Password != nil {
			t.device["password"] = *patch.Password
		}
	}
	t.props = maps.Clone(recProps)
	if t.setProp {
		if t.props == nil {
			t.props = map[string]any{}
		}
		for name := range patch.Properties {
			if source, ok := kinds.Source(merged.Kind, name); ok && source.From == kinds.SourceServiceData {
				if value, ok := merged.Properties[name]; ok {
					t.props[name] = value
				} else {
					delete(t.props, name)
				}
			}
		}
	}
	return t
}

// privacyMasks сопоставляет элементы по позиции в порядке чтения детей канала (В-72).
func (t *writeTarget) privacyMasks(channelUID string, current []index.PrivacyMask, value any) {
	var desired []index.PrivacyMask
	if items, ok := value.([]any); ok {
		desired = make([]index.PrivacyMask, 0, len(items))
		for _, item := range items {
			object, _ := item.(map[string]any)
			points, _ := object["points"].([]any)
			mask := index.PrivacyMask{}
			for _, value := range points {
				point, _ := value.([]any)
				if len(point) == 2 {
					x, _ := point[0].(float64)
					y, _ := point[1].(float64)
					mask.Points = append(mask.Points, [2]float64{x, y})
				}
			}
			desired = append(desired, mask)
		}
	}
	for i := 0; i < min(len(current), len(desired)); i++ {
		if reflect.DeepEqual(current[i].Points, desired[i].Points) {
			continue
		}
		t.changed = append(t.changed, ngp.UnitChange{
			UID: current[i].UID, Type: "PrivacyMask",
			Props: map[string]any{
				"privacy_mask": privacyPolygon(desired[i].Points), "privacy_mask_type": current[i].Type,
			},
		})
	}
	if len(desired) > len(current) {
		for _, mask := range desired[len(current):] {
			t.added = append(t.added, ngp.UnitAdd{
				ParentUID: channelUID, Type: "PrivacyMask",
				Props: map[string]any{"privacy_mask": privacyPolygon(mask.Points), "privacy_mask_type": int32(0)},
			})
		}
	}
	if len(current) > len(desired) {
		for _, mask := range current[len(desired):] {
			t.removed = append(t.removed, ngp.UnitRemove{UID: mask.UID, Type: "PrivacyMask"})
		}
	}
}

func privacyPolygon(points [][2]float64) ngp.SimplePolygon {
	polygon := ngp.SimplePolygon{}
	for _, point := range points {
		polygon.Points = append(polygon.Points, ngp.Point{X: point[0], Y: point[1]})
	}
	return polygon
}

func cameraStreamExists(idx *index.Index, cameraUID string, value any) bool {
	_, ok := cameraStreamByID(idx, cameraUID, value)
	return ok
}

func cameraStreamByID(idx *index.Index, cameraUID string, value any) (index.Entry, bool) {
	code, ok := value.(string)
	if !ok {
		return index.Entry{}, false
	}
	page, err := idx.List(index.Filter{ParentID: cameraUID, Kinds: []string{"stream"}}, "", 1000)
	if err != nil {
		return index.Entry{}, false
	}
	for _, item := range page.Items {
		if item.Entry.Properties["streamId"] == code {
			return item.Entry, true
		}
	}
	return index.Entry{}, false
}

func stringOrEmpty(v any) string {
	s, _ := v.(string)
	return s
}

// patchApplied — все несекретные поля правки, записываемые в NGP, совпали с перечитанной камерой
// (ADR-008, таблица исходов). identifier: null — отсутствие сырого свойства (К-20).
func patchApplied(merged, again index.Entry, patch unitpatch.Patch) bool {
	if patch.Name != nil && merged.Name != again.Name {
		return false
	}
	for _, name := range slices.Sorted(maps.Keys(patch.Properties)) {
		if source, ok := kinds.Source(merged.Kind, name); ok && source.From == kinds.SourceServiceData {
			continue
		}
		if !reflect.DeepEqual(merged.Properties[name], again.Properties[name]) {
			return false
		}
	}
	return true
}

// folderRights — правило контракта «папки ведёт только Администратор» (api-access.js:300, роль с unr):
// правка папки и состава папок объекта (folders). NGP пускает к группам по FEATURE_ACCESS_DEVICES_SETUP
// (../ngp.axxon/BL/NativeBL/GroupManager.cpp:567-571), поэтому отказ даёт бакенд — до проверки полей
// и захвата (П0-2 приёмки 3.2).
func (p *patchRun) folderRights(ctx context.Context, cached index.Entry) (*problem.Problem, error) {
	field := ""
	if cached.Kind != "folder" {
		var object map[string]json.RawMessage
		if json.Unmarshal(p.body, &object) != nil {
			return nil, nil
		}
		if _, ok := object["folders"]; !ok {
			return nil, nil
		}
		field = "/folders"
	}
	admin, err := p.w.NGP.IsAdmin(ctx)
	if err != nil {
		return nil, err
	}
	if admin {
		return nil, nil
	}
	pr := problem.New(http.StatusForbidden, problem.CodePermissionDenied, "Папки ведёт только «Администратор»")
	pr.Field = field
	return pr, nil
}

func permissionDenied() *problem.Problem {
	return problem.New(http.StatusForbidden, problem.CodePermissionDenied, "Нет права на настройку камеры")
}

// indexLookup проверяет ссылки x-ref по индексу пользователя.
// indexLookup — ссылки x-ref правки по индексу. missing != nil — сюда пишутся uid, которых нет в индексе.
type indexLookup struct {
	idx     *index.Index
	missing *[]string
}

func (l indexLookup) Exists(uid string, ref unitpatch.Ref) bool {
	entry, err := l.idx.Get(uid)
	if err != nil {
		if l.missing != nil {
			*l.missing = append(*l.missing, uid)
		}
		return false
	}
	if slices.Contains(ref.Kinds, entry.Kind) {
		return true
	}
	for _, profile := range kinds.Implements(entry.Kind) {
		if slices.Contains(ref.Implements, profile) {
			return true
		}
	}
	return len(ref.Kinds) == 0 && len(ref.Implements) == 0
}

// patchWritable — что пропускает unitpatch.Validate правки PATCH /units/{uid}. folders — не поле
// Unit.writable (там name и имена свойств, ../consolem/api/openapi.json, Unit.writable): состав папок
// пишет общий путь правки (patchFields, opstep camera и detector); validateUnits (units_write.go) берёт тот же список.
// Виды со своим путём (том, хранилище, домен, поток) папок не пишут — им folders не добавляем.
func patchWritable(kind string) []string {
	writable := kinds.Writable(kind)
	switch kind {
	case "volume", "storage", "domain", "stream":
		return writable
	}
	if len(writable) > 0 {
		writable = append(writable, "folders")
	}
	return writable
}

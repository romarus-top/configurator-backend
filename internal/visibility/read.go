package visibility

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
)

const (
	apBatchSize = 2000
	apMask      = 5
	firstRetry  = 100 * time.Millisecond
	maxRetry    = 5 * time.Second
)

type cameraCatalog struct {
	idx     *index.Index
	version uint64
	aps     []string
	known   map[string]struct{}
	devices map[string]string
}

// cameras строит список один раз для текущего индекса, независимо от числа наборов ролей.
func (s *Store) cameras(idx *index.Index) *cameraCatalog {
	s.catalogMu.Lock()
	defer s.catalogMu.Unlock()
	previous := s.catalog.Load()
	if previous != nil && previous.idx == idx {
		return previous
	}
	catalog := &cameraCatalog{idx: idx, version: 1, devices: make(map[string]string)}
	if previous != nil {
		catalog.version = previous.version + 1
	}
	limit := 2000
	for device, info := range idx.Devices() {
		catalog.devices[extid.FromNGP(device)] = device
		limit += len(info.Cameras)
	}
	catalog.known = make(map[string]struct{}, limit)
	// В списке также есть камеры, для которых индекс ещё не знает устройство.
	filter := index.Filter{Kinds: []string{"camera"}}
	for cursor := ""; ; {
		page, err := idx.List(filter, cursor, limit)
		if err != nil {
			return nil
		}
		for _, item := range page.Items {
			catalog.aps = append(catalog.aps, item.Entry.NGPUID)
			catalog.known[item.Entry.NGPUID] = struct{}{}
		}
		cursor = page.NextCursor
		if cursor == "" {
			break
		}
	}
	s.catalog.Store(catalog)
	return catalog
}

func deviceAPs(idx *index.Index, ap string) []string {
	device, ok := idx.Device(ap)
	if !ok {
		if entry, found := idx.ByNGP(ap); found {
			device.Cameras = idx.DeviceCameras(entry.UID)
		}
	}
	aps := make([]string, 0, len(device.Cameras))
	for _, uid := range device.Cameras {
		if camera, err := idx.Get(uid); err == nil {
			aps = append(aps, camera.NGPUID)
		}
	}
	return aps
}

func (s *Store) requestScan(set *roleSet, idx *index.Index) {
	if idx == nil || (set.view != nil && set.view.unrestricted && !set.reload) {
		return
	}
	// Сверяем указатель без захвата catalogMu, пока фоновая горутина перечисляет камеры.
	if catalog := s.catalog.Load(); catalog != nil && catalog.idx == idx && set.scanned == catalog.version {
		return
	}
	if set.reading != idx {
		set.scan = idx
	}
}

type readJob struct {
	reload bool
	idx    *index.Index
	dirty  map[string]struct{}
	// rightsTook — время чтения глобальных прав, только для журнала.
	rightsTook time.Duration
}

// startRead вызывается под mu. Для набора выполняется только одно чтение общих AP.
func (s *Store) startRead(set *roleSet) {
	if set.stopRead != nil || s.ctx.Err() != nil || (!set.reload && set.scan == nil && len(set.dirty) == 0) {
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	set.stopRead = cancel
	job := readJob{reload: set.reload, idx: set.scan, dirty: set.dirty}
	set.reading = job.idx
	set.reload, set.scan, set.dirty = false, nil, nil

	go func() {
		defer cancel()
		s.readShared(ctx, set, job)
		s.mu.Lock()
		defer s.mu.Unlock()
		set.stopRead = nil
		set.reading = nil
		if s.sets[set.key] == set {
			s.startRead(set)
		}
	}()
}

func (s *Store) readShared(ctx context.Context, set *roleSet, job readJob) {
	var next *roleView
	if job.reload {
		start := time.Now()
		rights := s.readGlobal(ctx, set)
		job.rightsTook = time.Since(start)
		if rights == nil {
			return
		}
		next = rights
		if next.unrestricted {
			s.publish(ctx, set, job, next, nil, nil)
			return
		}
		s.mu.Lock()
		if ctx.Err() == nil && set.view != nil && set.view.unrestricted {
			// Отзыв неограниченного доступа уже известен. Ограниченная область ещё строится.
			set.view = nil
		}
		s.mu.Unlock()
	}
	if job.idx == nil {
		job.idx = s.source.Current()
	}
	if job.idx == nil && job.reload {
		// Права уже известны, но общий индекс пока не готов.
		for job.idx == nil {
			if !pause(ctx, firstRetry) {
				return
			}
			job.idx = s.source.Current()
		}
	}

	var catalog *cameraCatalog
	if job.idx != nil {
		catalog = s.cameras(job.idx)
	}
	s.mu.RLock()
	aps := s.sharedAPs(set, job, catalog)
	s.mu.RUnlock()
	forms := s.readForms(ctx, aps, func(batch []string) ([]string, string) {
		idx := s.source.Current()
		s.mu.RLock()
		defer s.mu.RUnlock()
		session := set.session
		if !session.ExpiresAt.IsZero() && time.Now().After(session.ExpiresAt) {
			session = set.last
		}
		batch = slices.DeleteFunc(batch, func(ap string) bool {
			if s.arms[ap] != nil {
				return true
			}
			if idx == nil || idx == job.idx {
				return false
			}
			_, exists := idx.ByNGP(ap)
			return !exists
		})
		return batch, session.Token
	})
	s.publish(ctx, set, job, next, catalog, forms)
}

// sharedAPs вызывается под mu: активная частная охрана читается отдельно.
func (s *Store) sharedAPs(set *roleSet, job readJob, catalog *cameraCatalog) []string {
	if !job.reload && (set.view == nil || set.view.unrestricted) {
		return nil
	}
	var aps []string
	if catalog != nil && (job.reload || set.scanned != catalog.version) {
		for _, ap := range catalog.aps {
			if _, known := setForm(set, ap); !known || job.reload {
				if _, dirty := job.dirty[ap]; !dirty && s.arms[ap] == nil {
					aps = append(aps, ap)
				}
			}
		}
	}
	for ap := range job.dirty {
		if s.arms[ap] == nil {
			aps = append(aps, ap)
		}
	}
	return aps
}

func setForm(set *roleSet, ap string) (ngp.UnitForm, bool) {
	if set.view == nil {
		return ngp.FormUnknown, false
	}
	form, ok := set.view.forms[ap]
	return form, ok
}

func (s *Store) readGlobal(ctx context.Context, set *roleSet) *roleView {
	for backoff := firstRetry; ctx.Err() == nil; backoff = min(2*backoff, maxRetry) {
		view := &roleView{}
		err := s.system.Do(ctx, func(ctx context.Context, _ ngp.Session) error {
			permissions, err := s.global.GlobalPermissions(ctx, set.roles)
			if err != nil {
				return err
			}
			for _, role := range set.roles {
				p := permissions[role]
				view.unrestricted = view.unrestricted || p.UnrestrictedAccess == ngp.UnrestrictedYes
				view.archives = view.archives || slices.Contains(p.FeatureAccess, ngp.FeatureArchivesSetup)
			}
			return nil
		})
		if err == nil {
			return view
		}
		if ctx.Err() != nil {
			// Отмена — не ошибка NGP: ResetAll (событие 80) или Forget остановили чтение, и ждущий запрос
			// дождётся перечитывания (приёмка ФВ-1, П3-1: 503 сброса стенда на событиях SharedKV).
			break
		}
		// Ошибка NGP: первый запрос не ждёт повторов и сразу получает 503 формы прогрева.
		s.mu.Lock()
		s.finishFirstRead(set)
		s.mu.Unlock()
		if !pause(ctx, backoff) {
			break
		}
	}
	return nil
}

// finishFirstRead вызывается под mu: отпускает запросы, ждущие первого чтения набора.
func (s *Store) finishFirstRead(set *roleSet) {
	if set.firstRead != nil {
		close(set.firstRead)
		set.firstRead = nil
	}
}

func (s *Store) publish(ctx context.Context, set *roleSet, job readJob, next *roleView, catalog *cameraCatalog, forms map[string]ngp.UnitForm) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil || s.sets[set.key] != set {
		return
	}
	// Событие могло прийти, пока RPC ещё читался.
	for ap := range set.dirty {
		delete(forms, ap)
	}
	for ap := range s.arms {
		delete(forms, ap)
	}
	if job.reload {
		next.forms = forms
		set.view = next
		set.session = set.last
		if next.unrestricted {
			s.clearPrivate(set)
		} else {
			s.invalidatePrivate(set)
		}
	}
	if catalog != nil {
		if !job.reload && set.view != nil && set.scanned != catalog.version {
			for ap := range set.view.forms {
				if _, present := catalog.known[ap]; !present {
					delete(set.view.forms, ap)
				}
			}
		}
		set.scanned = catalog.version
	}
	if !job.reload && set.view != nil && !set.view.unrestricted {
		maps.Copy(set.view.forms, forms)
	}
	if set.firstRead != nil && set.view != nil {
		// Время первого чтения — в журнал: на стенде иначе нечем измерить ожидание (находка П0-3).
		opaque, readOnly := 0, 0
		for _, form := range set.view.forms {
			switch form {
			case ngp.FormOpaque:
				opaque++
			case ngp.FormReadOnly:
				readOnly++
			}
		}
		slog.Info("видимость: набор прочитан", "roles", len(set.roles), "unrestricted", set.view.unrestricted,
			"channels", len(set.view.forms), "opaque", opaque, "read_only", readOnly,
			"rights_ms", job.rightsTook.Milliseconds(), "total_ms", time.Since(set.started).Milliseconds())
	}
	s.finishFirstRead(set)
}

// readForms сохраняет решённые AP между попытками и считает пропуск AP неполным ответом.
func (s *Store) readForms(ctx context.Context, aps []string, prepare func([]string) ([]string, string)) map[string]ngp.UnitForm {
	forms := make(map[string]ngp.UnitForm, len(aps))
	for backoff := firstRetry; len(aps) != 0 && ctx.Err() == nil; backoff = min(2*backoff, maxRetry) {
		var pending []string
		for batch := range slices.Chunk(aps, apBatchSize) {
			if ctx.Err() != nil {
				break
			}
			batch, token := prepare(batch)
			if len(batch) == 0 {
				continue
			}
			result, err := s.units.ListUnitsByAccessPointsComplete(ngp.WithToken(ctx, token), batch, apMask)
			if err != nil {
				pending = append(pending, batch...)
				continue
			}
			resolved := make(map[string]ngp.UnitForm, len(batch))
			channelForms(result.Units, resolved)
			for _, ap := range result.NotFound {
				resolved[ap] = ngp.FormOpaque
			}
			for _, ap := range result.Unresolved {
				delete(resolved, ap)
			}
			for _, ap := range batch {
				if form, ok := resolved[ap]; ok {
					forms[ap] = form
				} else {
					pending = append(pending, ap)
				}
			}
		}
		aps = pending
		if len(aps) != 0 && !pause(ctx, backoff) {
			break
		}
	}
	return forms
}

// channelForms учитывает только видеоканал. Его основной поток имеет ту же AP.
func channelForms(units []ngp.Unit, forms map[string]ngp.UnitForm) {
	for _, unit := range units {
		if unit.Type == "VideoChannel" {
			forms[unit.AccessPoint] = unit.Form
		}
		channelForms(unit.Children, forms)
	}
}

func pause(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

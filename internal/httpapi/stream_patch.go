package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"reflect"

	"configurator-backend/internal/index"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/unitpatch"
	"configurator-backend/internal/unitver"
)

func (p *patchRun) runStream(ctx context.Context, out *patchOutcome, idx *index.Index, cached index.Entry, patch unitpatch.Patch) {
	store, kv := p.w.Versions, p.w.NGP
	recs, err := store.ReadKeys(ctx, kv, []string{p.uid})
	if err != nil {
		out.problem = problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, err.Error())
		return
	}
	foreign, _, err := p.foreignPending(ctx, recs, []string{p.uid})
	if err != nil {
		out.problem = problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, err.Error())
		return
	}
	if foreign {
		out.problem = problem.New(http.StatusConflict, problem.CodeBusy, "Поток правит другая операция")
		return
	}
	current := index.ApplyRecord(cached, recs[p.uid])
	if current.Version != p.ifMatch {
		pr := problem.New(http.StatusPreconditionFailed, problem.CodeVersionMismatch, "Объект изменился с момента чтения")
		pr.Current = renderUnit(current)
		out.problem = pr
		return
	}
	// Имя потока NGP не хранит: ListUnits отдаёт переведённое имя по номеру, а display_name
	// ChangeVideoStream не читает (../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:184-189,
	// IpintChangeUnit.cpp:851-927; решение владельца 2026-11-28, А-24-1).
	if patch.Name != nil && *patch.Name != current.Name {
		pr := problem.New(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Имя потока NGP не хранит")
		pr.Field = "/name"
		out.problem = pr
		return
	}
	merged, changed := unitpatch.Merge(current, patch)
	held, conflict, err := store.Acquire(ctx, kv, recs, []string{p.uid}, p.owner)
	if err != nil || conflict {
		out.problem = problem.New(http.StatusConflict, problem.CodeBusy, "Поток правит другая операция")
		return
	}
	var finished map[string]unitver.Record
	finish := func(bump bool) {
		updates := map[string]unitver.Update{}
		if bump {
			updates[p.uid] = unitver.Update{Bump: true}
		}
		var err error
		finished, err = store.Finish(ctx, kv, held, p.owner, updates)
		if err != nil {
			out.problem = problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, err.Error())
		}
	}
	if !changed {
		finish(false)
		out.entry, out.idx = current, idx
		return
	}
	props := map[string]any{}
	for _, name := range []string{"fps", "res"} {
		if _, ok := patch.Properties[name]; ok {
			if source, found := kinds.Source("stream", name); found {
				props[source.Name] = kinds.NGPStreamValue(name, merged.Properties[name])
			}
		}
	}
	budget := store.CallBudget(held[p.uid].Pending)
	if budget <= 0 {
		finish(true)
		out.problem = problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "срок захвата истёк")
		return
	}
	callCtx, cancel := context.WithTimeout(ctx, budget)
	result, callErr := kv.ChangeConfig(callCtx, nil, []ngp.UnitChange{{UID: cached.NGPUID, Type: "Streaming", Props: props}}, nil)
	cancel()
	if callErr != nil || len(result.Failed) > 0 {
		finish(true)
		out.problem = problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "NGP не подтвердил правку потока")
		return
	}
	_, updated, err := rebuildIndex(ctx, p.src, p.session, idx, func(ctx context.Context, previous *index.Index) (*index.Index, error) {
		return index.BuildVersioned(ctx, kv, kv, store, previous)
	})
	if updated == nil {
		finish(true)
		out.problem = problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, err.Error())
		return
	}
	fresh, err := updated.Get(p.uid)
	if err != nil || !streamPatchApplied(fresh, merged, patch) {
		finish(true)
		out.problem = problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "правка потока не прочитана обратно")
		return
	}
	finish(true)
	if out.problem != nil {
		return
	}
	if p.publisher != nil {
		changes := index.Diff(idx.Shared(), updated.Shared())
		p.publisher.Publish(sharedStream, changes)
	}
	// Версия ответа — из записи, которую поднял Finish, а не из перестроенного индекса:
	// по ней клиент шлёт следующий If-Match.
	out.entry, out.idx = index.ApplyRecord(fresh, finished[p.uid]), updated
}

func streamPatchApplied(fresh, merged index.Entry, patch unitpatch.Patch) bool {
	for name := range patch.Properties {
		if !reflect.DeepEqual(fresh.Properties[name], merged.Properties[name]) && fmt.Sprint(fresh.Properties[name]) != fmt.Sprint(merged.Properties[name]) {
			return false
		}
	}
	return true
}

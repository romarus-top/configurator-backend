package schedexec

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"

	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
	"google.golang.org/protobuf/proto"
)

// buildDelta строит единую дельту от фактических зон бакенда к желаемым (ADR-032, п. 9.4).
// Существующие листья с тем же id обновляются через modified_intervals (Н-183, П-2).
func buildDelta(actual, desired map[string]*tzpb.TimeZone) (*tzpb.ChangeTimeZonesRequest, bool) {
	req := &tzpb.ChangeTimeZonesRequest{}

	for _, id := range slices.Sorted(maps.Keys(actual)) {
		if _, ok := desired[id]; !ok {
			req.RemovedZones = append(req.RemovedZones, id)
		}
	}

	for _, id := range slices.Sorted(maps.Keys(desired)) {
		want := desired[id]
		got, exists := actual[id]
		if !exists {
			req.AddedZones = append(req.AddedZones, proto.CloneOf(want))
			continue
		}
		if got.GetName() != want.GetName() {
			req.ModifiedZones = append(req.ModifiedZones, &tzpb.TimeZone{
				Id:   id,
				Name: want.GetName(),
			})
		}
		gotLeaves := make(map[string]*tzpb.TZInterval, len(got.GetIntervals()))
		for _, leaf := range got.GetIntervals() {
			gotLeaves[leaf.GetId()] = leaf
		}
		wantLeaves := make(map[string]*tzpb.TZInterval, len(want.GetIntervals()))
		for _, leaf := range want.GetIntervals() {
			wantLeaves[leaf.GetId()] = leaf
		}
		for _, leafID := range slices.Sorted(maps.Keys(gotLeaves)) {
			if _, ok := wantLeaves[leafID]; !ok {
				req.RemovedIntervals = append(req.RemovedIntervals, leafID)
			}
		}
		for _, leafID := range slices.Sorted(maps.Keys(wantLeaves)) {
			wantLeaf := wantLeaves[leafID]
			gotLeaf, ok := gotLeaves[leafID]
			if !ok {
				req.AddedIntervals = append(req.AddedIntervals, &tzpb.ChangeTimeZonesRequest_NewIntervalEntry{
					TimezoneId: id,
					Value:      proto.CloneOf(wantLeaf),
				})
				continue
			}
			if !proto.Equal(gotLeaf, wantLeaf) {
				req.ModifiedIntervals = append(req.ModifiedIntervals, proto.CloneOf(wantLeaf))
			}
		}
	}

	empty := len(req.RemovedZones) == 0 &&
		len(req.RemovedIntervals) == 0 &&
		len(req.ModifiedZones) == 0 &&
		len(req.ModifiedIntervals) == 0 &&
		len(req.AddedZones) == 0 &&
		len(req.AddedIntervals) == 0
	return req, !empty
}

func hashDelta(req *tzpb.ChangeTimeZonesRequest) string {
	raw, _ := proto.MarshalOptions{Deterministic: true}.Marshal(req)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// splitDelta разбивает большую дельту на пакеты не тяжелее maxOps операций Consul /v1/txn (Н-182, П-1).
// Стоимость: removed_intervals / added_intervals — 2 оп., modified_zones / modified_intervals — 1 оп.,
// added_zones / removed_zones — 1 оп. за саму зону + 2 оп. за каждый вложенный лист.
func splitDelta(req *tzpb.ChangeTimeZonesRequest, actual map[string]*tzpb.TimeZone, maxOps int) []*tzpb.ChangeTimeZonesRequest {
	if maxOps <= 0 {
		maxOps = DefaultMaxBatchOps
	}
	if deltaCost(req, actual) <= maxOps {
		return []*tzpb.ChangeTimeZonesRequest{req}
	}

	var batches []*tzpb.ChangeTimeZonesRequest
	cur := &tzpb.ChangeTimeZonesRequest{}
	curOps := 0
	flush := func() {
		if curOps > 0 {
			batches = append(batches, cur)
			cur = &tzpb.ChangeTimeZonesRequest{}
			curOps = 0
		}
	}
	ensure := func(cost int) {
		if curOps > 0 && curOps+cost > maxOps {
			flush()
		}
	}

	// 1. Удаление лишних интервалов (2 оп. каждый).
	for _, id := range req.RemovedIntervals {
		ensure(2)
		cur.RemovedIntervals = append(cur.RemovedIntervals, id)
		curOps += 2
	}

	// 2. Удаление зон. Если зона содержит слишком много листьев, сначала удаляем её листья частями.
	for _, zoneID := range req.RemovedZones {
		var existingLeaves []*tzpb.TZInterval
		if z := actual[zoneID]; z != nil {
			existingLeaves = z.GetIntervals()
		}
		zoneCost := 1 + 2*len(existingLeaves)
		if zoneCost <= maxOps {
			ensure(zoneCost)
			cur.RemovedZones = append(cur.RemovedZones, zoneID)
			curOps += zoneCost
			continue
		}
		for _, leaf := range existingLeaves {
			ensure(2)
			cur.RemovedIntervals = append(cur.RemovedIntervals, leaf.GetId())
			curOps += 2
		}
		ensure(1)
		cur.RemovedZones = append(cur.RemovedZones, zoneID)
		curOps++
	}

	// 3. Переименование зон (1 оп.).
	for _, z := range req.ModifiedZones {
		ensure(1)
		cur.ModifiedZones = append(cur.ModifiedZones, z)
		curOps++
	}

	// 4. Обновление существующих листьев на месте (1 оп., Н-183).
	for _, leaf := range req.ModifiedIntervals {
		ensure(1)
		cur.ModifiedIntervals = append(cur.ModifiedIntervals, leaf)
		curOps++
	}

	// 5. Создание новых зон: если зона целиком помещается — с листьями, иначе пустая оболочка + листья через added_intervals.
	var deferredAdded []*tzpb.ChangeTimeZonesRequest_NewIntervalEntry
	for _, z := range req.AddedZones {
		zoneCost := 1 + 2*len(z.GetIntervals())
		if zoneCost <= maxOps {
			ensure(zoneCost)
			cur.AddedZones = append(cur.AddedZones, z)
			curOps += zoneCost
			continue
		}
		ensure(1)
		cur.AddedZones = append(cur.AddedZones, &tzpb.TimeZone{Id: z.GetId(), Name: z.GetName()})
		curOps++
		for _, leaf := range z.GetIntervals() {
			deferredAdded = append(deferredAdded, &tzpb.ChangeTimeZonesRequest_NewIntervalEntry{
				TimezoneId: z.GetId(),
				Value:      leaf,
			})
		}
	}

	// 6. Добавление новых интервалов (2 оп. каждый).
	for _, entry := range deferredAdded {
		ensure(2)
		cur.AddedIntervals = append(cur.AddedIntervals, entry)
		curOps += 2
	}
	for _, entry := range req.AddedIntervals {
		ensure(2)
		cur.AddedIntervals = append(cur.AddedIntervals, entry)
		curOps += 2
	}

	flush()
	return batches
}

func deltaCost(req *tzpb.ChangeTimeZonesRequest, actual map[string]*tzpb.TimeZone) int {
	ops := 2*len(req.RemovedIntervals) + len(req.ModifiedZones) + len(req.ModifiedIntervals) + 2*len(req.AddedIntervals)
	for _, id := range req.RemovedZones {
		ops++
		if z := actual[id]; z != nil {
			ops += 2 * len(z.GetIntervals())
		}
	}
	for _, z := range req.AddedZones {
		ops += 1 + 2*len(z.GetIntervals())
	}
	return ops
}

package ngp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	"configurator-backend/internal/problem"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Point — вершина многоугольника NGP в долях кадра.
type Point struct {
	X float64
	Y float64
}

// SimplePolygon — многоугольник NGP без типа protobuf.
type SimplePolygon struct {
	Points []Point
}

// UnitForm — форма дескриптора объекта по правам.
type UnitForm uint8

const (
	FormUnknown UnitForm = iota
	FormOpaque
	FormReadOnly
	FormFull
)

// Unit — объект NGP без типов protobuf и секретных свойств.
type Unit struct {
	Form        UnitForm
	UID         string
	Type        string
	DisplayName string
	DisplayID   string
	AccessPoint string
	Status      string
	Stripped    bool
	ConfigETag  string
	Properties  map[string]any
	Traits      map[string]any
	// SecretsSet — имена свойств-секретов ADR-018 с непустым значением; само значение не копируется (ADR-006).
	SecretsSet map[string]bool
	// Driver — параметры драйвера объекта (driver.go): только для схемы объекта камеры, в индекс не идут.
	Driver   []DriverParam
	Children []Unit
}

const (
	initialListUnitsPortion = 1000
	maxListUnitsIterations  = 3
	// listUnitsMessageTimeout ограничивает ожидание одного сообщения, а не всего потока.
	listUnitsMessageTimeout = 10 * time.Second
	maxReportedUnreadUIDs   = 5
)

// ListUnitsStream возвращает объекты, ненайденные и недоступные uid из ответа NGP.
// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:584-613 — не найденный и недоступный объект не являются ошибкой RPC.
// Порция и повторы следуют клиенту AxxonNext: 1000 → 100 → 10, только для недочитанных uid.
func (c *Conn) ListUnitsStream(ctx context.Context, uids []string, mask int32) ([]Unit, []string, []string, error) {
	client := configpb.NewConfigurationServiceClient(c.cc)
	return listUnitsWithRetry(ctx, uids, listUnitsByUID, func(callCtx context.Context, remaining []string, portion int32) (listUnitsReceiver, error) {
		return client.ListUnitsStream(callCtx, &configpb.ListUnitsStreamRequest{
			UnitUids: remaining, PortionSize: portion, DisplayMode: mask,
		})
	})
}

type listUnitsReceiver interface {
	Recv() (*configpb.ListUnitsResponse, error)
}

type listUnitsStreamOpener func(context.Context, []string, int32) (listUnitsReceiver, error)

type listUnitsMode uint8

const (
	listUnitsByUID listUnitsMode = iota
	listUnitsByAP
	listUnitsByAPComplete
)

func listUnitsWithRetry(ctx context.Context, identifiers []string, mode listUnitsMode, open listUnitsStreamOpener) ([]Unit, []string, []string, error) {
	requested := uniqueStrings(identifiers)
	remaining := requested
	// Р1-1, В-В5: NGP кладёт в not_found_objects не точку, а канонический uid её объекта; обратный словарь
	// сводит его к точке запроса, иначе точка остаётся в remaining на все круги.
	var canonical map[string]string
	if mode != listUnitsByUID {
		canonical = make(map[string]string, len(requested))
		for _, ap := range requested {
			if uid := AccessPointCanonicalUID(ap); uid != "" {
				canonical[uid] = ap
			}
		}
	}
	loaded := make(map[string]bool, len(requested))
	notFoundSet := map[string]bool{}
	unreachableSet := map[string]bool{}
	var units []Unit
	var notFound, unreachable []string
	var lastErr error
	var receivedResponse bool
	iteration := 0
	for iteration = 1; iteration <= maxListUnitsIterations; iteration++ {
		portion := int32(initialListUnitsPortion)
		for n := 1; n < iteration; n++ {
			portion /= 10
		}
		attemptCtx, cancel := context.WithCancel(ctx)
		stream, openErr := open(attemptCtx, remaining, portion)
		var read []Unit
		var attemptNotFound, attemptUnreachable []string
		if openErr == nil {
			read, attemptNotFound, attemptUnreachable, lastErr = collectListUnits(stream, listUnitsMessageTimeout)
		} else {
			lastErr = openErr
		}
		cancel()
		if ctx.Err() != nil {
			return nil, nil, nil, ToProblem(ctx.Err())
		}
		if terminalListUnitsError(lastErr) {
			return nil, nil, nil, ToProblem(lastErr)
		}
		units = append(units, read...)
		if mode == listUnitsByAPComplete {
			// Сохраняем полезную часть ответа, даже если поток оборвался.
			receivedResponse = receivedResponse || lastErr == nil || len(read)+len(attemptNotFound)+len(attemptUnreachable) > 0
			markLoadedAccessPoints(loaded, read)
		} else {
			for _, unit := range read {
				key := unit.UID
				if mode == listUnitsByAP {
					key = unit.AccessPoint
				}
				loaded[key] = true
			}
			if len(read) == len(remaining) {
				// ListUnits не добавляет посторонних верхних объектов; равенство чисел закрывает
				// и ответ с каноническим uid вместо альтернативного uid из запроса.
				for _, uid := range remaining {
					loaded[uid] = true
				}
			}
		}
		for _, uid := range attemptNotFound {
			if ap, ok := canonical[uid]; ok {
				uid = ap
			}
			if !notFoundSet[uid] {
				notFoundSet[uid] = true
				notFound = append(notFound, uid)
			}
		}
		for _, uid := range attemptUnreachable {
			unreachableSet[uid] = true
		}
		if mode != listUnitsByAPComplete {
			unreachable = appendUniqueStrings(unreachable, attemptUnreachable)
		}
		if len(requested) == 0 {
			if lastErr == nil {
				logListUnitsSuccess(iteration, len(units))
				return units, notFound, unreachable, nil
			}
		} else {
			remaining = make([]string, 0, len(requested))
			for _, uid := range requested {
				if !loaded[uid] && !notFoundSet[uid] {
					remaining = append(remaining, uid)
				}
			}
			if len(remaining) == 0 {
				logListUnitsSuccess(iteration, len(units))
				return units, notFound, unreachable, nil
			}
		}
		if iteration < maxListUnitsIterations {
			// Повтор только недоступных uid — штатный ход при остановленном узле: одно WARN даёт итог после
			// последнего круга, промежуточные круги — Debug (стенд О1: stand_o1_node_down.out.txt:34-36).
			level := slog.LevelWarn
			if lastErr == nil && allIn(remaining, unreachableSet) {
				level = slog.LevelDebug
			}
			slog.Log(ctx, level, "потоковое чтение объектов NGP не завершено, порция уменьшается",
				"iteration", iteration, "remaining", len(remaining), "next_portion", portion/10, "error", lastErr)
		}
	}
	if len(requested) == 0 {
		slog.Error("потоковое чтение корня NGP не завершено", "iterations", maxListUnitsIterations, "error", lastErr)
		return nil, nil, nil, listUnitsError(fmt.Sprintf("NGP не завершил потоковое чтение после %d итераций", maxListUnitsIterations), lastErr)
	}
	if mode == listUnitsByAPComplete && receivedResponse {
		slog.Warn("точки доступа NGP не прочитаны после уменьшения порции",
			"iterations", maxListUnitsIterations, "remaining", len(remaining), "error", lastErr)
		return units, notFound, remaining, nil
	}
	if allIn(remaining, unreachableSet) {
		slog.Warn("недоступные объекты NGP не прочитаны после уменьшения порции",
			"iterations", maxListUnitsIterations, "remaining", len(remaining))
		return units, notFound, unreachable, nil
	}
	shown := remaining
	if len(shown) > maxReportedUnreadUIDs {
		shown = shown[:maxReportedUnreadUIDs]
	}
	slog.Error("объекты NGP не дочитаны после уменьшения порции",
		"iterations", maxListUnitsIterations, "remaining", len(remaining), "uids", shown, "error", lastErr)
	message := fmt.Sprintf("NGP не вернул %d объектов после %d итераций; первые uid: %s",
		len(remaining), maxListUnitsIterations, strings.Join(shown, ", "))
	return units, notFound, unreachable, listUnitsError(message, lastErr)
}

func markLoadedAccessPoints(loaded map[string]bool, units []Unit) {
	for _, unit := range units {
		if unit.AccessPoint != "" {
			loaded[unit.AccessPoint] = true
		}
		markLoadedAccessPoints(loaded, unit.Children)
	}
}

// allIn сообщает, что список непуст и каждый его элемент есть в set.
func allIn(values []string, set map[string]bool) bool {
	if len(values) == 0 {
		return false
	}
	for _, value := range values {
		if !set[value] {
			return false
		}
	}
	return true
}

func logListUnitsSuccess(iteration, units int) {
	if iteration == 1 {
		slog.Debug("потоковое чтение объектов NGP завершено", "iterations", iteration, "units", units)
		return
	}
	slog.Info("потоковое чтение объектов NGP завершено", "iterations", iteration, "units", units)
}

func terminalListUnitsError(err error) bool {
	switch status.Code(err) {
	case codes.Unauthenticated, codes.PermissionDenied, codes.InvalidArgument, codes.NotFound:
		return true
	default:
		return false
	}
}

func listUnitsError(message string, lastErr error) error {
	cause := ToProblem(lastErr)
	if cause == nil {
		cause = problem.New(502, problem.CodeUpstreamUnavailable, "NGP не завершил потоковое чтение")
	}
	return fmt.Errorf("%s: %w", message, cause)
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func appendUniqueStrings(dst, values []string) []string {
	seen := make(map[string]bool, len(dst)+len(values))
	for _, value := range dst {
		seen[value] = true
	}
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			dst = append(dst, value)
		}
	}
	return dst
}

func collectListUnits(stream listUnitsReceiver, messageTimeout time.Duration) ([]Unit, []string, []string, error) {
	combined := &configpb.ListUnitsResponse{}
	for {
		type recvResult struct {
			resp *configpb.ListUnitsResponse
			err  error
		}
		received := make(chan recvResult, 1)
		go func() {
			resp, err := stream.Recv()
			received <- recvResult{resp: resp, err: err}
		}()
		timer := time.NewTimer(messageTimeout)
		var result recvResult
		select {
		case result = <-received:
			timer.Stop()
		case <-timer.C:
			units, notFound, unreachable, _ := convertListUnits(combined, nil)
			return units, notFound, unreachable, context.DeadlineExceeded
		}
		if errors.Is(result.err, io.EOF) {
			return convertListUnits(combined, nil)
		}
		if result.err != nil {
			units, notFound, unreachable, _ := convertListUnits(combined, nil)
			return units, notFound, unreachable, result.err
		}
		combined.Units = append(combined.Units, result.resp.GetUnits()...)
		combined.NotFoundObjects = append(combined.NotFoundObjects, result.resp.GetNotFoundObjects()...)
		combined.UnreachableObjects = append(combined.UnreachableObjects, result.resp.GetUnreachableObjects()...)
		if !result.resp.GetMoreData() {
			return convertListUnits(combined, nil)
		}
	}
}

// ListUnitsByAccessPointsStream читает видеоканалы потоковым RPC по точкам доступа DomainService (Camera.access_point).
// NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:422-424
// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:175-206 — без права FEATURE_ACCESS_DEVICES_SETUP точки в not_found_objects.
func (c *Conn) ListUnitsByAccessPointsStream(ctx context.Context, accessPoints []string, mask int32) ([]Unit, []string, []string, error) {
	return c.listUnitsByAccessPoints(ctx, accessPoints, mask, listUnitsByAP)
}

func (c *Conn) listUnitsByAccessPoints(ctx context.Context, accessPoints []string, mask int32, mode listUnitsMode) ([]Unit, []string, []string, error) {
	client := configpb.NewConfigurationServiceClient(c.cc)
	return listUnitsWithRetry(ctx, accessPoints, mode, func(callCtx context.Context, remaining []string, portion int32) (listUnitsReceiver, error) {
		return client.ListUnitsByAccessPointsStream(callCtx, &configpb.ListUnitsByAccessPointsStreamRequest{
			AccessPoints: remaining, PortionSize: portion, DisplayMode: mask,
		})
	})
}

// APResult — результат чтения по точкам доступа.
type APResult struct {
	Units                []Unit
	NotFound, Unresolved []string
}

// ListUnitsByAccessPointsComplete перечисляет в Unresolved точки, для которых NGP
// не вернул ни юнит, ни запись not_found.
func (c *Conn) ListUnitsByAccessPointsComplete(ctx context.Context, aps []string, mask int32) (APResult, error) {
	if len(aps) == 0 {
		return APResult{}, nil
	}
	units, notFound, unresolved, err := c.listUnitsByAccessPoints(ctx, aps, mask, listUnitsByAPComplete)
	if err != nil {
		return APResult{}, err
	}
	return APResult{Units: units, NotFound: notFound, Unresolved: unresolved}, nil
}

func convertListUnits(resp *configpb.ListUnitsResponse, err error) ([]Unit, []string, []string, error) {
	if err != nil {
		return nil, nil, nil, ToProblem(err)
	}
	units := make([]Unit, 0, len(resp.GetUnits()))
	for _, descriptor := range resp.GetUnits() {
		units = append(units, convertUnit(descriptor))
	}
	return units,
		append([]string(nil), resp.GetNotFoundObjects()...),
		append([]string(nil), resp.GetUnreachableObjects()...),
		nil
}

func unitForm(descriptor *configpb.UnitDescriptor) UnitForm {
	if descriptor == nil {
		return FormUnknown
	}
	properties := descriptor.GetProperties()
	// NGP: ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:2116 — makeUnitOpaque очищает эти поля.
	if len(properties) == 0 && len(descriptor.GetTraits()) == 0 && descriptor.GetDisplayName() == "" &&
		descriptor.GetStatus() == configpb.EUnitStatus_UNIT_STATUS_UNSPECIFIED {
		return FormOpaque
	}
	// Без свойств нельзя отличить полный дескриптор от неизменяемого.
	if len(properties) == 0 {
		return FormUnknown
	}
	for _, property := range properties {
		// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:609 — при полном доступе форма не ограничивается.
		if property != nil && !property.GetReadonly() {
			return FormFull
		}
	}
	// NGP: ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:2102 — makeUnitImmutable ставит readonly у всех свойств.
	return FormReadOnly
}

func convertUnit(descriptor *configpb.UnitDescriptor) Unit {
	unit := Unit{
		Form:        unitForm(descriptor),
		UID:         descriptor.GetUid(),
		Type:        descriptor.GetType(),
		DisplayName: descriptor.GetDisplayName(),
		DisplayID:   descriptor.GetDisplayId(),
		AccessPoint: descriptor.GetAccessPoint(),
		Status:      descriptor.GetStatus().String(),
		Stripped:    descriptor.GetStripped(),
		ConfigETag:  descriptor.GetConfigEtag(),
		Properties:  publicProperties(descriptor.GetProperties(), publicNames(descriptor.GetType())),
		Traits:      publicProperties(descriptor.GetTraits(), nil),
		SecretsSet:  secretsSet(descriptor.GetProperties()),
		Driver:      driverParams(descriptor.GetProperties(), publicNames(descriptor.GetType())),
	}
	for _, child := range descriptor.GetUnits() {
		unit.Children = append(unit.Children, convertUnit(child))
	}
	return unit
}

// AccessPointCanonicalUID переводит точку доступа в uid объекта, как это делает NGP перед чтением по точке
// (В-В5, Н-В1: docs/dev-notes/ngp-ответы-стенд-отказы.md:14-82): «<устройство>/SourceEndpoint.video:<k>:<n>» —
// «<устройство>/VideoChannel.<k>» (../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:1980-1993), точка хранилища
// «…/MultimediaStorage.<color>/MultimediaStorage» — uid хранилища без хвоста (ArchiveConfigurator.cpp:862-883).
// Точка другого вида — пустая строка: NGP её не переводит и возвращает как есть.
func AccessPointCanonicalUID(accessPoint string) string {
	if device, endpoint, ok := strings.Cut(accessPoint, "/SourceEndpoint.video:"); ok && device != "" {
		channel, _, ok := strings.Cut(endpoint, ":")
		if !ok || channel == "" || strings.Contains(channel, "/") {
			return ""
		}
		return device + "/VideoChannel." + channel
	}
	if storage, ok := strings.CutSuffix(accessPoint, "/MultimediaStorage"); ok && StorageColor(storage) != "" {
		return storage
	}
	return ""
}

package schedexec

import (
	"context"
	"strings"
	"time"

	"configurator-backend/internal/ngp"
)

// waitDeadlineKey — ключ срока запроса в контексте (WithWaitDeadline).
type waitDeadlineKey struct{}

// WithWaitDeadline кладёт в контекст срок, к которому путь запроса должен закончить ожидание
// appliedAt (ПП-1 приёмки 3.4). HTTP-слой ставит его от начала запроса: ожидание ревизии
// после Commit и ожидание исполнителя вместе не должны превысить общий бюджет ответа.
func WithWaitDeadline(ctx context.Context, deadline time.Time) context.Context {
	return context.WithValue(ctx, waitDeadlineKey{}, deadline)
}

func waitDeadline(ctx context.Context) (time.Time, bool) {
	deadline, ok := ctx.Value(waitDeadlineKey{}).(time.Time)
	return deadline, ok && !deadline.IsZero()
}

// Watch держит подписку на события NGP и будит сверку исполнителя, когда в SharedKV меняется
// входная запись (расписание, режимы, ручной режим, правило) или подписка переоткрыта.
// Так ведущий узнаёт о записи другого экземпляра сразу, а не через опрос Poll (ПП-1).
// Закрытую подписку Watch открывает заново через Poll, пока жив ctx; опрос Poll остаётся
// страховкой, если события не приходят.
func (e *Executor) Watch(ctx context.Context, open func(context.Context) (<-chan ngp.Event, error)) {
	pause := e.opts().Poll
	for ctx.Err() == nil {
		events, err := open(ctx)
		if err != nil {
			if ctx.Err() == nil {
				e.log().Warn("исполнитель расписаний: подписка на события не открыта", "error", err)
			}
		} else {
			e.consume(ctx, events)
		}
		timer := time.NewTimer(pause)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (e *Executor) consume(ctx context.Context, events <-chan ngp.Event) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			if ev.Kind == ngp.KindResync || isInputEvent(ev) {
				e.Notify()
			}
		}
	}
}

// isInputEvent — событие SharedKV о входной записи исполнителя. Имя события — путь пакета
// roles/<префикс>/<ключ SharedKV>; ключ — последний сегмент, «/» в нём экранирован (ngp.EncodeKVKey).
func isInputEvent(ev ngp.Event) bool {
	if ev.Source != ngp.SourceShared {
		return false
	}
	stored := ev.Name[strings.LastIndexByte(ev.Name, '/')+1:]
	key, ok := ngp.DecodeKVKey(stored)
	return ok && isInputKey(key)
}

// WaitDeadlineOf возвращает срок запроса из WithWaitDeadline; нулевое время — срока нет.
func WaitDeadlineOf(ctx context.Context) time.Time {
	deadline, _ := waitDeadline(ctx)
	return deadline
}

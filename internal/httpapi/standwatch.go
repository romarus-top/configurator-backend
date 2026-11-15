package httpapi

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// StandWatch следит за поколением стенда З-2 (план 0.3, раздел 3.7). Поколение поднимает
// /test/reset в поддельном NGP; экземпляр, увидевший новое поколение, шлёт своим потокам
// test.reset (OnChange). Первое удачное чтение — опора, а не смена. Смена — только рост поколения:
// Run и проверка после /test/reset идут параллельно, и прочитанное раньше меньшее поколение
// не должно дать второй test.reset.
type StandWatch struct {
	Stand    StandStateReader
	OnChange func(generation uint64)

	mu   sync.Mutex
	seen bool
	last uint64
}

// Check читает поколение один раз. Ошибка чтения пропускается: следующая проверка повторит.
func (w *StandWatch) Check(ctx context.Context) {
	state, err := w.Stand.State(ctx)
	if err != nil {
		slog.Debug("состояние стенда не прочитано", "error", err)
		return
	}
	w.mu.Lock()
	changed := w.seen && state.Generation > w.last
	if !w.seen || changed {
		w.seen = true
		w.last = state.Generation
	}
	w.mu.Unlock()
	if changed && w.OnChange != nil {
		w.OnChange(state.Generation)
	}
}

// Run проверяет поколение каждые interval до отмены ctx: так test.reset доходит и до экземпляра,
// на который /test/reset не пришёл.
func (w *StandWatch) Run(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		w.Check(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

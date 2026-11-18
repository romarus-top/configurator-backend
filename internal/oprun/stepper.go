// Пакет oprun исполняет групповые операции: аренда, перехват, опрос ops/, протокол шага (ADR-009, ADR-010).
package oprun

import (
	"context"
	"time"

	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/oprec"
)

// Stepper — граница между исполнителем (L1, этот пакет) и шагами (X1, internal/opstep).
// Runner владеет арендой, отметкой intent, holds и записью итога (oprec.Step); Stepper —
// вызовами NGP и перечитыванием объекта. Stepper не пишет запись операции.
type Stepper interface {
	// Prepare вызывается до отметки intent. Final != nil — итог без вызова NGP
	// (например, SERVER_OFFLINE по состоянию узла в индексе, ADR-010 п. 6). Before — снимок
	// для intent (uid детей AVDetector канала у createUnit, ADR-010 п. 1).
	Prepare(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item) (Prepared, error)
	// Exec отправляет вызов NGP с контекстом, срок которого задал Runner
	// (min(сейчас + C, deadline − S), ADR-010 п. 2), и перечитывает объект (ADR-008, шаг 8).
	Exec(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, p Prepared) StepResult
	// Resolve разбирает неразобранный intent по таблице ADR-010 п. 5.
	Resolve(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, intent oprec.Intent, now time.Time) StepResult
}

// Prepared — итог Stepper.Prepare.
type Prepared struct {
	Final  *StepResult
	Before []string
}

// StepResult — итог шага для Runner.
type StepResult struct {
	// Item — шаг с итогом: State, Code, Params, Version, CreatedID, Undo.
	Item oprec.Item
	// Unit — запись объекта для oprec.Step (не больше одного объекта, ADR-010 «Д»).
	Unit map[string]oprec.UnitUpdate
	// Set и Remove — дополнительные изменения SharedKV тем же Commit, что итог шага.
	Set    []ngp.KVRecord
	Remove []string
	// Refresh пересобирает Set и Remove по свежим записям, когда Commit итога получил EConflict
	// из-за другого писателя (наблюдатель индекса). nil — Set не зависит от прочитанных ревизий.
	Refresh func(ctx context.Context) ([]ngp.KVRecord, []string, error)
	// Unknown — исход неизвестен: Runner держит holds[uid] не меньше intent.at + Q и зовёт Resolve.
	Unknown bool
	// WaitUntil — итога ещё нет: Runner продлевает аренду, не начинает следующий шаг
	// и зовёт Resolve не раньше этого момента (ADR-010 п. 5, строки «ждать до intent.at + Q»).
	WaitUntil time.Time
	// Hold — окончательный итог, но объект остаётся в holds до своего срока: шаг разобран
	// из неизвестного исхода и итог не «после» (ADR-010 п. 5, столбец «Удержание»).
	// Без Hold Runner снимает holds[uid] тем же Commit, что пишет итог.
	Hold bool
	// Reexec — Resolve после intent.at + Q увидел «до»: Runner пишет новый intent
	// (пп. 1–2, новый holds от нового at) и вызывает Exec заново. Item и Unit не используются.
	Reexec bool
}

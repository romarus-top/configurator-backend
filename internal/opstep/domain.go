package opstep

import (
	"context"
	"errors"
	"strings"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
	"configurator-backend/internal/unitver"
)

// execDomainPatch переименовывает домен: ChangeConfig.changed с display_name (план 3.1, раздел 3.4;
// ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:145-193). Имя проверено unitpatch.Validate.
// Откат и повтор пишут имя из Undo, как шаг patch хранилища (edge.go).
func (s *Stepper) execDomainPatch(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item) oprun.StepResult {
	spec, err := parsePatch(item)
	if err != nil {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	recs, err := unitver.New(unitver.Options{}).ReadKeys(ctx, conn, []string{item.TargetID})
	if err != nil {
		return unknownResult(item)
	}
	rec := recs[item.TargetID]
	current, err := readDomainName(ctx, conn)
	if err != nil {
		return unknownResult(item)
	}
	before := map[string]any{"name": current}
	var after map[string]any
	switch {
	case op.RevertOf != nil:
		// Имя сменили после операции — отмена не перетирает чужую правку.
		if done := decodeFields(item.Undo.After); done["name"] != current {
			return failResult(item, "VERSION_MISMATCH", nil)
		}
		after = decodeFields(item.Undo.Before)
	case op.RedoOf != nil:
		after = decodeFields(item.Undo.After)
	default:
		if spec.Name == nil {
			return finishEdge(item, rec, rec.Props, true, false)
		}
		// Шаг хранит тело запроса как есть: обрезает имя сам, как unitpatch.Validate.
		after = map[string]any{"name": strings.TrimSpace(*spec.Name)}
		item.Undo.Before = rawJSON(before)
		item.Undo.After = rawJSON(after)
	}
	name, _ := after["name"].(string)
	if name == "" || name == current {
		// Пустое имя NGP пропускает без изменения (стенд-3.1-пробы.md, раздел 7) — до сюда оно не доходит:
		// Validate отвечает NAME_REQUIRED. Совпадение — правка без записи и без новой версии.
		return finishEdge(item, rec, rec.Props, true, false)
	}
	if _, err := conn.SetDomainDisplayName(ctx, name); err != nil {
		return unknownResult(item)
	}
	return finishEdge(item, rec, rec.Props, true, true)
}

// resolveDomainPatch разбирает неизвестный исход: имя NGP равно желаемому — шаг выполнен, прежнему — повтор
// после ожидания, иному — имя сменил кто-то другой.
func (s *Stepper) resolveDomainPatch(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, now, waitUntil time.Time) oprun.StepResult {
	current, err := readDomainName(ctx, conn)
	if err != nil {
		if now.Before(waitUntil) {
			return waitResult(item, waitUntil)
		}
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
	}
	after, before := decodeFields(item.Undo.After), decodeFields(item.Undo.Before)
	if op.RevertOf != nil {
		after, before = before, after
	}
	switch current {
	case after["name"]:
		result := okResult(item)
		result.Unit = unitRelease(ctx, conn, item.TargetID, true)
		return result
	case before["name"]:
		if now.Before(waitUntil) {
			return waitResult(item, waitUntil)
		}
		return reexecResult()
	default:
		return failResult(item, "VERSION_MISMATCH", nil)
	}
}

// readDomainName читает display_name домена из корня NGP (как index.Load, internal/index/load.go:516).
func readDomainName(ctx context.Context, conn *ngp.Conn) (string, error) {
	units, _, _, err := conn.ListUnitsStream(ctx, []string{"root"}, 0)
	if err != nil {
		return "", err
	}
	for _, root := range units {
		for _, child := range root.Children {
			if child.Type == "Domain" {
				return child.DisplayName, nil
			}
		}
	}
	return "", errors.New("домен не найден в корне NGP")
}

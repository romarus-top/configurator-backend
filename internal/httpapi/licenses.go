package httpapi

import (
	"context"
	"errors"
	"net/http"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

// licenseReader — чтение лицензий NGP для listLicenses; *ngp.Conn реализует интерфейс.
type licenseReader interface {
	EnumerateNodes(ctx context.Context) ([]ngp.NodeInfo, error)
	GlobalRestrictions(ctx context.Context) ([]ngp.LicenseCount, error)
	NodeRestrictions(ctx context.Context, nodes []string) ([]ngp.NodeRestrictions, error)
}

// licenseKindOf — feature NGP → код контракта. Подтверждено стендом только DeviceIpint:
// число строк acquired совпало с включёнными камерами узлов (docs/dev-notes/стенд-3.1-пробы.md, раздел 5).
// Незнакомый feature идёт кодом как есть (план 3.1, раздел 3.3).
var licenseKindOf = map[string]string{
	"DeviceIpint": "cameras",
}

// licenseLabels — подписи кодов контракта; тексты — как в наборе demo (../consolem/api/fixtures/demo.json, раздел licenses).
var licenseLabels = map[string]string{
	"cameras":        "Камеры",
	"acfa":           "СКУД",
	"faceSearch":     "Поиск по лицам",
	"lpr":            "Распознавание номеров",
	"videoAnalytics": "Видеоаналитика",
	"privacyMasking": "Маскирование по людям",
	"tagTrackPro":    "Tag&Track Pro",
}

type licenseItem struct {
	Kind  string         `json:"kind"`
	Used  int64          `json:"used"`
	Total *int64         `json:"total"`
	Label map[string]any `json:"label"`
}

// listLicenses — GET /licenses (план 3.1, раздел 3.3; П-31-2). В NGP один домен на подключение, поэтому
// без domainId и с domainId текущего домена ответ один; owners и ownersTotal не отдаются.
// total — count из GetGlobalRestrictions, used — сумма acquired по узлам домена: узловые total на стенде
// пусты (стенд-3.1-пробы.md, раздел 5). Отказ узла (rpc_failure) ответ не роняет — узел не считается.
func listLicenses(reader licenseReader, sessions Sessions, source IndexSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		domainID := r.URL.Query().Get("domainId")
		var items []licenseItem
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			if domainID != "" {
				idx, err := source.Index(ctx, session)
				if err != nil {
					return err
				}
				if entry, err := idx.Get(domainID); err != nil || entry.Kind != "domain" {
					return problem.New(http.StatusNotFound, problem.CodeNotFound, "Домен не найден")
				}
			}
			var err error
			items, err = readLicenses(ctx, reader)
			return err
		})
		if err != nil {
			var p *problem.Problem
			if errors.As(err, &p) {
				problem.Write(w, p)
			} else {
				problem.Write(w, ngp.ToProblem(err))
			}
			return
		}
		writeHandlerJSON(w, map[string]any{"items": items})
	})
}

func readLicenses(ctx context.Context, reader licenseReader) ([]licenseItem, error) {
	nodes, err := reader.EnumerateNodes(ctx)
	if err != nil {
		return nil, err
	}
	var members []string
	for _, node := range nodes {
		if node.Allocated {
			members = append(members, node.Name)
		}
	}
	global, err := reader.GlobalRestrictions(ctx)
	if err != nil {
		return nil, err
	}
	used := map[string]int64{}
	if len(members) > 0 {
		perNode, err := reader.NodeRestrictions(ctx, members)
		if err != nil {
			return nil, err
		}
		for _, node := range perNode {
			if node.Failure != nil {
				continue
			}
			for _, lease := range node.Acquired {
				used[licenseKind(lease.Feature)] += int64(lease.Count)
			}
		}
	}
	// Порядок строк — как в GetGlobalRestrictions. Функция без count (0) и без занятых —
	// её нет в ключе: на стенде таких 101 строка из ~100 видов (stand_p31_lic.out.txt:19), строка «0 из 0» — шум.
	totals := map[string]int64{}
	var order []string
	for _, constraint := range global {
		kind := licenseKind(constraint.Feature)
		if _, seen := totals[kind]; !seen {
			order = append(order, kind)
		}
		totals[kind] += int64(constraint.Count)
	}
	for kind := range used {
		if _, seen := totals[kind]; !seen {
			order = append(order, kind)
			totals[kind] = 0
		}
	}
	items := []licenseItem{}
	for _, kind := range order {
		if totals[kind] == 0 && used[kind] == 0 {
			continue
		}
		total := totals[kind]
		items = append(items, licenseItem{Kind: kind, Used: used[kind], Total: &total, Label: licenseLabel(kind)})
	}
	return items, nil
}

func licenseKind(feature string) string {
	if kind, ok := licenseKindOf[feature]; ok {
		return kind
	}
	return feature
}

func licenseLabel(kind string) map[string]any {
	text, ok := licenseLabels[kind]
	if !ok {
		text = kind
	}
	return map[string]any{"key": "license." + kind, "text": text, "lang": "ru"}
}

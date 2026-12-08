package ngp

import (
	"context"

	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
)

// Macro — MacroConfig NGP без перевода полей в модель контракта.
type Macro struct {
	*logicpb.MacroConfig
}

// ListMacros читает все FULL-страницы локального снимка общего пакета.
// NGP: ../ngp.axxon/BL/NativeBL/LogicService.cpp:511-524 — fanout по узлам не нужен.
func (c *Conn) ListMacros(ctx context.Context) ([]Macro, error) {
	client := logicpb.NewLogicServiceClient(c.cc)
	var result []Macro
	pageToken := ""
	for {
		resp, err := client.ListMacros(ctx, &logicpb.ListMacrosRequest{
			View: logicpb.ListMacrosRequest_VIEW_MODE_FULL, PageToken: pageToken,
		})
		if err != nil {
			return nil, ToProblem(err)
		}
		for _, macro := range resp.GetItems() {
			result = append(result, Macro{MacroConfig: macro})
		}
		pageToken = resp.GetNextPageToken()
		if pageToken == "" {
			return result, nil
		}
	}
}

// BatchGetMacros возвращает найденные макросы и исходные id из not_found_macros.
func (c *Conn) BatchGetMacros(ctx context.Context, ids []string) (found []Macro, notFound []string, err error) {
	resp, err := logicpb.NewLogicServiceClient(c.cc).BatchGetMacros(ctx, &logicpb.BatchGetMacrosRequest{MacrosIds: ids})
	if err != nil {
		return nil, nil, ToProblem(err)
	}
	found = make([]Macro, 0, len(resp.GetItems()))
	for _, macro := range resp.GetItems() {
		found = append(found, Macro{MacroConfig: macro})
	}
	return found, append([]string(nil), resp.GetNotFoundMacros()...), nil
}

// ChangeMacros передаёт добавление, слияние и удаление без преобразования MacroConfig.
func (c *Conn) ChangeMacros(ctx context.Context, added, modified []Macro, removed []string) error {
	if len(added) == 0 && len(modified) == 0 && len(removed) == 0 {
		return nil
	}
	req := &logicpb.ChangeMacrosRequest{RemovedMacros: append([]string(nil), removed...)}
	for _, macro := range added {
		req.AddedMacros = append(req.AddedMacros, macro.MacroConfig)
	}
	for _, macro := range modified {
		req.ModifiedMacros = append(req.ModifiedMacros, macro.MacroConfig)
	}
	_, err := logicpb.NewLogicServiceClient(c.cc).ChangeMacros(ctx, req)
	if err != nil {
		return ToProblem(err)
	}
	return nil
}

// LaunchMacro передаёт ручной запуск; пустой ответ NGP не превращается в итог действий.
func (c *Conn) LaunchMacro(ctx context.Context, id string) error {
	_, err := logicpb.NewLogicServiceClient(c.cc).LaunchMacro(ctx, &logicpb.LaunchMacroRequest{MacroId: id})
	if err != nil {
		return ToProblem(err)
	}
	return nil
}

package fakengp

import (
	"context"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
)

const rootUID = "root"

// ListUnits с пустым списком возвращает корень root. Остальные uid в 0.0 — «не найдено».
func (s *Server) ListUnits(_ context.Context, req *configpb.ListUnitsRequest) (*configpb.ListUnitsResponse, error) {
	uids := req.GetUnitUids()
	if len(uids) == 0 {
		// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:557-558
		uids = []string{rootUID}
	}
	s.mu.Lock()
	st := s.store
	s.mu.Unlock()
	resp := &configpb.ListUnitsResponse{}
	seen := map[string]bool{} // повтор uid в ответе не нужен: NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:1756
	for _, uid := range uids {
		if seen[uid] {
			continue
		}
		seen[uid] = true
		if uid == rootUID {
			resp.Units = append(resp.Units, s.rootUnit(st))
			continue
		}
		if u := s.lookup(st, uid); u != nil {
			resp.Units = append(resp.Units, u)
			continue
		}
		// Н-5: статус gRPC остаётся OK, неизвестный uid уходит в not_found_objects.
		// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:609-613
		// Виды набора без ответа в Н-1 (потоки, детекторы, архивы, папки и т. д.) не загружаются.
		resp.NotFoundObjects = append(resp.NotFoundObjects, uid)
	}
	return resp, nil
}

// rootUnit собирает root → домен → узлы. Маска display_mode на корень не действует (Н-1).
func (s *Server) rootUnit(st *Store) *configpb.UnitDescriptor {
	// NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:81-98 (поля корня)
	root := &configpb.UnitDescriptor{Uid: rootUID, DisplayId: rootUID, Type: rootUID}

	// NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:208-239 (домен и узлы)
	name := s.opts.DomainName
	if st != nil && st.Domain != "" {
		name = st.Domain
	}
	dom := &configpb.UnitDescriptor{
		Type:        "Domain", // NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:26
		DisplayId:   name,
		Uid:         "domains/" + name,
		DisplayName: name,
		Status:      configpb.EUnitStatus_UNIT_STATUS_ACTIVE,
		// UNVERIFIED: тип свойства display_name — "string"; в C++ его даёт addStringPropLocalized, тело не читали.
		Properties: []*configpb.PropertyDescriptor{{
			Id:    "display_name",
			Type:  "string",
			Value: &configpb.PropertyDescriptor_ValueString{ValueString: name},
		}},
	}
	if st != nil {
		// Узлы набора хранятся под uid набора как есть (ADR-015).
		for _, u := range st.Units {
			if u.Kind == "server" {
				dom.Units = append(dom.Units, nodeUnit(u.UID, u.Name, true))
			}
		}
	} else {
		for _, n := range s.opts.Nodes {
			dom.Units = append(dom.Units, &configpb.UnitDescriptor{
				Type:        "Node", // NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:27
				DisplayId:   n,
				Uid:         "hosts/" + n,
				DisplayName: n,
				Status:      configpb.EUnitStatus_UNIT_STATUS_ACTIVE,
				Stripped:    true,
			})
		}
	}
	root.Units = []*configpb.UnitDescriptor{dom}
	return root
}

// lookup отдаёт объект набора под его uid или узел hosts/<имя> (Н-1, П0-13).
func (s *Server) lookup(st *Store, uid string) *configpb.UnitDescriptor {
	if st == nil {
		for _, n := range s.opts.Nodes {
			if uid == "hosts/"+n {
				return nodeUnit(uid, n, false)
			}
		}
		return nil
	}
	u, ok := st.byUID[uid]
	if !ok {
		return nil
	}
	switch u.Kind {
	case "server":
		// Запрос узла: статус всегда ACTIVE, дети — укороченные описания.
		// NGP: ../ngp.axxon/BL/NativeBL/NodesConfigurator.cpp:130-135, :151-251
		n := nodeUnit(u.UID, u.Name, false)
		for _, c := range st.byServer[u.UID] {
			cu := cameraUnit(c)
			cu.Stripped = true
			n.Units = append(n.Units, cu)
		}
		return n
	case "camera":
		return cameraUnit(u)
	}
	return nil
}

// nodeUnit — узел. NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:228-239
func nodeUnit(uid, name string, stripped bool) *configpb.UnitDescriptor {
	return &configpb.UnitDescriptor{
		Type:        "Node", // NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:27
		DisplayId:   name,
		Uid:         uid,
		DisplayName: name,
		Status:      configpb.EUnitStatus_UNIT_STATUS_ACTIVE,
		Stripped:    stripped,
	}
}

// cameraUnit — камера. NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:2450-2496
func cameraUnit(c Unit) *configpb.UnitDescriptor {
	status := configpb.EUnitStatus_UNIT_STATUS_ACTIVE
	if en, ok := c.Props["enabled"].(bool); ok && !en {
		status = configpb.EUnitStatus_UNIT_STATUS_INACTIVE
	}
	id, _ := c.Props["identifier"].(string)
	return &configpb.UnitDescriptor{
		Type:        "DeviceIpint",
		DisplayId:   id,
		Uid:         c.UID, // как в наборе (ADR-015), а не hosts/<узел>/DeviceIpint.<номер>
		DisplayName: c.Name,
		Status:      status,
	}
}

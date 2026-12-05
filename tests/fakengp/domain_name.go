package fakengp

import (
	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

// changeDomainDisplayNameLocked вызывается под s.mu.
// NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:145-193 — display_name сохраняется без
// проверки длины и пробелов, пустое значение пропускается.
// Стенд: docs/dev-notes/работа/stand_p31_name.out.txt:9-41 — два SharedConfigChangedEvent
// DOMAIN/COMMON.CFG на непустую правку и ни одного на пустую.
func (s *Server) changeDomainDisplayNameLocked(unit *configpb.Unit) bool {
	if unit.GetType() != "Domain" || s.store == nil {
		return false
	}
	_, domainUID := s.domainNames(s.store)
	if unit.GetUid() != domainUID {
		return false
	}
	name := changeStringProperty(unit, "display_name")
	if name == "" {
		return true
	}
	s.store.DomainDisplayName = name
	for i := 0; i < 2; i++ {
		s.PublishEvent(newSharedConfigChangedEvent(
			"DOMAIN/COMMON.CFG", eventspb.SharedConfigChangedEvent_CHANGED, s.store.nextETag("DOMAIN/COMMON.CFG"),
		))
	}
	return true
}

package fakengp

import (
	"encoding/json"
	"net/http"
	"time"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

func (s *Server) registerVisibilityControls(mux *http.ServeMux) {
	// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:1933-1938, :1974-2009 — отказ узла в порции.
	mux.HandleFunc("POST /control/ap-stream", func(w http.ResponseWriter, r *http.Request) {
		var fault apStreamFault
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&fault); err != nil ||
			fault.UnreachablePortion < 0 || fault.BreakAfterPortion < 0 {
			http.Error(w, "порция должна быть неотрицательным числом", http.StatusBadRequest)
			return
		}
		s.control.mu.Lock()
		s.control.apStream = fault
		s.control.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	// NGP: ../ngp.axxon/BL/NativeBL/ConfigSnapshot.cpp:169-219 — загрузка ACL следует за фиксацией пакета.
	mux.HandleFunc("POST /control/acl-delay", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Millis *int64 `json:"millis"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil ||
			body.Millis == nil || *body.Millis < 0 || *body.Millis > int64((1<<63-1)/time.Millisecond) {
			http.Error(w, "нужна неотрицательная задержка в миллисекундах", http.StatusBadRequest)
			return
		}
		s.control.mu.Lock()
		s.control.aclDelay = time.Duration(*body.Millis) * time.Millisecond
		s.control.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	// NGP: ../ngp.axxon/Notification/CommonNotificationCpp/include/CommonNotificationCpp/GenericEventSenderJob.h:222-239 — потеря пакета.
	mux.HandleFunc("POST /control/events/drop-next", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Type eventspb.EEventType `json:"type"`
		}
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body)
		if _, known := eventspb.EEventType_name[int32(body.Type)]; err != nil || !known || body.Type <= 0 {
			http.Error(w, "нужен номер типа события NGP", http.StatusBadRequest)
			return
		}
		s.notifier.dropNext(body.Type)
		w.WriteHeader(http.StatusNoContent)
	})
}

package httpapi

import (
	"encoding/json"
	"github.com/FrontEnd07/pos-local-agent/agent/internal/store"
	"net/http"
)

func (s *Server) currentShift(w http.ResponseWriter, r *http.Request) {
	id, err := s.store.CurrentShift(r.Context())
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"shift_uuid": id})
}
func (s *Server) operation(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var op store.Operation
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&op); err != nil {
		writeError(w, 400, "invalid operation")
		return
	}
	if err := s.store.AppendOperation(r.Context(), op); err != nil {
		writeError(w, 409, err.Error())
		return
	}
	s.trigger()
	writeJSON(w, 200, map[string]any{"event_uuid": op.ID, "durably_saved": true})
}

// This endpoint records local transitions only. Server reconciliation must
// acknowledge the event before its pending state can be cleared.
func (s *Server) shiftEvent(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var event struct {
		EventID string          `json:"event_uuid"`
		ShiftID string          `json:"shift_uuid"`
		Kind    string          `json:"kind"`
		Payload json.RawMessage `json:"payload"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&event); err != nil || len(event.Payload) == 0 {
		writeError(w, 400, "invalid shift event")
		return
	}
	if err := s.store.RecordShiftEvent(r.Context(), event.EventID, event.ShiftID, event.Kind, event.Payload); err != nil {
		if err == store.ErrPayloadConflict {
			writeError(w, 409, err.Error())
		} else {
			writeError(w, 400, err.Error())
		}
		return
	}
	writeJSON(w, 200, map[string]any{"event_uuid": event.EventID, "durably_saved": true, "synced": false})
}

package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/audiolibrelab/jamcapture/internal/service"
)

// handleBackingLink adds a backing track from a link
// (/api/backingtracks/link): POST {"url"} starts the download, GET follows
// it, DELETE cancels it.
func (s *Server) handleBackingLink(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	fail := func(code int, text string) {
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(GenericResponse{Error: text})
	}
	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(s.service.BackingLinkStatus())
	case http.MethodPost:
		var req struct {
			URL string `json:"url"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
			fail(http.StatusBadRequest, "Invalid request body")
			return
		}
		// Not the context of the request, which ends with this answer.
		err := s.service.AddBackingtrackFromLink(s.ctx, req.URL)
		if errors.Is(err, service.ErrLinkBusy) || errors.Is(err, service.ErrLinkSession) {
			fail(http.StatusConflict, err.Error())
			return
		}
		if err != nil {
			fail(http.StatusBadRequest, err.Error())
			return
		}
		w.WriteHeader(http.StatusAccepted)
		json.NewEncoder(w).Encode(GenericResponse{Success: true})
	case http.MethodDelete:
		s.service.CancelBackingLink()
		json.NewEncoder(w).Encode(GenericResponse{Success: true})
	default:
		fail(http.StatusMethodNotAllowed, "Method not allowed")
	}
}

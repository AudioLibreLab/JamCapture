package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/audiolibrelab/jamcapture/internal/service"
)

// handleBackingFile adds a file chosen on the page to the backing tracks
// (POST /api/backingtracks/file?name=song.mp3, the file as the body).
func (s *Server) handleBackingFile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	fail := func(code int, text string) {
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(GenericResponse{Error: text})
	}
	if r.Method != http.MethodPost {
		fail(http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	file, err := s.service.AddBackingtrackFile(r.Context(), r.Body, r.URL.Query().Get("name"))
	if errors.Is(err, service.ErrLinkSession) {
		fail(http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		fail(http.StatusBadRequest, err.Error())
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"success": true, "file": file})
}

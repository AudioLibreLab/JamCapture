package server

import (
	"encoding/json"
	"net/http"
)

// handleRecordings lists the songs and their takes, newest first.
func (s *Server) handleRecordings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(GenericResponse{Success: false, Error: "Method not allowed"})
		return
	}
	recordings, err := s.service.ListRecordings()
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(GenericResponse{Success: false, Error: "Cannot read the recordings: " + err.Error()})
		return
	}
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "recordings": recordings})
}

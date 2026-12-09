package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/service"
)

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// handleBackingSources lists the backing apps (GET /api/backing-sources).
func (s *Server) handleBackingSources(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	list, err := s.service.ListBackingSources()
	if err != nil {
		s.sendErrorResponse(w, http.StatusInternalServerError, err.Error(), "operation", "backing_sources")
		return
	}
	writeJSON(w, map[string]interface{}{"success": true, "sources": list})
}

// handlePlayingSources lists the apps with audio outputs now (GET /api/sources/playing).
func (s *Server) handlePlayingSources(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	list, err := s.service.ListPlayingSources()
	if err != nil {
		s.sendErrorResponse(w, http.StatusInternalServerError, err.Error(), "operation", "playing_sources")
		return
	}
	writeJSON(w, map[string]interface{}{"success": true, "sources": list})
}

// handleBackingSourceToggle ticks or unticks a backing app
// (POST /api/backing-sources/toggle, id, enabled).
func (s *Server) handleBackingSourceToggle(w http.ResponseWriter, r *http.Request) {
	if !s.parsePost(w, r) {
		return
	}
	id := r.FormValue("id")
	err := s.service.SetBackingSourceEnabled(id, r.FormValue("enabled") == "true")
	s.answerConfigWrite(w, err, "backing_source_toggle")
}

// handleAddSource adds an app as backing source or instrument
// (POST /api/sources/add, name, role, match, add_to_profile).
func (s *Server) handleAddSource(w http.ResponseWriter, r *http.Request) {
	if !s.parsePost(w, r) {
		return
	}
	profile := ""
	if r.FormValue("add_to_profile") == "true" {
		profile = s.currentProfile()
	}
	err := s.service.AddSource(r.FormValue("name"), r.FormValue("role"), r.FormValue("match"), profile)
	s.answerConfigWrite(w, err, "add_source")
}

func (s *Server) parsePost(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	if err := r.ParseForm(); err != nil {
		s.sendErrorResponse(w, http.StatusBadRequest, "Failed to parse form", "operation", "sources")
		return false
	}
	return true
}

// answerConfigWrite answers a configuration write: 409 during a session,
// 400 on a refused change; on success the server's view of the active
// profile is reloaded.
func (s *Server) answerConfigWrite(w http.ResponseWriter, err error, op string) {
	switch {
	case errors.Is(err, service.ErrSessionActive):
		s.sendErrorResponse(w, http.StatusConflict, err.Error(), "operation", op)
		return
	case err != nil:
		s.sendErrorResponse(w, http.StatusBadRequest, err.Error(), "operation", op)
		return
	}
	profile := s.currentProfile()
	if cfg, err := config.LoadWithProfile(s.configFile, profile); err == nil {
		s.setProfile(cfg, profile)
	} else {
		slog.Warn("Cannot reload the profile after a config change", "profile", profile, "error", err)
	}
	writeJSON(w, map[string]interface{}{"success": true})
}

package server

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"

	"github.com/audiolibrelab/jamcapture/internal/config"
)

// language is the one of the pages: chosen in Settings, else the one of the
// computer.
func (s *Server) language() string {
	if chosen := config.ReadLanguage(s.configFile); chosen != "" {
		return chosen
	}
	return config.SystemLanguage(os.Getenv)
}

// page returns a page of the web UI that says its language: i18n.js shows it so.
func (s *Server) page(name string) ([]byte, error) {
	content, err := readWebPage(name)
	if err != nil {
		return nil, err
	}
	return bytes.Replace(content, []byte(`<html lang="en">`), []byte(`<html lang="`+s.language()+`">`), 1), nil
}

// handleLanguage tells the language of the pages, or saves the one chosen in
// Settings (empty: the one of the computer).
func (s *Server) handleLanguage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		if err := config.SetLanguage(s.configFile, r.FormValue("language")); err != nil {
			slog.Error("Cannot save the language", "error", err)
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(GenericResponse{Success: false, Error: "Cannot save the language: " + err.Error()})
			return
		}
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(GenericResponse{Success: false, Error: "Method not allowed"})
		return
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":   true,
		"language":  config.ReadLanguage(s.configFile),
		"system":    config.SystemLanguage(os.Getenv),
		"languages": config.Languages,
	})
}

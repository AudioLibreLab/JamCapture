package server

import (
	"encoding/json"
	"errors"
	"github.com/audiolibrelab/jamcapture/internal/service"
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

// maxJSON is far more than any request of the web UI.
const maxJSON = 64 << 10

// decodeJSON reads the JSON body of a request, refusing one too big.
func decodeJSON(w http.ResponseWriter, r *http.Request, into any) error {
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSON)).Decode(into)
}

// trashRequest names the recording or backing track to move to the trash.
type trashRequest struct {
	Name string `json:"name"`
}

// decodeTrashRequest reads a POST body {"name": ...}, or answers the error.
func decodeTrashRequest(w http.ResponseWriter, r *http.Request) (string, bool) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(GenericResponse{Success: false, Error: "Method not allowed"})
		return "", false
	}
	var req trashRequest
	if err := decodeJSON(w, r, &req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{Success: false, Error: "Invalid request body"})
		return "", false
	}
	return req.Name, true
}

// handleDeleteRecording moves a song (with its takes) or a take to the
// trash folder of the output directory. There is no undo in the UI.
func (s *Server) handleDeleteRecording(w http.ResponseWriter, r *http.Request) {
	name, ok := decodeTrashRequest(w, r)
	if !ok {
		return
	}
	files, err := s.service.TrashRecording(name)
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, service.ErrSongInSession) || errors.Is(err, service.ErrSongMixing) {
			code = http.StatusConflict
		}
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(GenericResponse{Success: false, Error: err.Error()})
		return
	}
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "files": files})
}

// handleTrashBackingtrack moves a backing track to the trash folder of the
// backing track library.
func (s *Server) handleTrashBackingtrack(w http.ResponseWriter, r *http.Request) {
	name, ok := decodeTrashRequest(w, r)
	if !ok {
		return
	}
	path, err := s.service.TrashBackingtrack(name)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{Success: false, Error: err.Error()})
		return
	}
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "files": []string{path}})
}

// handleRenameRecording renames a song, with its takes.
func (s *Server) handleRenameRecording(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(GenericResponse{Success: false, Error: "Method not allowed"})
		return
	}
	var req struct {
		Name    string `json:"name"`
		NewName string `json:"new_name"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{Success: false, Error: "Invalid request body"})
		return
	}
	if err := s.service.RenameRecording(req.Name, req.NewName); err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, service.ErrSongInSession) || errors.Is(err, service.ErrSongMixing) {
			code = http.StatusConflict
		}
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(GenericResponse{Success: false, Error: err.Error()})
		return
	}
	json.NewEncoder(w).Encode(GenericResponse{Success: true})
}

// handleSongName saves the name typed on the Record page (empty: the
// default again) and answers the name now suggested.
func (s *Server) handleSongName(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(GenericResponse{Success: false, Error: "Method not allowed"})
		return
	}
	if err := s.service.SetSongName(r.FormValue("name")); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(GenericResponse{Success: false, Error: "Cannot save the song name: " + err.Error()})
		return
	}
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "song_name": s.service.SuggestedSongName()})
}

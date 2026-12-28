package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/service"
)

// busyService is a service with a session under way.
type busyService struct{ service.Service }

func (busyService) LoadProfile(string) error { return service.ErrSessionActive }

// The profile chosen on the page is the one REC records with, without a restart.
func TestSelectedProfileIsRecorded(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "c.yaml")
	if err := os.WriteFile(file, []byte(`version: 2
active_config: 2i2
globals: {output: {recordings_directory: `+dir+`}}
definitions:
  channels:
    - {id: guitar, type: hardware, sources: ["in:capture_FL"], audiomode: mono, volume: 1}
configs:
  2i2:
    channels: [{ref: guitar}]
    output: {format: flac}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadWithProfile(file, "")
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(cfg, file, nil)
	s := &Server{cfg: cfg, service: svc, configFile: file, activeProfile: "2i2"}
	choose := func(name string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/config/select", strings.NewReader(url.Values{"profile": {name}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		s.handleSelectProfile(w, req)
		return w
	}
	if w := choose(config.ComputerOnlyProfile); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if got := svc.GetConfig().Profile; got != config.ComputerOnlyProfile {
		t.Errorf("REC records with %q", got)
	}
	if got := s.currentProfile(); got != config.ComputerOnlyProfile {
		t.Errorf("the page shows %q", got)
	}

	// During a take, nothing changes: neither the page nor the file.
	s.service = busyService{svc}
	if w := choose("2i2"); w.Code != http.StatusConflict {
		t.Errorf("during a take: %d %s", w.Code, w.Body)
	}
	saved, _ := config.LoadWithProfile(file, "")
	if s.currentProfile() != config.ComputerOnlyProfile || saved.Profile != config.ComputerOnlyProfile {
		t.Errorf("changed during a take: %q, %q", s.currentProfile(), saved.Profile)
	}
}

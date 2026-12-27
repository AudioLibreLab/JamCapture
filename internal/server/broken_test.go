package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/service"
)

type brokenService struct{ service.Service }

func (brokenService) GetRecordingStatus() (service.RecordingStatus, *service.RecordingSession) {
	return service.StatusError, nil
}
func (brokenService) GetLastError() string { return "Recording failed: it stopped by itself" }

// After a recording that broke, nobody pressed STOP: REC must work again.
func TestBrokenRecordingUnlocksTheProfile(t *testing.T) {
	s := newTestServer(t)
	s.service = brokenService{s.service}
	call := func(method, path string) (int, map[string]any) {
		req := httptest.NewRequest(method, path, nil)
		req.Host = "localhost"
		rr := httptest.NewRecorder()
		s.handler().ServeHTTP(rr, req)
		var got map[string]any
		json.Unmarshal(rr.Body.Bytes(), &got)
		return rr.Code, got
	}
	s.activeProfile = "studio"
	if code, got := call(http.MethodPost, "/config/lock"); code != http.StatusOK {
		t.Fatalf("lock: %d %v", code, got)
	}
	if _, got := call(http.MethodGet, "/status"); got["message"] != "Recording failed: it stopped by itself" {
		t.Errorf("status: %v", got)
	}
	if code, got := call(http.MethodPost, "/config/lock"); code != http.StatusOK {
		t.Errorf("REC again: %d %v", code, got)
	}
}

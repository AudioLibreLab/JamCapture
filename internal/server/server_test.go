package server

import (
	"encoding/json"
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

func newTestServer(t *testing.T) *Server {
	t.Helper()
	cfg := &config.Config{
		Output: config.OutputConfig{
			Directory: t.TempDir(),
			Format:    "flac",
		},
	}
	return &Server{
		service: service.New(cfg, "", nil),
		cfg:     cfg,
	}
}

func TestIsPathWithinDir(t *testing.T) {
	tests := []struct {
		name string
		path string
		dir  string
		want bool
	}{
		{"file directly inside dir", "/tmp/jc/Output/song.flac", "/tmp/jc/Output", true},
		{"dir itself", "/tmp/jc/Output", "/tmp/jc/Output", true},
		{"nested subdirectory", "/tmp/jc/Output/sub/song.flac", "/tmp/jc/Output", true},
		{"parent directory", "/tmp/jc", "/tmp/jc/Output", false},
		{"sibling directory sharing name prefix", "/tmp/jc/OutputEvil/song.flac", "/tmp/jc/Output", false},
		{"unrelated path", "/etc/passwd", "/tmp/jc/Output", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isPathWithinDir(tt.path, tt.dir); got != tt.want {
				t.Errorf("isPathWithinDir(%q, %q) = %v, want %v", tt.path, tt.dir, got, tt.want)
			}
		})
	}
}

func TestHandleFileStreamRejectsPathTraversal(t *testing.T) {
	srv := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/files/stream/..%2F..%2Fetc%2Fpasswd", nil)
	rr := httptest.NewRecorder()

	srv.handleFileStream(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status %d, got %d: %s", http.StatusBadRequest, rr.Code, rr.Body.String())
	}
}

func TestHandleFileDeleteRejectsPathTraversal(t *testing.T) {
	srv := newTestServer(t)

	req := httptest.NewRequest(http.MethodDelete, "/api/files/delete/..%2F..%2Fetc%2Fpasswd", nil)
	rr := httptest.NewRecorder()

	srv.handleFileDelete(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status %d, got %d: %s", http.StatusBadRequest, rr.Code, rr.Body.String())
	}
}

func TestHandleRecordingStreamRejectsPathTraversal(t *testing.T) {
	srv := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/recording/..%2F..%2Fetc%2Fpasswd", nil)
	rr := httptest.NewRecorder()

	srv.handleRecordingStream(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Errorf("expected status %d, got %d: %s", http.StatusForbidden, rr.Code, rr.Body.String())
	}
}

func TestHandleRecordingStreamServesFileWithinDirectory(t *testing.T) {
	srv := newTestServer(t)

	if err := os.WriteFile(filepath.Join(srv.cfg.Output.Directory, "song.flac"), []byte("data"), 0644); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/recording/song.flac", nil)
	rr := httptest.NewRecorder()

	srv.handleRecordingStream(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected status %d, got %d: %s", http.StatusOK, rr.Code, rr.Body.String())
	}
	if got := rr.Body.String(); got != "data" {
		t.Errorf("expected body %q, got %q", "data", got)
	}
}

func TestHandleMixStreamRejectsPathTraversal(t *testing.T) {
	srv := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/mix/stream/..%2F..%2Fetc%2Fpasswd", nil)
	rr := httptest.NewRecorder()

	srv.handleMixStream(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Errorf("expected status %d, got %d: %s", http.StatusForbidden, rr.Code, rr.Body.String())
	}
}

func TestHandleBackingtrackStreamNewRejectsPathTraversal(t *testing.T) {
	srv := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/backingtracks/stream/..%2F..%2Fetc%2Fpasswd", nil)
	rr := httptest.NewRecorder()

	srv.handleBackingtrackStreamNew(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Errorf("expected status %d, got %d: %s", http.StatusForbidden, rr.Code, rr.Body.String())
	}
}

func TestHandleStaticAssetServesThemeFiles(t *testing.T) {
	s := newTestServer(t)
	for path, ctype := range map[string]string{
		"/static/theme.js": "text/javascript; charset=utf-8",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rr := httptest.NewRecorder()
		s.handleStaticAsset(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, want 200", path, rr.Code)
		}
		if got := rr.Header().Get("Content-Type"); got != ctype {
			t.Errorf("%s: Content-Type = %q, want %q", path, got, ctype)
		}
		if rr.Body.Len() == 0 {
			t.Errorf("%s: empty body", path)
		}
	}
}

func TestHandleStaticAssetRejectsOtherFiles(t *testing.T) {
	s := newTestServer(t)
	for _, path := range []string{
		"/static/index.html",
		"/static/missing.css",
		"/static/..%2F..%2Fgo.mod",
		"/static/../web.go",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rr := httptest.NewRecorder()
		s.handleStaticAsset(rr, req)
		if rr.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", path, rr.Code)
		}
	}
}

func TestStatusMessageNamesWaitingSources(t *testing.T) {
	s := newTestServer(t)
	got := s.generateStatusMessage(service.StatusReady, &service.RecordingSession{WaitingFor: []string{"carla"}})
	if got != "Waiting for carla…" {
		t.Fatalf("message = %q, want Waiting for carla…", got)
	}
	got = s.generateStatusMessage(service.StatusReady, &service.RecordingSession{WaitingFor: []string{"guitar", "carla"}})
	if got != "Waiting for guitar, carla…" {
		t.Fatalf("message = %q", got)
	}
}

// Channels matched live (backing track, Carla) have no fixed ports: the UI
// needs their role and match criteria to describe them.
func TestChannelInfosCarryRoleAndMatch(t *testing.T) {
	cfg := &config.Config{Channels: []config.Channel{
		{Name: "guitar", Type: "hardware", Sources: []string{"in:capture_FR"}, Role: "instrument"},
		{Name: "carla", Type: "software", Match: []string{"jack:^Carla$"}, Role: "instrument"},
		{Name: config.BackingTrackName, Type: "software", Role: "backing"},
	}}

	infos := channelInfos(cfg)

	if len(infos) != 3 {
		t.Fatalf("got %d channels, want 3", len(infos))
	}
	if infos[0].Role != "instrument" || len(infos[0].Sources) != 1 {
		t.Errorf("guitar = %+v, want role instrument with its port", infos[0])
	}
	if len(infos[1].Match) != 1 || infos[1].Match[0] != "jack:^Carla$" {
		t.Errorf("carla match = %v, want [jack:^Carla$]", infos[1].Match)
	}
	if infos[2].Role != "backing" {
		t.Errorf("backing role = %q, want backing", infos[2].Role)
	}
}

// The Record page reads session.signal from /status.
func TestStatusJSONCarriesSignal(t *testing.T) {
	b, err := json.Marshal(StatusResponse{Status: "RECORDING",
		Session: &service.RecordingSession{SongName: "song", Signal: map[string]bool{"guitar": true}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"signal":{"guitar":true}`) {
		t.Fatalf("status JSON misses the signal: %s", b)
	}
}

// A name with %, + or # is streamed and downloaded as it is on the disk.
func TestBackingtrackURLsWithSpecialCharacters(t *testing.T) {
	s := newTestServer(t)
	dir := s.currentConfig().BackingtracksDir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	const name = "C+G #1 100%.mp3"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("sound"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.currentConfig().Output.Directory, name), []byte("sound"), 0644); err != nil {
		t.Fatal(err)
	}
	list, err := s.service.ListBackingtracks()
	if err != nil || len(list) != 1 {
		t.Fatalf("ListBackingtracks = %v, %v", list, err)
	}
	mux := s.routes()
	for _, u := range []string{list[0].StreamURL, list[0].DownloadURL, "/api/recording/" + url.PathEscape(name)} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, u, nil))
		if w.Code != http.StatusOK || w.Body.String() != "sound" {
			t.Errorf("GET %s = %d %q", u, w.Code, w.Body.String())
		}
	}
}

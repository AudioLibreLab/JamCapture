package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/service"
)

// sourcesFakeService answers the backing source calls; every other Service
// method panics through the nil embedded interface.
type sourcesFakeService struct {
	service.Service
	mu       sync.Mutex
	err      error // returned by the writes
	toggled  string
	enabled  bool
	added    []string
	profiles []string
}

func (f *sourcesFakeService) ListBackingSources() ([]service.BackingSourceStatus, error) {
	return []service.BackingSourceStatus{
		{ID: "chrome", Name: "Chrome", Enabled: true, Verified: true, Playing: true},
		{ID: "spotify", Name: "Spotify"},
	}, nil
}

func (f *sourcesFakeService) SetBackingSourceEnabled(id string, enabled bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.toggled, f.enabled = id, enabled
	return f.err
}

func (f *sourcesFakeService) ListPlayingSources() ([]service.PlayingSource, error) {
	return []service.PlayingSource{{NodeID: 49, Name: "Carla", JACK: true, SuggestedMatch: "jack:^Carla$"}}, nil
}

func (f *sourcesFakeService) AddSource(name, role, match, profile string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.added = append(f.added, name, role, match)
	f.profiles = append(f.profiles, profile)
	return f.err
}

func (f *sourcesFakeService) LoadProfile(string) error { return nil }

func sourcesServer(t *testing.T, fake *sourcesFakeService) *Server {
	t.Helper()
	path := t.TempDir() + "/jamcapture.yaml"
	content := `version: 2
active_config: test
definitions:
  channels:
    - {id: guitar, type: hardware, sources: ["hw:capture_1"], volume: 1}
configs:
  test:
    channels: [{ref: guitar}]
    output: {directory: /tmp, format: flac}
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return &Server{service: fake, cfg: &config.Config{}, configFile: path, activeProfile: "test"}
}

func TestBackingSourcesList(t *testing.T) {
	s := sourcesServer(t, &sourcesFakeService{})
	w := httptest.NewRecorder()
	s.handleBackingSources(w, httptest.NewRequest(http.MethodGet, "/api/backing-sources", nil))
	var got struct {
		Sources []map[string]interface{} `json:"sources"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("%v: %s", err, w.Body.String())
	}
	if len(got.Sources) != 2 {
		t.Fatalf("sources = %v", got.Sources)
	}
	c := got.Sources[0]
	if c["id"] != "chrome" || c["name"] != "Chrome" || c["enabled"] != true || c["playing"] != true {
		t.Fatalf("chrome = %v", c)
	}
}

func postForm(handler http.HandlerFunc, path string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	handler(w, req)
	return w
}

func TestBackingSourcesWriteRefusedDuringSession(t *testing.T) {
	fake := &sourcesFakeService{err: service.ErrSessionActive}
	s := sourcesServer(t, fake)
	if w := postForm(s.handleBackingSourceToggle, "/api/backing-sources/toggle", url.Values{"id": {"spotify"}, "enabled": {"true"}}); w.Code != http.StatusConflict {
		t.Fatalf("toggle: %d, want 409", w.Code)
	}
	if w := postForm(s.handleAddSource, "/api/sources/add", url.Values{"name": {"Carla"}, "role": {"instrument"}, "match": {"jack:^Carla$"}}); w.Code != http.StatusConflict {
		t.Fatalf("add: %d, want 409", w.Code)
	}
}

func TestBackingSourceToggleForwards(t *testing.T) {
	fake := &sourcesFakeService{}
	s := sourcesServer(t, fake)
	if w := postForm(s.handleBackingSourceToggle, "/api/backing-sources/toggle", url.Values{"id": {"spotify"}, "enabled": {"false"}}); w.Code != http.StatusOK {
		t.Fatalf("toggle: %d %s", w.Code, w.Body.String())
	}
	if fake.toggled != "spotify" || fake.enabled {
		t.Fatalf("toggled %q enabled=%v", fake.toggled, fake.enabled)
	}
}

func TestAddSourceForwardsFields(t *testing.T) {
	fake := &sourcesFakeService{}
	s := sourcesServer(t, fake)
	w := postForm(s.handleAddSource, "/api/sources/add", url.Values{
		"name": {"Carla"}, "role": {"instrument"}, "match": {"jack:^Carla$"}, "add_to_profile": {"true"}})
	if w.Code != http.StatusOK {
		t.Fatalf("add: %d %s", w.Code, w.Body.String())
	}
	if got := strings.Join(fake.added, "|"); got != "Carla|instrument|jack:^Carla$" {
		t.Fatalf("added %s", got)
	}
	if fake.profiles[0] != "test" {
		t.Fatalf("profile = %q, want the active one", fake.profiles[0])
	}

	postForm(s.handleAddSource, "/api/sources/add", url.Values{"name": {"X"}, "role": {"backing"}, "match": {"binary:x"}})
	if fake.profiles[1] != "" {
		t.Fatalf("profile = %q, want none without add_to_profile", fake.profiles[1])
	}
}

func TestPlayingSourcesList(t *testing.T) {
	s := sourcesServer(t, &sourcesFakeService{})
	w := httptest.NewRecorder()
	s.handlePlayingSources(w, httptest.NewRequest(http.MethodGet, "/api/sources/playing", nil))
	if !strings.Contains(w.Body.String(), `"suggested_match":"jack:^Carla$"`) {
		t.Fatalf("body = %s", w.Body.String())
	}
}

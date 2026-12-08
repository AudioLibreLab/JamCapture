package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/service"
)

// takesFakeService records the auto-takes calls; every other Service method
// panics through the nil embedded interface.
type takesFakeService struct {
	service.Service
	mu         sync.Mutex
	song       string
	splitCalls []bool // keepFull of each SplitTakes call
	splitRet   []string
	splitErr   error
	mixed      []string
}

func (f *takesFakeService) StartReady(song string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.song = song
	return song, nil
}

func (f *takesFakeService) CurrentSongName() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.song
}

func (f *takesFakeService) StopRecording() error { return nil }

func (f *takesFakeService) SplitTakes(song string, keepFull bool) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.splitCalls = append(f.splitCalls, keepFull)
	return f.splitRet, f.splitErr
}

func (f *takesFakeService) Mix(song string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mixed = append(f.mixed, song)
	return nil
}

func newTakesServer(f *takesFakeService) *Server {
	return &Server{service: f, cfg: &config.Config{AutoMix: true}}
}

func post(t *testing.T, s *Server, path string, form url.Values, h http.HandlerFunc) map[string]interface{} {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	h(rr, req)
	var body map[string]interface{}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("%s: bad JSON %q: %v", path, rr.Body.String(), err)
	}
	return body
}

func TestReadyStoresAutoTakes(t *testing.T) {
	f := &takesFakeService{}
	s := newTakesServer(f)

	post(t, s, "/ready", url.Values{"song": {"song"}, "auto_takes": {"true"}, "keep_full": {"true"}}, s.handleStartReady)
	post(t, s, "/stop", nil, s.handleStopRecording)
	if len(f.splitCalls) != 1 || f.splitCalls[0] != true {
		t.Fatalf("after auto_takes+keep_full: split calls = %v, want [true]", f.splitCalls)
	}

	post(t, s, "/ready", url.Values{"song": {"song"}, "auto_takes": {"true"}}, s.handleStartReady)
	post(t, s, "/stop", nil, s.handleStopRecording)
	if len(f.splitCalls) != 2 || f.splitCalls[1] != false {
		t.Fatalf("keep_full absent: split calls = %v, want [true false]", f.splitCalls)
	}

	post(t, s, "/ready", url.Values{"song": {"song"}}, s.handleStartReady)
	post(t, s, "/stop", nil, s.handleStopRecording)
	if len(f.splitCalls) != 2 {
		t.Fatalf("auto_takes absent: split calls = %v, want no new call", f.splitCalls)
	}
}

func TestStopMixesEachTake(t *testing.T) {
	f := &takesFakeService{splitRet: []string{"song-take01", "song-take02"}}
	s := newTakesServer(f)

	post(t, s, "/ready", url.Values{"song": {"song"}, "auto_takes": {"true"}}, s.handleStartReady)
	body := post(t, s, "/stop", nil, s.handleStopRecording)

	if strings.Join(f.mixed, ",") != "song-take01,song-take02" {
		t.Fatalf("mixed = %v, want both takes and not the original", f.mixed)
	}
	takes, _ := body["takes"].([]interface{})
	if len(takes) != 2 {
		t.Fatalf("response takes = %v, want 2", body["takes"])
	}
}

func TestStopSplitErrorMixesOriginal(t *testing.T) {
	f := &takesFakeService{splitErr: errors.New("boom")}
	s := newTakesServer(f)

	post(t, s, "/ready", url.Values{"song": {"song"}, "auto_takes": {"true"}}, s.handleStartReady)
	body := post(t, s, "/stop", nil, s.handleStopRecording)

	if _, ok := body["takes_error"]; !ok {
		t.Fatalf("response %v should carry takes_error", body)
	}
	if strings.Join(f.mixed, ",") != "song" {
		t.Fatalf("mixed = %v, want the original", f.mixed)
	}
}

func TestReadyStopAutoTakesConcurrentNoRace(t *testing.T) {
	f := &takesFakeService{}
	s := newTakesServer(f)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			post(t, s, "/ready", url.Values{"song": {"song"}, "auto_takes": {"true"}}, s.handleStartReady)
		}()
		go func() {
			defer wg.Done()
			post(t, s, "/stop", nil, s.handleStopRecording)
		}()
	}
	wg.Wait()
}

// A session started elsewhere (systray) must not inherit the web switches of
// the previous session: they are consumed by /stop.
func TestStopConsumesAutoTakesFlags(t *testing.T) {
	f := &takesFakeService{}
	s := newTakesServer(f)

	post(t, s, "/ready", url.Values{"song": {"song"}, "auto_takes": {"true"}}, s.handleStartReady)
	post(t, s, "/stop", nil, s.handleStopRecording)
	if len(f.splitCalls) != 1 {
		t.Fatalf("split calls = %v, want 1", f.splitCalls)
	}

	f.StartReady("tray-song") // not through /ready, like the systray
	post(t, s, "/stop", nil, s.handleStopRecording)
	if len(f.splitCalls) != 1 {
		t.Fatalf("session not armed from the web split anyway: split calls = %v", f.splitCalls)
	}
}

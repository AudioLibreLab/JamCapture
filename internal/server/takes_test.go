package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/service"
)

// takesFakeService records the auto-takes calls; every other Service method
// panics through the nil embedded interface.
type takesFakeService struct {
	service.Service
	mu                 sync.Mutex
	song               string
	modeAuto, modeKeep bool
	stopRet            service.StopResult
	stopErr            error
	stops              int
	mixed              []string
	single             bool
}

func (f *takesFakeService) StartReady(song string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.song = song
	return song, nil
}

func (f *takesFakeService) StartReadySingle(song string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.song, f.single = song, true
	return song, nil
}

func (f *takesFakeService) CurrentSongName() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.song
}

func (f *takesFakeService) SetTakesMode(auto, keep bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.modeAuto, f.modeKeep = auto, keep
}

func (f *takesFakeService) TakesMode() (bool, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.modeAuto, f.modeKeep
}

func (f *takesFakeService) StopSession() (service.StopResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stops++
	res := f.stopRet
	res.Song = f.song
	return res, f.stopErr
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

// /ready with the switch fields sets the application's takes mode; without
// them (older clients) the mode is left as it is.
func TestReadySetsTakesMode(t *testing.T) {
	f := &takesFakeService{}
	s := newTakesServer(f)

	post(t, s, "/ready", url.Values{"song": {"song"}, "auto_takes": {"true"}, "keep_full": {"true"}}, s.handleStartReady)
	if a, k := f.TakesMode(); !a || !k {
		t.Fatalf("mode = %v,%v, want true,true", a, k)
	}
	post(t, s, "/ready", url.Values{"song": {"song"}}, s.handleStartReady)
	if a, k := f.TakesMode(); !a || !k {
		t.Fatalf("mode without fields = %v,%v, want unchanged true,true", a, k)
	}
	post(t, s, "/ready", url.Values{"song": {"song"}, "auto_takes": {"false"}, "keep_full": {"true"}}, s.handleStartReady)
	if a, k := f.TakesMode(); a || k {
		t.Fatalf("mode = %v,%v, want false,false (keep full needs auto takes)", a, k)
	}
}

// A backing track played by REC asks for one recording; the saved mode stays.
func TestReadySingle(t *testing.T) {
	f := &takesFakeService{modeAuto: true, modeKeep: true}
	s := newTakesServer(f)
	post(t, s, "/ready", url.Values{"song": {"song"}}, s.handleStartReady)
	if f.single {
		t.Error("single session without the field")
	}
	post(t, s, "/ready", url.Values{"song": {"song"}, "auto_takes": {"true"}, "keep_full": {"true"}, "single": {"true"}}, s.handleStartReady)
	if !f.single {
		t.Error("not a single session")
	}
	if a, k := f.TakesMode(); !a || !k {
		t.Errorf("mode = %v,%v, want unchanged true,true", a, k)
	}
}

func TestTakesModeEndpoint(t *testing.T) {
	f := &takesFakeService{}
	s := newTakesServer(f)

	body := post(t, s, "/api/takes-mode", url.Values{"auto_takes": {"true"}, "keep_full": {"false"}}, s.handleTakesMode)
	if body["auto_takes"] != true || body["keep_full"] != false {
		t.Fatalf("POST response = %v", body)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/takes-mode", nil)
	rr := httptest.NewRecorder()
	s.handleTakesMode(rr, req)
	if !strings.Contains(rr.Body.String(), `"auto_takes":true`) {
		t.Fatalf("GET = %s, want auto_takes true", rr.Body.String())
	}
}

func TestStopMixesEachTake(t *testing.T) {
	f := &takesFakeService{stopRet: service.StopResult{Takes: []string{"song-take01", "song-take02"}}}
	s := newTakesServer(f)

	post(t, s, "/ready", url.Values{"song": {"song"}}, s.handleStartReady)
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
	f := &takesFakeService{stopRet: service.StopResult{TakesErr: errors.New("boom")}}
	s := newTakesServer(f)

	post(t, s, "/ready", url.Values{"song": {"song"}}, s.handleStartReady)
	body := post(t, s, "/stop", nil, s.handleStopRecording)

	if _, ok := body["takes_error"]; !ok {
		t.Fatalf("response %v should carry takes_error", body)
	}
	if strings.Join(f.mixed, ",") != "song" {
		t.Fatalf("mixed = %v, want the original", f.mixed)
	}
}

func TestReadyStopTakesModeConcurrentNoRace(t *testing.T) {
	f := &takesFakeService{}
	s := newTakesServer(f)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(3)
		go func() {
			defer wg.Done()
			post(t, s, "/ready", url.Values{"song": {"song"}, "auto_takes": {"true"}}, s.handleStartReady)
		}()
		go func() {
			defer wg.Done()
			post(t, s, "/stop", nil, s.handleStopRecording)
		}()
		go func() {
			defer wg.Done()
			post(t, s, "/api/takes-mode", url.Values{"auto_takes": {"false"}}, s.handleTakesMode)
		}()
	}
	wg.Wait()
}

func latestFiles(t *testing.T, s *Server) []string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/latest-recording", nil)
	rr := httptest.NewRecorder()
	s.handleLatestRecording(rr, req)
	var body struct {
		FileName string `json:"file_name"`
		Files    []struct {
			FileName string `json:"file_name"`
		} `json:"files"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("bad JSON %q: %v", rr.Body.String(), err)
	}
	names := make([]string, len(body.Files))
	for i, f := range body.Files {
		names[i] = f.FileName
	}
	return names
}

func writeAged(t *testing.T, dir, name string, age time.Duration) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().Add(-age)
	if err := os.Chtimes(p, ts, ts); err != nil {
		t.Fatal(err)
	}
}

func TestLatestRecordingListsEveryTakeOfTheSession(t *testing.T) {
	s := newTestServer(t)
	dir := s.cfg.Output.Directory
	writeAged(t, dir, "old-take01.flac", 3*time.Hour)
	writeAged(t, dir, "old-take02.flac", 3*time.Hour)
	writeAged(t, dir, "jam-take01.flac", 2*time.Minute)
	writeAged(t, dir, "jam-take02.flac", time.Minute)

	if got := strings.Join(latestFiles(t, s), ","); got != "jam-take01.flac,jam-take02.flac" {
		t.Fatalf("files = %s, want both takes of the latest session", got)
	}
}

func TestLatestRecordingSingleFile(t *testing.T) {
	s := newTestServer(t)
	dir := s.cfg.Output.Directory
	writeAged(t, dir, "jam-take01.flac", time.Hour)
	writeAged(t, dir, "solo.flac", time.Minute)

	if got := strings.Join(latestFiles(t, s), ","); got != "solo.flac" {
		t.Fatalf("files = %s, want solo.flac", got)
	}
}

// A deleted recording sits in .trash with a fresh date: it is not the latest.
func TestLatestRecordingSkipsTrash(t *testing.T) {
	s := newTestServer(t)
	dir := s.cfg.Output.Directory
	writeAged(t, dir, "solo.flac", time.Hour)
	if err := os.MkdirAll(filepath.Join(dir, ".trash"), 0755); err != nil {
		t.Fatal(err)
	}
	writeAged(t, filepath.Join(dir, ".trash"), "gone.flac", time.Minute)

	if got := strings.Join(latestFiles(t, s), ","); got != "solo.flac" {
		t.Fatalf("files = %s, want solo.flac", got)
	}
}

// The web page asks for the date; other callers keep the exact name.
func TestReadyDatesTheNameOnRequest(t *testing.T) {
	f := &takesFakeService{}
	srv := newTakesServer(f)
	for form, want := range map[string]string{
		"song=cours251":            `^cours251$`,
		"song=cours251&dated=true": `^cours251_\d{8}_\d{6}$`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/ready", strings.NewReader(form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		srv.handleStartReady(w, req)
		if w.Code != http.StatusOK || !regexp.MustCompile(want).MatchString(f.CurrentSongName()) {
			t.Errorf("%s: %d, recorded as %q, want %s", form, w.Code, f.CurrentSongName(), want)
		}
	}
}

// The mix format changed: the last song is a WAV or an MP3, older ones are FLAC.
func TestLatestRecordingAfterFormatChange(t *testing.T) {
	for _, ext := range []string{".wav", ".mp3"} {
		s := newTestServer(t)
		dir := s.cfg.Output.Directory
		writeAged(t, dir, "old.flac", time.Hour)
		writeAged(t, dir, "new"+ext, time.Minute)
		if got := strings.Join(latestFiles(t, s), ","); got != "new"+ext {
			t.Errorf("files = %s, want new%s", got, ext)
		}
	}
}

// STOP before anything was recorded: no error, and nothing to mix.
func TestStopWithNothingRecorded(t *testing.T) {
	f := &takesFakeService{stopErr: service.ErrNothingRecorded}
	s := newTakesServer(f)
	s.cfg.AutoMix = true
	if body := post(t, s, "/stop", nil, s.handleStopRecording); body["success"] != true || body["error"] != nil {
		t.Errorf("answer %v", body)
	}
	if len(f.mixed) != 0 {
		t.Errorf("mixed %v", f.mixed)
	}
}

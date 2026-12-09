package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/audio"
	"github.com/audiolibrelab/jamcapture/internal/config"
)

const sourcesConfig = `version: 2
active_config: test
definitions:
  channels:
    - {id: guitar, type: hardware, sources: ["hw:capture_1"], volume: 1}
configs:
  test:
    channels: [{ref: guitar}]
    output: {directory: DIR, format: flac}
`

func sourcesService(t *testing.T, nodes []audio.OutputNode) (*JamCaptureService, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "jamcapture.yaml")
	if err := os.WriteFile(path, []byte(strings.Replace(sourcesConfig, "DIR", dir, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadWithProfile(path, "test")
	if err != nil {
		t.Fatal(err)
	}
	old := listOutputNodes
	listOutputNodes = func() ([]audio.OutputNode, error) { return nodes, nil }
	t.Cleanup(func() { listOutputNodes = old })
	return New(cfg, path, nil).(*JamCaptureService), path
}

func TestListBackingSourcesPlaying(t *testing.T) {
	svc, _ := sourcesService(t, []audio.OutputNode{
		{ID: 1, Name: "Google Chrome", Binary: "chrome", Running: true, Ports: []string{"a", "b"}},
	})
	if err := svc.SetBackingSourceEnabled("spotify", false); err != nil {
		t.Fatal(err)
	}
	list, err := svc.ListBackingSources()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		if s.ID == "chrome" && (!s.Playing || !s.Enabled || !s.Verified) {
			t.Errorf("chrome = %+v", s)
		}
		if s.ID == "spotify" && s.Enabled {
			t.Errorf("spotify must be disabled")
		}
	}
}

func TestListPlayingSourcesKnownAs(t *testing.T) {
	svc, _ := sourcesService(t, []audio.OutputNode{
		{ID: 1, Name: "Google Chrome", Binary: "chrome", Running: true, Ports: []string{"a", "b"}},
		{ID: 49, Name: "Carla", JACK: true, Binary: "python3", Running: true, Ports: []string{"c"}},
	})
	list, err := svc.ListPlayingSources()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].KnownAs != "chrome" || list[1].KnownAs != "" || list[1].SuggestedMatch != "jack:^Carla$" {
		t.Fatalf("playing = %+v", list)
	}
}

func TestAddSourceInstrumentReloadsProfile(t *testing.T) {
	svc, path := sourcesService(t, nil)
	if err := svc.AddSource("Carla", "instrument", "jack:^Carla$", "test"); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, ch := range svc.GetConfig().Channels {
		names = append(names, ch.Name)
	}
	if got := strings.Join(names, ","); got != "guitar,carla,backingtrack" {
		t.Fatalf("channels after reload = %s", got)
	}
	if err := svc.AddSource("Audacious", "backing", "binary:audacious", ""); err != nil {
		t.Fatal(err)
	}
	root, err := config.ValidateConfigurationFormat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(root.EnabledBackingSources()); !strings.HasSuffix(got, "audacious") {
		t.Fatalf("enabled = %s", got)
	}
	if err := svc.AddSource("X", "drums", "binary:x", ""); err == nil {
		t.Fatal("an unknown role must be refused")
	}
}

func ids(sources []config.BackingSource) string {
	var out []string
	for _, s := range sources {
		out = append(out, s.ID)
	}
	return strings.Join(out, ",")
}

// slowStartRecorder blocks in StartReady until released, then reports READY:
// a REC whose start is still in progress.
type slowStartRecorder struct {
	fakeRecorder
	entered, release chan struct{}
	mu               sync.Mutex
	status           audio.Status
	cleaned          bool
}

func (r *slowStartRecorder) StartReady(string) error {
	close(r.entered)
	<-r.release
	r.mu.Lock()
	r.status = audio.StatusReady
	r.mu.Unlock()
	return nil
}

func (r *slowStartRecorder) GetStatus() (audio.Status, *audio.SessionInfo) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.status == "" {
		return audio.StatusStandby, nil
	}
	return r.status, nil
}

func (r *slowStartRecorder) Cleanup() error {
	r.mu.Lock()
	r.cleaned = true
	r.mu.Unlock()
	return nil
}

// A configuration change arriving while REC is starting must be refused, not
// applied: its profile reload would replace and clean up the new session's
// recorder.
func TestConfigChangeDuringRecStartRefused(t *testing.T) {
	svc, _ := sourcesService(t, nil)
	rec := &slowStartRecorder{entered: make(chan struct{}), release: make(chan struct{})}
	svc.recorder = rec

	started := make(chan error, 1)
	go func() { _, err := svc.StartReady("song"); started <- err }()
	<-rec.entered

	var changed atomic.Bool
	result := make(chan error, 1)
	go func() {
		result <- svc.writeConfig(func() error { changed.Store(true); return nil })
	}()
	time.Sleep(50 * time.Millisecond) // let the change race the REC start
	close(rec.release)

	if err := <-started; err != nil {
		t.Fatalf("StartReady: %v", err)
	}
	if err := <-result; !errors.Is(err, ErrSessionActive) {
		t.Fatalf("writeConfig = %v, want ErrSessionActive", err)
	}
	if changed.Load() {
		t.Fatal("the configuration was changed during the REC start")
	}
	if rec.cleaned {
		t.Fatal("the session's recorder was cleaned up")
	}
}

// Loading a profile while a session is active is refused: it would replace
// and clean up the recorder of the running session.
func TestLoadProfileDuringSessionRefused(t *testing.T) {
	svc, _ := sourcesService(t, nil)
	rec := &slowStartRecorder{status: audio.StatusRecording}
	svc.recorder = rec
	if err := svc.LoadProfile("test"); !errors.Is(err, ErrSessionActive) {
		t.Fatalf("LoadProfile = %v, want ErrSessionActive", err)
	}
	if rec.cleaned || svc.getRecorder() != rec {
		t.Fatal("the running session's recorder was replaced")
	}
}

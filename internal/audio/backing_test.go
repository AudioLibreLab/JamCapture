package audio

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/config"
)

// fakeLinker records Connect/Disconnect calls instead of running pw-link.
type fakeLinker struct {
	mu    sync.Mutex
	calls []string
	fails int // number of next Connect calls that fail, like a transient pw-link error
}

func (f *fakeLinker) Connect(src, dst string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "connect "+src+" -> "+dst)
	if f.fails > 0 {
		f.fails--
		return fmt.Errorf("pw-link failed")
	}
	return nil
}

func (f *fakeLinker) Disconnect(src, dst string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "disconnect "+src+" -> "+dst)
	return nil
}

// take returns the calls since the last take.
func (f *fakeLinker) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.calls
	f.calls = nil
	return out
}

func chromeNode(id int, name string, running bool) OutputNode {
	return OutputNode{ID: id, Name: name, Binary: "chrome", Running: running,
		Ports: []string{name + ":output_FL", name + ":output_FR"}}
}

// backingRecorder builds a recorder for a profile with two mono hardware
// instruments and the backing track, as config loading produces it.
func backingRecorder(t *testing.T, sources []config.BackingSource) (*PipeWireRecorder, *fakeLinker) {
	t.Helper()
	cfg := &config.Config{
		Channels: []config.Channel{
			{Name: "guitar", Type: "hardware", AudioMode: "mono", Sources: []string{"hw:capture_FR"}, Role: "instrument"},
			{Name: "mic", Type: "hardware", AudioMode: "mono", Sources: []string{"hw:capture_FL"}, Role: "instrument"},
			{Name: config.BackingTrackName, Type: "software", AudioMode: "stereo", Role: "backing"},
		},
		BackingSources: sources,
	}
	r := NewPipeWireRecorder(cfg, nil)
	links := &fakeLinker{}
	r.links = links
	r.session = &SessionInfo{}
	return r, links
}

func allBuiltins() []config.BackingSource {
	return (&config.RootConfig{}).EnabledBackingSources()
}

func backingApps(r *PipeWireRecorder) string {
	_, s := r.GetStatus()
	return strings.Join(s.BackingApps, ",")
}

func assertCalls(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestResolveInstrumentsWaitsForMatch(t *testing.T) {
	cfg := &config.Config{Channels: []config.Channel{
		{Name: "carla", Type: "software", AudioMode: "stereo", Match: []string{"jack:^Carla$"}, Role: "instrument"},
		{Name: config.BackingTrackName, Type: "software", AudioMode: "stereo", Role: "backing"},
	}}
	r := NewPipeWireRecorder(cfg, nil)
	r.session = &SessionInfo{}
	var nodes []OutputNode
	r.listNodes = func() ([]OutputNode, error) { return nodes, nil }

	if r.checkAllSourcesAvailable() {
		t.Fatal("carla is not running: sources must not be available")
	}
	if _, s := r.GetStatus(); strings.Join(s.WaitingFor, ",") != "carla" {
		t.Fatalf("WaitingFor = %v, want [carla]", s.WaitingFor)
	}

	nodes = []OutputNode{{ID: 49, Name: "Carla", JACK: true, Running: true,
		Ports: []string{"Carla:audio-out1", "Carla:audio-out2"}}}
	if !r.checkAllSourcesAvailable() {
		t.Fatal("carla is running: sources must be available")
	}
	if _, s := r.GetStatus(); len(s.WaitingFor) != 0 {
		t.Fatalf("WaitingFor = %v, want none", s.WaitingFor)
	}
	if got := strings.Join(r.sessionChannels()[0].Sources, ","); got != "Carla:audio-out1,Carla:audio-out2" {
		t.Fatalf("carla sources = %s", got)
	}
	if len(cfg.Channels[0].Sources) != 0 {
		t.Fatal("resolving must not change the profile's channels")
	}
}

func TestBackingLinkedOnFirstTick(t *testing.T) {
	r, links := backingRecorder(t, allBuiltins())
	r.linkBacking([]OutputNode{chromeNode(216, "Google Chrome", true)})
	assertCalls(t, links.take(),
		"connect Google Chrome:output_FL -> jamcapture_rec:input_3",
		"connect Google Chrome:output_FR -> jamcapture_rec:input_4")
	if got := backingApps(r); got != "chrome" {
		t.Fatalf("BackingApps = %q, want chrome", got)
	}

	// Still playing: nothing to do
	r.linkBacking([]OutputNode{chromeNode(216, "Google Chrome", true)})
	assertCalls(t, links.take())
}

func TestBackingIdleNodeDisconnectedOnce(t *testing.T) {
	r, links := backingRecorder(t, allBuiltins())
	r.linkBacking([]OutputNode{chromeNode(216, "Google Chrome", true)})
	links.take()

	r.linkBacking([]OutputNode{chromeNode(216, "Google Chrome", false)})
	assertCalls(t, links.take(),
		"disconnect Google Chrome:output_FL -> jamcapture_rec:input_3",
		"disconnect Google Chrome:output_FR -> jamcapture_rec:input_4")
	if got := backingApps(r); got != "" {
		t.Fatalf("BackingApps = %q, want none while idle", got)
	}

	r.linkBacking([]OutputNode{chromeNode(216, "Google Chrome", false)})
	assertCalls(t, links.take())

	// Playing again: linked again
	r.linkBacking([]OutputNode{chromeNode(216, "Google Chrome", true)})
	if got := len(links.take()); got != 2 {
		t.Fatalf("%d calls, want 2 connects when playing again", got)
	}
}

func TestBackingTwoNodesBothLinked(t *testing.T) {
	r, links := backingRecorder(t, allBuiltins())
	r.linkBacking([]OutputNode{
		chromeNode(216, "Google Chrome", true),
		{ID: 202, Name: "fluidsynth", JACK: true, Binary: "java", Running: true,
			Ports: []string{"fluidsynth:left", "fluidsynth:right"}},
	})
	assertCalls(t, links.take(),
		"connect Google Chrome:output_FL -> jamcapture_rec:input_3",
		"connect Google Chrome:output_FR -> jamcapture_rec:input_4",
		"connect fluidsynth:left -> jamcapture_rec:input_3",
		"connect fluidsynth:right -> jamcapture_rec:input_4")
	if got := backingApps(r); got != "chrome,fluidsynth" {
		t.Fatalf("BackingApps = %q", got)
	}
}

func TestBackingNodeGoneThenBack(t *testing.T) {
	r, links := backingRecorder(t, allBuiltins())
	r.linkBacking([]OutputNode{chromeNode(216, "Google Chrome", true)})
	links.take()

	r.linkBacking(nil)
	assertCalls(t, links.take()) // its ports are gone with it
	if got := backingApps(r); got != "" {
		t.Fatalf("BackingApps = %q, want none", got)
	}

	r.linkBacking([]OutputNode{chromeNode(230, "Google Chrome-01", true)})
	assertCalls(t, links.take(),
		"connect Google Chrome-01:output_FL -> jamcapture_rec:input_3",
		"connect Google Chrome-01:output_FR -> jamcapture_rec:input_4")
}

func TestBackingMonoNodeFeedsBothSides(t *testing.T) {
	r, links := backingRecorder(t, allBuiltins())
	r.linkBacking([]OutputNode{{ID: 300, Name: "VLC media player", Binary: "vlc", Running: true,
		Ports: []string{"VLC media player:output_MONO"}}})
	assertCalls(t, links.take(),
		"connect VLC media player:output_MONO -> jamcapture_rec:input_3",
		"connect VLC media player:output_MONO -> jamcapture_rec:input_4")
}

func TestBackingDisabledAppIgnored(t *testing.T) {
	var sources []config.BackingSource
	for _, s := range allBuiltins() {
		if s.ID != "chrome" {
			sources = append(sources, s)
		}
	}
	r, links := backingRecorder(t, sources)
	r.linkBacking([]OutputNode{chromeNode(216, "Google Chrome", true)})
	assertCalls(t, links.take())
}

// A profile with backing: {off: true} has no backing channel: nothing links.
func TestBackingOffNothingLinked(t *testing.T) {
	r, links := backingRecorder(t, allBuiltins())
	r.cfg.Channels = r.cfg.Channels[:2]
	r.linkBacking([]OutputNode{chromeNode(216, "Google Chrome", true)})
	assertCalls(t, links.take())
}

func TestChannelInputs(t *testing.T) {
	for _, tc := range []struct {
		mode string
		want int
	}{{"mono", 1}, {"stereo", 2}, {"", 1}} {
		if got := channelInputs(config.Channel{AudioMode: tc.mode}); got != tc.want {
			t.Errorf("channelInputs(%q) = %d, want %d", tc.mode, got, tc.want)
		}
	}
}

// The backing goroutine updates the session while status is polled, and a
// new recording can start while the previous goroutine ends its last tick.
func TestBackingWorkerConcurrentNoRace(t *testing.T) {
	r, _ := backingRecorder(t, allBuiltins())
	r.listNodes = func() ([]OutputNode, error) {
		return []OutputNode{chromeNode(216, "Google Chrome", true)}, nil
	}
	stop1, stop2 := make(chan struct{}), make(chan struct{})
	done := make(chan struct{})
	go func() { r.backingWorker(stop1); done <- struct{}{} }()
	go func() { r.backingWorker(stop2); done <- struct{}{} }()
	for i := 0; i < 50; i++ {
		r.GetStatus()
		r.mutex.Lock()
		r.status = StatusRecording
		r.mutex.Unlock()
	}
	close(stop1)
	close(stop2)
	<-done
	<-done
}

func TestBackingFailedLinkRetriedNextTick(t *testing.T) {
	r, links := backingRecorder(t, allBuiltins())
	links.fails = 1
	r.linkBacking([]OutputNode{chromeNode(216, "Google Chrome", true)})
	links.take()
	if got := backingApps(r); got != "" {
		t.Fatalf("BackingApps = %q after a failed link, want none", got)
	}

	// Next tick: the failed link is tried again
	r.linkBacking([]OutputNode{chromeNode(216, "Google Chrome", true)})
	assertCalls(t, links.take(),
		"connect Google Chrome:output_FL -> jamcapture_rec:input_3",
		"connect Google Chrome:output_FR -> jamcapture_rec:input_4")
	if got := backingApps(r); got != "chrome" {
		t.Fatalf("BackingApps = %q, want chrome", got)
	}
}

// An instrument whose links keep failing retries for seconds: the backing
// track must be linked meanwhile, not after (the browser starts its backing
// track about two seconds after RECORDING).
func TestBackingLinkedWhileInstrumentsStillRetrying(t *testing.T) {
	r, links := backingRecorder(t, allBuiltins())
	r.listNodes = func() ([]OutputNode, error) {
		return []OutputNode{chromeNode(216, "Google Chrome", true)}, nil
	}
	release := make(chan struct{})
	r.connectInstruments = func([]portLink, <-chan struct{}) { <-release }
	stop := make(chan struct{})
	defer close(stop)
	defer close(release)

	go r.linkSession(r.sessionChannels(), stop)

	deadline := time.Now().Add(2 * time.Second)
	for backingApps(r) != "chrome" {
		if time.Now().After(deadline) {
			t.Fatalf("backing not linked while instruments retry; calls: %v", links.take())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Chrome plays through one stream while a second one, with the same name,
// goes idle. Unlinking the idle one must not cut the one that plays: links
// go by port id, never by the shared port name.
func TestBackingSameNameStreamsLinkedByPortID(t *testing.T) {
	r, links := backingRecorder(t, allBuiltins())
	playing := chromeNode(220, "Google Chrome", true)
	playing.PortIDs = []string{"226", "212"}
	other := chromeNode(245, "Google Chrome", true)
	other.PortIDs = []string{"250", "251"}
	r.linkBacking([]OutputNode{playing, other})
	assertCalls(t, links.take(),
		"connect 226 -> jamcapture_rec:input_3",
		"connect 212 -> jamcapture_rec:input_4",
		"connect 250 -> jamcapture_rec:input_3",
		"connect 251 -> jamcapture_rec:input_4")

	other.Running = false
	r.linkBacking([]OutputNode{playing, other})
	assertCalls(t, links.take(),
		"disconnect 250 -> jamcapture_rec:input_3",
		"disconnect 251 -> jamcapture_rec:input_4")
}

// /sources is polled every 2 s by each open page: at rest, a scan younger
// than channelStatusTTL is served from the cache instead of shelling out.
func TestChannelStatusCachedAtRest(t *testing.T) {
	cfg := &config.Config{Channels: []config.Channel{
		{Name: "carla", Type: "software", Match: []string{"node:^Carla$"}, Role: "instrument"},
	}}
	r := NewPipeWireRecorder(cfg, nil)
	scans := 0
	r.listNodes = func() ([]OutputNode, error) { scans++; return nil, nil }
	r.GetChannelStatus()
	r.GetChannelStatus()
	if scans != 1 {
		t.Fatalf("%d scans for two calls in a row, want 1 (cached)", scans)
	}
	r.channelStatusMu.Lock()
	r.channelStatusCacheTime = time.Now().Add(-channelStatusTTL - time.Second)
	r.channelStatusMu.Unlock()
	r.GetChannelStatus()
	if scans != 2 {
		t.Fatalf("%d scans after the cache expired, want 2", scans)
	}
}

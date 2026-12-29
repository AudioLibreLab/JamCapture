package audio

import (
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/config"
)

// readyRecorder presses REC with fake programs; set gives the ports there are.
func readyRecorder(t *testing.T, channels ...config.Channel) (r *PipeWireRecorder, set func(string)) {
	t.Helper()
	set = patchbay(t)
	set("")
	bin := os.Getenv("PATH")
	for name, text := range map[string]string{
		"pw-jack": "trap 'exit 255' INT; while :; do /bin/sleep 0.05; done", "ffmpeg": "exit 1", "pw-metadata": "exit 1", "systemd-inhibit": "exec /bin/cat",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+text+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	r = NewPipeWireRecorder(&config.Config{
		Audio:    config.AudioConfig{SampleRate: 48000},
		Output:   config.OutputConfig{Directory: t.TempDir()},
		Channels: channels,
	}, nil)
	if err := r.StartReady("song"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.CancelReady(); r.Stop() })
	return r, set
}

func waitStatus(t *testing.T, r *PipeWireRecorder, want Status) *SessionInfo {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		status, session := r.GetStatus()
		if status == want {
			return session
		}
		if time.Now().After(deadline) {
			t.Fatalf("status %s, want %s", status, want)
		}
	}
}

var (
	guitar  = config.Channel{Name: "guitar", Type: "hardware", AudioMode: "mono", Sources: []string{"card:capture_1"}, Role: "instrument"}
	mic     = config.Channel{Name: "mic", Type: "hardware", AudioMode: "mono", Sources: []string{"card:capture_2"}, Role: "instrument"}
	backing = config.Channel{Name: config.BackingTrackName, Type: "software", AudioMode: "stereo", Role: "backing"}
)

// Without any instrument, REC records what the computer plays.
func TestRecordsWithoutAnyInstrument(t *testing.T) {
	r, _ := readyRecorder(t, backing)
	if s := waitStatus(t, r, StatusRecording); len(s.NotConnected) != 0 {
		t.Errorf("says not connected: %v", s.NotConnected)
	}
}

// The musician chooses to record with what is there.
func TestRecordAnyway(t *testing.T) {
	r, set := readyRecorder(t, guitar, mic, backing)
	set("card:capture_2")
	time.Sleep(1200 * time.Millisecond)
	if s := waitStatus(t, r, StatusReady); !reflect.DeepEqual(s.WaitingFor, []string{"guitar"}) {
		t.Fatalf("waits for %v, want the guitar", s.WaitingFor)
	}
	if err := r.RecordAnyway(); err != nil {
		t.Fatal(err)
	}
	if s := waitStatus(t, r, StatusRecording); !reflect.DeepEqual(s.NotConnected, []string{"guitar"}) || len(s.WaitingFor) != 0 {
		t.Errorf("not connected %v, waits for %v", s.NotConnected, s.WaitingFor)
	}
	if err := r.RecordAnyway(); err == nil {
		t.Error("accepted during a take")
	}
}

// A missing guitar must not make the microphone, which is there, wait.
func TestMissingInstrumentDoesNotDelayTheOthers(t *testing.T) {
	set := patchbay(t)
	set("card:capture_2\njamcapture_rec:input_2")
	r := NewPipeWireRecorder(&config.Config{}, nil)
	r.monitorInterval = time.Hour
	r.status, r.session = StatusRecording, &SessionInfo{NotConnected: []string{"guitar"}}
	done := make(chan struct{})
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		r.linkInstruments([]portLink{
			{"guitar", "card:capture_1", "jamcapture_rec:input_1"},
			{"mic", "card:capture_2", "jamcapture_rec:input_2"},
		}, stop)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(400 * time.Millisecond):
		t.Fatal("the microphone waits for the guitar")
	}
	if _, s := r.GetStatus(); !reflect.DeepEqual(s.NotConnected, []string{"guitar"}) {
		t.Errorf("not connected: %v", s.NotConnected)
	}
}

// Carla opened during the take is told missing until then, and joins it.
func TestAppOpenedDuringTheTakeJoinsIt(t *testing.T) {
	set := patchbay(t)
	set("")
	carla := config.Channel{Name: "carla", Type: "software", AudioMode: "stereo", Match: []string{"jack:^Carla$"}, Role: "instrument"}
	r := NewPipeWireRecorder(&config.Config{Channels: []config.Channel{guitar, carla}}, nil)
	r.monitorInterval = 20 * time.Millisecond
	opened := make(chan struct{})
	r.listNodes = func() ([]OutputNode, error) {
		if !closed(opened) {
			return nil, nil
		}
		return []OutputNode{{ID: 49, Name: "Carla", JACK: true, Running: true, Ports: []string{"Carla:out1", "Carla:out2"}}}, nil
	}
	r.status, r.session = StatusRecording, &SessionInfo{NotConnected: []string{"guitar", "carla"}}
	links := r.buildConnectionMap(r.sessionChannels())
	if len(links) != 3 {
		t.Fatalf("carla is forgotten: %v", links)
	}
	stop := make(chan struct{})
	defer close(stop)
	go r.linkInstruments(links, stop)
	notConnected := func(want ...string) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			_, s := r.GetStatus()
			if len(s.NotConnected)+len(want) == 0 || reflect.DeepEqual(s.NotConnected, want) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("not connected %v, want %v", s.NotConnected, want)
			}
		}
	}
	time.Sleep(200 * time.Millisecond)
	notConnected("guitar", "carla")
	set("Carla:out1\nCarla:out2")
	close(opened)
	notConnected("guitar")
}

// Carla restarted during the take comes back with other port names: its new
// ports are linked, in its own inputs.
func TestAppRestartedDuringTheTakeJoinsItAgain(t *testing.T) {
	set := patchbay(t)
	set("Carla:out1\nCarla:out2")
	carla := config.Channel{Name: "carla", Type: "software", AudioMode: "stereo", Match: []string{"jack:^Carla"}, Role: "instrument"}
	r := NewPipeWireRecorder(&config.Config{Channels: []config.Channel{guitar, carla}}, nil)
	r.monitorInterval = 20 * time.Millisecond
	var name atomic.Value
	name.Store("Carla")
	r.listNodes = func() ([]OutputNode, error) {
		n := name.Load().(string)
		if n == "" {
			return nil, nil
		}
		return []OutputNode{{ID: 49, Name: n, JACK: true, Running: true, Ports: []string{n + ":out1", n + ":out2"}}}, nil
	}
	r.status, r.session = StatusRecording, &SessionInfo{NotConnected: []string{"guitar"}}
	channels, _ := r.resolveInstruments()
	stop := make(chan struct{})
	defer close(stop)
	go r.linkInstruments(r.buildConnectionMap(channels), stop)
	notConnected := func(when string, want ...string) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			_, s := r.GetStatus()
			if reflect.DeepEqual(s.NotConnected, want) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: not connected %v, want %v", when, s.NotConnected, want)
			}
		}
	}
	time.Sleep(200 * time.Millisecond)
	notConnected("at first", "guitar")
	name.Store("")
	set("")
	notConnected("closed", "guitar", "carla")
	set("Carla-01:out1\nCarla-01:out2")
	name.Store("Carla-01")
	notConnected("back under another name", "guitar")
}

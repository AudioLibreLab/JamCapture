package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/audio"
	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/testutil"
)

// A recording that breaks is kept and mixed, whole, and the next one is free.
func TestBrokenRecordingIsMixed(t *testing.T) {
	jcs, cfg, rec := newSessionServiceRec(t)
	cfg.AutoMix = true
	cfg.Channels = []config.Channel{
		{Name: "guitar", Type: "hardware", AudioMode: "mono", Volume: 1, Sources: []string{"in"}},
		{Name: config.BackingTrackName, Type: "software", Role: "backing", Volume: 1},
	}
	jcs.SetTakesMode(true, false)
	song, err := jcs.StartReady("Blues")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(testutil.BackingMKV(t, t.TempDir(), testutil.TwoSongs), filepath.Join(cfg.Output.Directory, song+".mkv")); err != nil {
		t.Fatal(err)
	}
	rec.status = audio.StatusError
	rec.failure = "it stopped by itself after 0:12. What was recorded is kept."
	jcs.recordingBroken(audio.Broken{Song: song, Kept: true})
	if got, want := listDir(t, cfg.Output.Directory), "Blues.flac,Blues.mkv"; got != want {
		t.Errorf("files = %s, want %s", got, want)
	}
	if status, _ := jcs.GetRecordingStatus(); status != StatusError || jcs.GetLastError() != "Recording failed: "+rec.failure {
		t.Errorf("status %s, %q", status, jcs.GetLastError())
	}
	if jcs.armedAuto || jcs.currentSong != "" {
		t.Errorf("the session goes on: auto takes %v, song %q", jcs.armedAuto, jcs.currentSong)
	}
	if _, err := jcs.TrashRecording(song); err != nil {
		t.Errorf("cannot be deleted: %v", err)
	}
}

// A new session may begin while the broken one is still being mixed.
func TestBrokenRecordingLeavesTheNextSessionAlone(t *testing.T) {
	jcs, _, _ := newSessionServiceRec(t)
	jcs.SetTakesMode(true, false)
	if _, err := jcs.StartReady("next"); err != nil {
		t.Fatal(err)
	}
	jcs.recordingBroken(audio.Broken{Song: "Blues", Kept: false})
	if !jcs.armedAuto || jcs.currentSong != "next" {
		t.Errorf("auto takes %v, song %q", jcs.armedAuto, jcs.currentSong)
	}
}

// The recorder really is told whom to call, after a change of profile too.
func TestRecorderTellsTheServiceItBroke(t *testing.T) {
	var got func(audio.Broken)
	tell := &tellingRecorder{set: func(f func(audio.Broken)) { got = f }}
	jcs, _, _ := newSessionServiceRec(t)
	jcs.watch(tell)
	if got == nil {
		t.Fatal("nobody is called")
	}
	jcs.currentSong = "Blues"
	got(audio.Broken{Song: "Blues"})
	for deadline := time.Now().Add(2 * time.Second); jcs.CurrentSongName() == "Blues"; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("not handled")
		}
	}
	if _, ok := New(newTestConfig(t), "", nil).(*JamCaptureService).recorder.(brokenTeller); !ok {
		t.Error("the PipeWire recorder does not tell when it breaks")
	}
}

type tellingRecorder struct {
	fakeRecorder
	set func(func(audio.Broken))
}

func (r *tellingRecorder) OnBroken(f func(audio.Broken)) { r.set(f) }

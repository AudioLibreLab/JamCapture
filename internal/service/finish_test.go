package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/audio"
	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/testutil"
)

// JamCapture is closed: the take under way is ended as with STOP.
func TestFinishSession(t *testing.T) {
	jcs, cfg, rec := newSessionServiceRec(t)
	cfg.AutoMix = true
	cfg.Channels = []config.Channel{
		{Name: "guitar", Type: "hardware", AudioMode: "mono", Volume: 1, Sources: []string{"in"}},
		{Name: config.BackingTrackName, Type: "software", Role: "backing", Volume: 1},
	}
	stops, cancels := 0, 0
	rec.onStop = func() { stops++; rec.status = audio.StatusStandby }
	rec.onCancel = func() { cancels++ }

	jcs.FinishSession() // at rest: nothing
	if stops+cancels != 0 {
		t.Fatalf("%d stops, %d cancels at rest", stops, cancels)
	}
	rec.status = audio.StatusReady
	jcs.FinishSession()
	if stops != 0 || cancels != 1 {
		t.Errorf("waiting for an instrument: %d stops, %d cancels", stops, cancels)
	}
	rec.status = ""
	song, err := jcs.StartReady("Blues")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(testutil.BackingMKV(t, t.TempDir(), testutil.TwoSongs), filepath.Join(cfg.Output.Directory, song+".mkv")); err != nil {
		t.Fatal(err)
	}
	rec.status = audio.StatusRecording
	jcs.FinishSession()
	if got, want := listDir(t, cfg.Output.Directory), "Blues.flac,Blues.mkv"; stops != 1 || got != want {
		t.Errorf("%d stops, files %s, want %s", stops, got, want)
	}
}

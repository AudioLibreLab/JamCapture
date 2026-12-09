package service

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/audio"
	"github.com/audiolibrelab/jamcapture/internal/config"
)

// makeTwoSongsMKV writes <dir>/song.mkv: track "guitar" (constant sine) and
// track "backingtrack" with two 15 s songs separated by 8 s of silence.
func makeTwoSongsMKV(t *testing.T, dir string) string {
	t.Helper()
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Fatalf("%s is required for these tests: %v", bin, err)
		}
	}
	out := filepath.Join(dir, "song.mkv")
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "sine=f=440:d=46:sample_rate=48000",
		"-f", "lavfi", "-i", "aevalsrc='if(between(t,0,15)+between(t,23,38),0.5*sin(2*PI*220*t),0)':d=46:s=48000",
		"-map", "0", "-map", "1", "-c:a", "flac",
		"-metadata:s:a:0", "title=guitar", "-metadata:s:a:1", "title=backingtrack",
		"-y", out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building test MKV: %v\n%s", err, b)
	}
	return out
}

// makeInstrumentAndTwoSongsMKV writes <dir>/song.mkv with tracks guitar,
// carla (a software instrument playing all along) and backing (two songs).
func makeInstrumentAndTwoSongsMKV(t *testing.T, dir string) {
	t.Helper()
	out := filepath.Join(dir, "song.mkv")
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "sine=f=440:d=46:sample_rate=48000",
		"-f", "lavfi", "-i", "sine=f=330:d=46:sample_rate=48000",
		"-f", "lavfi", "-i", "aevalsrc='if(between(t,0,15)+between(t,23,38),0.5*sin(2*PI*220*t),0)':d=46:s=48000",
		"-map", "0", "-map", "1", "-map", "2", "-c:a", "flac",
		"-metadata:s:a:0", "title=guitar", "-metadata:s:a:1", "title=carla", "-metadata:s:a:2", "title=backingtrack",
		"-y", out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building test MKV: %v\n%s", err, b)
	}
}

// A software instrument (Carla) plays through the silence between songs:
// only the backing track tells where the takes are.
func TestSplitTakesUsesBackingTrackOnly(t *testing.T) {
	cfg := newTestConfig(t)
	cfg.Channels = []config.Channel{
		{Name: "guitar", Type: "hardware", Role: "instrument"},
		{Name: "carla", Type: "software", Role: "instrument"},
		{Name: config.BackingTrackName, Type: "software", Role: "backing"},
	}
	makeInstrumentAndTwoSongsMKV(t, cfg.Output.Directory)
	svc := New(cfg, "", nil)

	got, err := svc.SplitTakes("song", false)
	if err != nil {
		t.Fatalf("SplitTakes: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("takes = %v, want 2", got)
	}
}

// A recording made with backing: {off: true} has no backing track.
func TestSplitTakesNoBackingTrack(t *testing.T) {
	cfg := newTestConfig(t)
	cfg.Channels = []config.Channel{{Name: "guitar", Type: "hardware", Role: "instrument"}}
	in := filepath.Join(cfg.Output.Directory, "solo.mkv")
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "sine=f=440:d=5:sample_rate=48000",
		"-c:a", "flac", "-metadata:s:a:0", "title=guitar", "-y", in)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	svc := New(cfg, "", nil)

	if _, err := svc.SplitTakes("solo", false); err == nil || !strings.Contains(err.Error(), "no backing track in this recording") {
		t.Fatalf("err = %v, want no backing track in this recording", err)
	}
	if _, err := os.Stat(in); err != nil {
		t.Fatal("original recording should be kept")
	}
	if !strings.Contains(svc.GetLastError(), "Auto takes failed") {
		t.Fatalf("last error = %q, want it to mention Auto takes failed", svc.GetLastError())
	}
}

func TestSplitTakesReturnsSongNames(t *testing.T) {
	cfg := newTestConfig(t)
	cfg.Channels = []config.Channel{
		{Name: "guitar", Type: "hardware"},
		{Name: "backingtrack", Type: "software"},
	}
	makeTwoSongsMKV(t, cfg.Output.Directory)
	svc := New(cfg, "", nil)

	got, err := svc.SplitTakes("song", false)
	if err != nil {
		t.Fatalf("SplitTakes: %v", err)
	}
	if strings.Join(got, ",") != "song-take01,song-take02" {
		t.Fatalf("takes = %v, want [song-take01 song-take02]", got)
	}
}

// A name whose full recording was split away still has takes on disk: it must
// not be handed out again, or the next split fails on <name>-take01.mkv.
func TestUniqueSongNameSkipsNamesWithTakes(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)
	if err := os.WriteFile(filepath.Join(cfg.Output.Directory, "jam-take01.mkv"), []byte("take"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := jcs.uniqueSongName("jam"); got != "jam_take2" {
		t.Fatalf("uniqueSongName(jam) = %q, want jam_take2", got)
	}
}

// fakeRecorder lets the service run a session without PipeWire.
// cancelErr/stopErr make CancelReady/Stop fail; onStop runs once the
// recorder is stopped, before Stop returns.
type fakeRecorder struct {
	cancelErr, stopErr error
	onStop             func()
	status             audio.Status // "" means STANDBY
}

func (*fakeRecorder) StartReady(string) error { return nil }
func (*fakeRecorder) StartRecording() error   { return nil }
func (f *fakeRecorder) CancelReady() error    { return f.cancelErr }
func (f *fakeRecorder) Stop() error {
	if f.stopErr != nil {
		return f.stopErr
	}
	if f.onStop != nil {
		hook := f.onStop
		f.onStop = nil
		hook()
	}
	return nil
}
func (f *fakeRecorder) GetStatus() (audio.Status, *audio.SessionInfo) {
	if f.status != "" {
		return f.status, nil
	}
	return audio.StatusStandby, nil
}
func (*fakeRecorder) GetChannelStatus() map[string]string { return nil }
func (*fakeRecorder) Cleanup() error                      { return nil }

func newSessionService(t *testing.T) (*JamCaptureService, *config.Config) {
	jcs, cfg, _ := newSessionServiceRec(t)
	return jcs, cfg
}

func newSessionServiceRec(t *testing.T) (*JamCaptureService, *config.Config, *fakeRecorder) {
	t.Helper()
	cfg := newTestConfig(t)
	cfg.Channels = []config.Channel{
		{Name: "guitar", Type: "hardware"},
		{Name: "backingtrack", Type: "software"},
	}
	jcs := New(cfg, "", nil).(*JamCaptureService)
	rec := &fakeRecorder{}
	jcs.recorder = rec
	return jcs, cfg, rec
}

// recordSession runs StartReady, writes the "recording", then StopSession.
func recordSession(t *testing.T, jcs *JamCaptureService, cfg *config.Config, between func()) StopResult {
	t.Helper()
	song, err := jcs.StartReady("song")
	if err != nil {
		t.Fatalf("StartReady: %v", err)
	}
	if between != nil {
		between()
	}
	if err := os.Rename(makeTwoSongsMKV(t, t.TempDir()), filepath.Join(cfg.Output.Directory, song+".mkv")); err != nil {
		t.Fatal(err)
	}
	res, err := jcs.StopSession()
	if err != nil {
		t.Fatalf("StopSession: %v", err)
	}
	return res
}

func TestStopSessionSplitsWhenArmed(t *testing.T) {
	jcs, cfg := newSessionService(t)
	jcs.SetTakesMode(true, false)
	res := recordSession(t, jcs, cfg, nil)
	if res.Song != "song" || strings.Join(res.Takes, ",") != "song-take01,song-take02" || res.TakesErr != nil {
		t.Fatalf("result = %+v, want song split into 2 takes", res)
	}
}

// The mode is captured when the session starts: switching it on during a
// session started without it (e.g. from the tray) must not split that session.
func TestStopSessionUsesModeAtStart(t *testing.T) {
	jcs, cfg := newSessionService(t)
	res := recordSession(t, jcs, cfg, func() { jcs.SetTakesMode(true, false) })
	if len(res.Takes) != 0 {
		t.Fatalf("takes = %v, want none: the session was not armed at start", res.Takes)
	}
	if _, err := os.Stat(filepath.Join(cfg.Output.Directory, "song.mkv")); err != nil {
		t.Fatal("full recording should be kept")
	}
}

func TestStopSessionArmedThenModeOff(t *testing.T) {
	jcs, cfg := newSessionService(t)
	jcs.SetTakesMode(true, true)
	res := recordSession(t, jcs, cfg, func() { jcs.SetTakesMode(false, false) })
	if len(res.Takes) != 2 {
		t.Fatalf("takes = %v, want 2: the session was armed at start", res.Takes)
	}
	if _, err := os.Stat(filepath.Join(cfg.Output.Directory, "song.mkv")); err != nil {
		t.Fatal("keep full was on at start: full recording should be kept")
	}
}

// Copilot #1: a session started (mode off) right after the recorder stops,
// before StopSession reads the armed mode, must not change how the stopped
// session is handled.
func TestStopSessionIgnoresSessionStartedDuringStop(t *testing.T) {
	jcs, cfg, rec := newSessionServiceRec(t)
	jcs.SetTakesMode(true, false)
	rec.onStop = func() {
		jcs.SetTakesMode(false, false)
		if _, err := jcs.StartReady("next"); err != nil {
			t.Errorf("StartReady next: %v", err)
		}
	}
	res := recordSession(t, jcs, cfg, nil)
	if len(res.Takes) != 2 {
		t.Fatalf("takes = %v, want 2: the stopped session was armed", res.Takes)
	}
}

// Copilot #1: a failed stop keeps the session armed.
func TestStopSessionFailedStopKeepsArmed(t *testing.T) {
	jcs, cfg, rec := newSessionServiceRec(t)
	jcs.SetTakesMode(true, false)
	rec.stopErr = errors.New("busy")
	res := recordSession(t, jcs, cfg, func() {
		if _, err := jcs.StopSession(); err == nil {
			t.Error("StopSession should fail")
		}
		rec.stopErr = nil
	})
	if len(res.Takes) != 2 {
		t.Fatalf("takes = %v, want 2 after a failed then successful stop", res.Takes)
	}
}

// Copilot #2: a refused cancel (already recording) keeps the session armed.
func TestCancelReadyFailedKeepsArmed(t *testing.T) {
	jcs, cfg, rec := newSessionServiceRec(t)
	jcs.SetTakesMode(true, false)
	rec.cancelErr = errors.New("already recording")
	res := recordSession(t, jcs, cfg, func() {
		if err := jcs.CancelReady(); err == nil {
			t.Error("CancelReady should fail")
		}
	})
	if len(res.Takes) != 2 {
		t.Fatalf("takes = %v, want 2: the refused cancel must not disarm", res.Takes)
	}
}

// Copilot #3: the name stays taken while any take remains, not only take01.
func TestUniqueSongNameSkipsNamesWithLaterTakeOnly(t *testing.T) {
	jcs, cfg := newSessionService(t)
	if err := os.WriteFile(filepath.Join(cfg.Output.Directory, "song-take02.mkv"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := jcs.uniqueSongName("song"); got == "song" {
		t.Fatalf("uniqueSongName = %q, want a new name while song-take02.mkv exists", got)
	}
}

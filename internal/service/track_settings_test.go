package service

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func settingsOf(t *testing.T, s *JamCaptureService, name string) TrackSettings {
	t.Helper()
	list, err := s.ListBackingtracks()
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range list {
		if b.Name == name {
			return b.Settings
		}
	}
	t.Fatalf("no backing track %q", name)
	return TrackSettings{}
}

var passage = TrackSettings{Loop: TrackLoop{Enabled: true, Start: 33.505, End: 77.039}, Speed: 70}

func mustSet(t *testing.T, s *JamCaptureService, name string, set TrackSettings) {
	t.Helper()
	if err := s.SetTrackSettings(name, set); err != nil {
		t.Fatal(err)
	}
}

func TestTrackSettingsSavedAndKept(t *testing.T) {
	cfg := newTestConfig(t)
	s := New(cfg, "", nil).(*JamCaptureService)
	backingDir(t, cfg, "A.mp3", "B.mp3")
	if got := settingsOf(t, s, "A.mp3"); !reflect.DeepEqual(got, (TrackSettings{Speed: 100})) {
		t.Errorf("default settings = %+v, want no loop at 100 %%", got)
	}
	mustSet(t, s, "A.mp3", passage)
	if err := s.SetSelectedBackingtrack("B.mp3"); err != nil {
		t.Fatal(err)
	}
	// Read again by another process.
	again := New(cfg, "", nil).(*JamCaptureService)
	if got := settingsOf(t, again, "A.mp3"); !reflect.DeepEqual(got, passage) {
		t.Errorf("after choosing another track: %+v, want %+v", got, passage)
	}
	if got := settingsOf(t, again, "B.mp3"); !reflect.DeepEqual(got, (TrackSettings{Speed: 100})) {
		t.Errorf("other track = %+v, want the default", got)
	}
	if got := currentBacking(t, again); got != "B.mp3" {
		t.Errorf("current = %q, want B.mp3", got)
	}
	mustSet(t, s, "A.mp3", TrackSettings{Speed: 90})
	if got := currentBacking(t, s); got != "B.mp3" {
		t.Errorf("current after a setting = %q, want B.mp3", got)
	}
}

func TestTrackSettingsOldFile(t *testing.T) {
	cfg := newTestConfig(t)
	s := New(cfg, "", nil).(*JamCaptureService)
	dir := backingDir(t, cfg, "A.mp3")
	os.WriteFile(filepath.Join(dir, "conf.yaml"), []byte("selected_backingtrack: A.mp3\nlast_updated: x\n"), 0644)
	if got := currentBacking(t, s); got != "A.mp3" {
		t.Errorf("current = %q, want A.mp3", got)
	}
	if got := settingsOf(t, s, "A.mp3"); !reflect.DeepEqual(got, (TrackSettings{Speed: 100})) {
		t.Errorf("settings = %+v, want the default", got)
	}
}

func TestTrackSettingsFollowTheFile(t *testing.T) {
	cfg := newTestConfig(t)
	s := New(cfg, "", nil).(*JamCaptureService)
	for _, f := range []string{"Jam.mkv", "Jam.flac", "Jam-take01.flac"} {
		writeFile(t, cfg.Output.Directory, f)
	}
	dir := backingDir(t, cfg, "Jam.flac", "Jam-take01.flac")
	mustSet(t, s, "Jam-take01.flac", passage)
	mustSet(t, s, "Jam.flac", TrackSettings{Speed: 80})
	if err := s.RenameRecording("Jam", "Blues"); err != nil {
		t.Fatal(err)
	}
	if got := settingsOf(t, s, "Blues-take01.flac"); !reflect.DeepEqual(got, passage) {
		t.Errorf("after a rename: %+v, want %+v", got, passage)
	}
	// Mixed again, in another format.
	writeFile(t, cfg.Output.Directory, "Blues.wav")
	if err := s.refreshBackingCopy("Blues.wav"); err != nil {
		t.Fatal(err)
	}
	if got := settingsOf(t, s, "Blues.wav"); got.Speed != 80 {
		t.Errorf("after a remix in another format: %+v, want 80 %%", got)
	}
	// Back from the trash, or added again: as it was left.
	if _, err := s.TrashBackingtrack("Blues-take01.flac"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "Blues-take01.flac")
	if got := settingsOf(t, s, "Blues-take01.flac"); !reflect.DeepEqual(got, passage) {
		t.Errorf("after the trash: %+v, want %+v", got, passage)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "conf.yaml"))
	if strings.Contains(string(data), "Jam") || strings.Contains(string(data), "Blues.flac") {
		t.Errorf("conf.yaml keeps old names:\n%s", data)
	}
}

func TestTrackPitchRemembered(t *testing.T) {
	cfg := newTestConfig(t)
	s := New(cfg, "", nil).(*JamCaptureService)
	dir := backingDir(t, cfg, "A.mp3", "Old.mp3")
	want := TrackSettings{Speed: 80, Transpose: -12, Tune: 50}
	mustSet(t, s, "A.mp3", want)
	if got := settingsOf(t, New(cfg, "", nil).(*JamCaptureService), "A.mp3"); !reflect.DeepEqual(got, want) {
		t.Errorf("after a restart: %+v, want %+v", got, want)
	}
	// Written before the pitch existed: the original key.
	old := "tracks:\n  Old.mp3:\n    loop: {enabled: true, start: 1, end: 2}\n    speed: 70\n"
	if err := os.WriteFile(filepath.Join(dir, "conf.yaml"), []byte(old), 0644); err != nil {
		t.Fatal(err)
	}
	if got := settingsOf(t, s, "Old.mp3"); !reflect.DeepEqual(got, (TrackSettings{Speed: 70, Loop: TrackLoop{Enabled: true, Start: 1, End: 2}})) {
		t.Errorf("settings of an older version: %+v", got)
	}
}

func TestTrackSettingsRefused(t *testing.T) {
	cfg := newTestConfig(t)
	s := New(cfg, "", nil).(*JamCaptureService)
	backingDir(t, cfg, "A.mp3")
	mustSet(t, s, "A.mp3", passage)
	loop := func(start, end float64) TrackSettings {
		return TrackSettings{Speed: 100, Loop: TrackLoop{Start: start, End: end}}
	}
	for name, set := range map[string]TrackSettings{
		"speed 45": {Speed: 45}, "speed 101": {Speed: 101}, "speed 72": {Speed: 72}, "no speed": {},
		"13 semitones": {Speed: 100, Transpose: 13}, "-13 semitones": {Speed: 100, Transpose: -13},
		"51 cents": {Speed: 100, Tune: 51}, "-51 cents": {Speed: 100, Tune: -51},
		"start < 0": loop(-1, 5), "too short": loop(5, 5.04), "reversed": loop(5, 3), "endless": loop(5, math.Inf(1)), "not a number": loop(math.NaN(), 5),
	} {
		if err := s.SetTrackSettings("A.mp3", set); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	for _, name := range []string{"No.mp3", "../A.mp3", "", "conf.yaml"} {
		if err := s.SetTrackSettings(name, passage); err == nil {
			t.Errorf("file %q accepted", name)
		}
	}
	if got := settingsOf(t, s, "A.mp3"); !reflect.DeepEqual(got, passage) {
		t.Errorf("settings changed by a refused one: %+v", got)
	}
	if err := s.SetTrackSettings("A.mp3", loop(5, 5.05)); err != nil {
		t.Errorf("50 ms refused: %v", err)
	}
}

// A file damaged by hand is set aside, never silently overwritten.
func TestDamagedBackingConfigSetAside(t *testing.T) {
	cfg := newTestConfig(t)
	s := New(cfg, "", nil).(*JamCaptureService)
	dir := backingDir(t, cfg, "A.mp3")
	os.WriteFile(filepath.Join(dir, "conf.yaml"), []byte("tracks: [oops"), 0644)
	if got := settingsOf(t, s, "A.mp3"); got.Speed != 100 {
		t.Errorf("settings = %+v, want the default", got)
	}
	if err := s.SetSelectedBackingtrack("A.mp3"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "conf.yaml.broken")); string(data) != "tracks: [oops" {
		t.Errorf("damaged file not kept: %q", data)
	}
	if got := currentBacking(t, s); got != "A.mp3" {
		t.Errorf("current = %q, want A.mp3", got)
	}
}

// Nor does it stop a remix halfway.
func TestDamagedBackingConfigRemix(t *testing.T) {
	cfg := newTestConfig(t)
	s := New(cfg, "", nil).(*JamCaptureService)
	writeFile(t, cfg.Output.Directory, "Jam.flac")
	writeFile(t, cfg.Output.Directory, "Jam.wav")
	dir := backingDir(t, cfg, "Jam.flac")
	os.WriteFile(filepath.Join(dir, "conf.yaml"), []byte("tracks: [oops"), 0644)
	if err := s.refreshBackingCopy("Jam.wav"); err != nil {
		t.Error(err)
	}
	if got := listDir(t, dir); got != "Jam.wav,conf.yaml" {
		t.Errorf("backing tracks = %s, want the new mix only", got)
	}
}

func TestConcurrentTrackSettingsAllKept(t *testing.T) {
	cfg := newTestConfig(t)
	s := New(cfg, "", nil).(*JamCaptureService)
	var names []string
	for i := range 8 {
		names = append(names, fmt.Sprintf("T%d.mp3", i))
	}
	backingDir(t, cfg, names...)
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.SetTrackSettings(name, TrackSettings{Speed: 50 + 5*i}); err != nil {
				t.Error(err)
			}
			s.ListBackingtracks()
		}()
	}
	wg.Wait()
	for i, name := range names {
		if got := settingsOf(t, s, name); got.Speed != 50+5*i {
			t.Errorf("%s at %d %%, want %d", name, got.Speed, 50+5*i)
		}
	}
}

// REC on a backing track is one recording, and the saved Auto takes
// setting is left alone.
func TestSingleSessionIsNotSplit(t *testing.T) {
	armed := func(s *JamCaptureService) [2]bool {
		s.takesMu.Lock()
		defer s.takesMu.Unlock()
		return [2]bool{s.armedAuto, s.armedKeepFull}
	}
	s, _, _ := newSessionServiceRec(t)
	s.SetTakesMode(true, true)
	if _, err := s.StartReadySingle("Blues"); err != nil {
		t.Fatal(err)
	}
	if got := armed(s); got != [2]bool{} {
		t.Errorf("single session armed %v, want nothing", got)
	}
	if auto, keep := s.TakesMode(); !auto || !keep {
		t.Errorf("saved mode = %v, %v; want on, on", auto, keep)
	}
	if _, err := s.StartReady("Blues"); err != nil {
		t.Fatal(err)
	}
	if got := armed(s); got != [2]bool{true, true} {
		t.Errorf("next session armed %v, want both", got)
	}
}

// The backing tracks are not equally loud: each one has its volume.
func TestTrackVolume(t *testing.T) {
	cfg := newTestConfig(t)
	s := New(cfg, "", nil).(*JamCaptureService)
	backingDir(t, cfg, "A.mp3", "B.mp3")
	mustSet(t, s, "A.mp3", TrackSettings{Speed: 100, Volume: 45})
	again := New(cfg, "", nil).(*JamCaptureService)
	if a, b := settingsOf(t, again, "A.mp3").Volume, settingsOf(t, again, "B.mp3").Volume; a != 45 || b != 0 {
		t.Errorf("volumes = %d and %d, want 45 and none", a, b)
	}
	// A page opened before the update does not know the volume.
	mustSet(t, s, "A.mp3", TrackSettings{Speed: 80})
	if got := settingsOf(t, s, "A.mp3"); got.Volume != 45 || got.Speed != 80 {
		t.Errorf("after a request without a volume: %+v, want 45 %% kept", got)
	}
	mustSet(t, s, "A.mp3", TrackSettings{Speed: 80, Volume: 200})
	for _, volume := range []int{-5, 1, 4, 201, 400} {
		if err := s.SetTrackSettings("A.mp3", TrackSettings{Speed: 100, Volume: volume}); err == nil {
			t.Errorf("volume %d accepted", volume)
		}
	}
}

// The whole song has its own speed, as each loop has.
func TestSongSpeed(t *testing.T) {
	cfg := newTestConfig(t)
	s := New(cfg, "", nil).(*JamCaptureService)
	backingDir(t, cfg, "A.mp3")
	mustSet(t, s, "A.mp3", TrackSettings{Speed: 70, SongSpeed: 85})
	mustSet(t, s, "A.mp3", TrackSettings{Speed: 60}) // a page that does not know it
	if got := settingsOf(t, s, "A.mp3"); got.SongSpeed != 85 || got.Speed != 60 {
		t.Errorf("settings = %+v, want the song at 85 %%, played at 60", got)
	}
	for _, speed := range []int{-5, 10, 72, 105} {
		if err := s.SetTrackSettings("A.mp3", TrackSettings{Speed: 100, SongSpeed: speed}); err == nil {
			t.Errorf("song speed %d accepted", speed)
		}
	}
}

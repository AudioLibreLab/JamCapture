package service

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/audio"
	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/testutil"
	"github.com/audiolibrelab/jamcapture/internal/util"
)

func TestMixVolumesRemembered(t *testing.T) {
	s, cfg, _ := newSessionServiceRec(t)
	cfg.Channels = []config.Channel{
		{Name: "guitar", Type: "hardware", AudioMode: "mono", Volume: 1, Sources: []string{"in"}},
		{Name: config.BackingTrackName, Type: "software", Role: "backing", Volume: 1},
	}
	testutil.BackingMKV(t, cfg.Output.Directory, testutil.TwoSongs)
	if got := s.SavedMix("song.mkv"); got != nil {
		t.Errorf("never mixed: %+v", got)
	}
	volumes := map[string]float64{"guitar": 1.6, "backingtrack": 0.8}
	if err := s.MixWithTrackAndGlobalVolumes("song.mkv", volumes, 1.2); err != nil {
		t.Fatal(err)
	}
	want := &MixSettings{Tracks: volumes, Global: 1.2}
	// Also after a restart.
	if got := New(cfg, "", nil).(*JamCaptureService).SavedMix("song.mkv"); !reflect.DeepEqual(got, want) {
		t.Errorf("saved %+v, want %+v", got, want)
	}
	if err := s.MixWithTrackAndGlobalVolumes("Gone.mkv", map[string]float64{"guitar": 1}, 1); err == nil {
		t.Fatal("mixed a missing file")
	}
	if got := s.SavedMix("Gone.mkv"); got != nil {
		t.Errorf("saved after a failure: %+v", got)
	}
}

func TestMixVolumesFollowTheSong(t *testing.T) {
	cfg := newTestConfig(t)
	dir := cfg.Output.Directory
	s := New(cfg, "", nil).(*JamCaptureService)
	set := func(v float64) MixSettings { return MixSettings{Tracks: map[string]float64{"guitar": v}, Global: 1.5} }
	for i, name := range []string{"Blues.mkv", "Blues-take01.mkv", "Other.mkv", "Byhand.mkv"} {
		writeFile(t, dir, name)
		s.saveMix(name, set(float64(i)))
	}
	is := func(when, name string, want any) {
		t.Helper()
		var got any
		if saved := s.SavedMix(name); saved != nil {
			got = saved.Tracks["guitar"]
		}
		if got != want {
			t.Errorf("%s, %s: %v, want %v", when, name, got, want)
		}
	}
	if err := s.RenameRecording("Blues", "Slow"); err != nil {
		t.Fatal(err)
	}
	is("renamed", "Slow.mkv", 0.0)
	is("renamed", "Slow-take01.mkv", 1.0)
	is("renamed", "Blues.mkv", nil)
	is("renamed", "Other.mkv", 2.0)

	os.Remove(filepath.Join(dir, "Byhand.mkv"))
	if _, err := s.TrashRecording("Slow"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Slow.mkv", "Slow-take01.mkv", "Byhand.mkv"} {
		writeFile(t, dir, name) // another recording of that name
		is("deleted", name, nil)
	}
	is("deleted", "Other.mkv", 2.0)
}

func TestMixVolumesDamagedFile(t *testing.T) {
	cfg := newTestConfig(t)
	dir := cfg.Output.Directory
	s := New(cfg, "", nil).(*JamCaptureService)
	writeFile(t, dir, "Blues.mkv")
	os.WriteFile(filepath.Join(dir, mixSettingsFile), []byte("mixes: [oops"), 0644)
	if got := s.SavedMix("Blues.mkv"); got != nil {
		t.Errorf("from a damaged file: %+v", got)
	}
	s.saveMix("Blues.mkv", MixSettings{Tracks: map[string]float64{"guitar": math.NaN()}, Global: 1})
	if got := listDir(t, dir); got != "Blues.mkv,mixes.yaml" {
		t.Errorf("a wrong volume was saved: %s", got)
	}
	s.saveMix("Blues.mkv", MixSettings{Tracks: map[string]float64{"guitar": 1}, Global: 1})
	if got := listDir(t, dir); got != "Blues.mkv,mixes.yaml,mixes.yaml.broken" || s.SavedMix("Blues.mkv") == nil {
		t.Errorf("files = %s, saved %+v", got, s.SavedMix("Blues.mkv"))
	}
}

// A recording never mixed by hand costs no file.
func TestNoMixSettingsFileForNothing(t *testing.T) {
	cfg := newTestConfig(t)
	s := New(cfg, "", nil).(*JamCaptureService)
	writeFile(t, cfg.Output.Directory, "Blues.mkv")
	if err := s.RenameRecording("Blues", "Slow"); err != nil {
		t.Fatal(err)
	}
	if got := listDir(t, cfg.Output.Directory); got != "Slow.mkv" {
		t.Errorf("files = %s", got)
	}
}

// The file of the song being recorded is not finished: no mix of it.
func TestRemixRefusesSongInSession(t *testing.T) {
	jcs, _, rec := newSessionServiceRec(t)
	song, err := jcs.StartReady("Blues")
	if err != nil {
		t.Fatal(err)
	}
	rec.status = audio.StatusRecording
	volumes := map[string]float64{"guitar": 1}
	for name, mix := range map[string]func(string) error{
		"with a global volume":    func(f string) error { return jcs.MixWithTrackAndGlobalVolumes(f, volumes, 1) },
		"without a global volume": func(f string) error { return jcs.MixWithTrackVolumes(f, volumes) },
	} {
		if err := mix(song + ".mkv"); !errors.Is(err, ErrSongInSession) {
			t.Errorf("%s: %v, want ErrSongInSession", name, err)
		}
		if err := mix("Other.mkv"); err == nil || errors.Is(err, ErrSongInSession) {
			t.Errorf("%s, another song: %v, want only that it is not there", name, err)
		}
	}
}

// A file copied by hand keeps its name: the remix is of that one, not of the
// song whose name is the same once cleaned.
func TestRemixOfAFileWithSpecialCharacters(t *testing.T) {
	for _, song := range []string{"Blues #2", "50% off", `L'été "live"`, "A+B & C?"} {
		t.Run(song, func(t *testing.T) {
			s, cfg, _ := newSessionServiceRec(t)
			dir := cfg.Output.Directory
			tracks := testutil.BackingMKV(t, t.TempDir(), testutil.TwoSongs)
			data, err := os.ReadFile(tracks)
			if err != nil {
				t.Fatal(err)
			}
			twin := util.CleanFileName(song)
			for _, name := range []string{song + ".mkv", twin + ".mkv"} {
				if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			writeFile(t, dir, twin+".flac")
			before, _ := os.ReadFile(filepath.Join(dir, twin+".flac"))
			if err := s.MixWithTrackAndGlobalVolumes(song+".mkv", map[string]float64{"guitar": 1}, 1); err != nil {
				t.Fatal(err)
			}
			if info, err := os.Stat(filepath.Join(dir, song+".flac")); err != nil || info.Size() < 1000 {
				t.Errorf("its mix: %v, %v", info, err)
			}
			if after, _ := os.ReadFile(filepath.Join(dir, twin+".flac")); string(after) != string(before) {
				t.Errorf("the mix of %q was replaced", twin)
			}
		})
	}
}

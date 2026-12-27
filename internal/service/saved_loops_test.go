package service

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSavedLoops(t *testing.T) {
	cfg := newTestConfig(t)
	s := New(cfg, "", nil).(*JamCaptureService)
	dir := backingDir(t, cfg, "A.mp3")
	loops := []SavedLoop{{"Intro", 0, 12.5, 100}, {"Solo d'été", 62.5, 74.31, 60}}
	set := passage
	set.Loops = loops
	mustSet(t, s, "A.mp3", set)
	again := New(cfg, "", nil).(*JamCaptureService)
	if got := settingsOf(t, again, "A.mp3"); !reflect.DeepEqual(got, set) {
		t.Errorf("read again: %+v, want %+v", got, set)
	}

	// Without loops in the request, as a page opened before: they stay.
	mustSet(t, s, "A.mp3", TrackSettings{Speed: 90})
	if got := settingsOf(t, s, "A.mp3"); got.Speed != 90 || !reflect.DeepEqual(got.Loops, loops) {
		t.Errorf("a request without loops: %+v", got)
	}
	// An empty list removes them all.
	mustSet(t, s, "A.mp3", TrackSettings{Speed: 90, Loops: []SavedLoop{}})
	if got := settingsOf(t, s, "A.mp3"); len(got.Loops) != 0 {
		t.Errorf("not removed: %+v", got)
	}

	// Edited by hand into nonsense: ignored, and the next change is kept.
	conf := "tracks:\n  A.mp3:\n    speed: 80\n    loops: [{name: X, start: .nan, end: 3, speed: 100}]\n"
	if err := os.WriteFile(filepath.Join(dir, "conf.yaml"), []byte(conf), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := settingsOf(t, s, "A.mp3"); !reflect.DeepEqual(got, defaultTrackSettings) {
		t.Errorf("damaged loops: %+v", got)
	}
	mustSet(t, s, "A.mp3", TrackSettings{Speed: 70})
	if got := settingsOf(t, s, "A.mp3"); got.Speed != 70 {
		t.Errorf("after damaged loops: %+v", got)
	}
}

func TestSavedLoopsRefused(t *testing.T) {
	cfg := newTestConfig(t)
	s := New(cfg, "", nil).(*JamCaptureService)
	backingDir(t, cfg, "A.mp3")
	many := make([]SavedLoop, 51)
	for i := range many {
		many[i] = SavedLoop{strings.Repeat("x", i%40+1) + string(rune('A'+i/40)), 1, 2, 100}
	}
	for what, loops := range map[string][]SavedLoop{
		"no name": {{"", 1, 2, 100}}, "spaces": {{"  ", 1, 2, 100}}, "long name": {{strings.Repeat("é", 41), 1, 2, 100}},
		"line break": {{"a\nb", 1, 2, 100}}, "same name": {{"A", 1, 2, 100}, {"A", 3, 4, 100}},
		"no passage": {{"A", 0, 0, 100}}, "reversed": {{"A", 2, 1, 100}}, "endless": {{"A", 1, math.Inf(1), 100}},
		"not a number": {{"A", math.NaN(), 2, 100}}, "speed": {{"A", 1, 2, 10}}, "too many": many,
	} {
		if err := s.SetTrackSettings("A.mp3", TrackSettings{Speed: 100, Loops: loops}); err == nil {
			t.Errorf("%s: accepted", what)
		}
	}
	if err := s.SetTrackSettings("A.mp3", TrackSettings{Speed: 100, Loops: []SavedLoop{{strings.Repeat("é", 40), 1, 2, 100}}}); err != nil {
		t.Error(err)
	}
}

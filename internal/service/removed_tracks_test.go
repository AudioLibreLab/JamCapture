package service

import (
	"reflect"
	"testing"
)

// The record icon of a take, off then on: the loops placed by ear are back.
func TestLoopsSurviveTheBackingIcon(t *testing.T) {
	cfg := newTestConfig(t)
	s := New(cfg, "", nil).(*JamCaptureService)
	writeFile(t, cfg.Output.Directory, "Blues.flac")
	set := passage
	set.Loops = []SavedLoop{{"Solo", 1, 2, 60}}
	on := func(file string) {
		t.Helper()
		if err := s.ConvertRecordingToBackingtrack(file); err != nil {
			t.Fatal(err)
		}
	}
	off := func(file string) {
		t.Helper()
		if _, err := s.TrashBackingtrack(file); err != nil {
			t.Fatal(err)
		}
	}
	on("Blues.flac")
	mustSet(t, s, "Blues.flac", set)
	off("Blues.flac")
	on("Blues.flac")
	if got := settingsOf(t, s, "Blues.flac"); !reflect.DeepEqual(got, set) {
		t.Errorf("off then on: %+v, want %+v", got, set)
	}

	// Renamed while it is off.
	off("Blues.flac")
	if err := s.RenameRecording("Blues", "Slow blues"); err != nil {
		t.Fatal(err)
	}
	on("Slow blues.flac")
	if got := settingsOf(t, s, "Slow blues.flac"); !reflect.DeepEqual(got, set) {
		t.Errorf("renamed meanwhile: %+v", got)
	}

	// Deleted: another song of that name starts afresh.
	off("Slow blues.flac")
	if _, err := s.TrashRecording("Slow blues"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, cfg.Output.Directory, "Slow blues.flac")
	on("Slow blues.flac")
	if got := settingsOf(t, s, "Slow blues.flac"); !reflect.DeepEqual(got, defaultTrackSettings) {
		t.Errorf("another song has the loops of the deleted one: %+v", got)
	}
}

// An added file deleted, then added again, by a link or by hand: its loops are
// back, and stay when the page saves something else.
func TestLoopsComeBackWithAnAddedFile(t *testing.T) {
	for _, how := range []string{"link", "hand"} {
		s, cfg, _ := newSessionServiceRec(t)
		dir := backingDir(t, cfg, "Blues.mp3")
		set := passage
		set.Loops = []SavedLoop{{"Solo", 1, 2, 60}}
		mustSet(t, s, "Blues.mp3", set)
		for range 2 { // the second time without having touched anything
			if _, err := s.TrashBackingtrack("Blues.mp3"); err != nil {
				t.Fatal(err)
			}
			if how == "link" {
				s.links = &fakeLinks{name: "Blues.mp3"}
				if got := addLink(t, s); got.File != "Blues.mp3" {
					t.Fatalf("link: %+v", got)
				}
				set.Link = "https://example.com/a"
			} else {
				writeFile(t, dir, "Blues.mp3")
			}
			if got := settingsOf(t, s, "Blues.mp3"); !reflect.DeepEqual(got, set) {
				t.Errorf("%s: added again: %+v, want %+v", how, got, set)
			}
		}
		mustSet(t, s, "Blues.mp3", TrackSettings{Speed: 80})
		if got := settingsOf(t, s, "Blues.mp3"); got.Speed != 80 || !reflect.DeepEqual(got.Loops, set.Loops) {
			t.Errorf("%s: after another speed: %+v", how, got)
		}

		// Deleted for good: another file of that name starts afresh.
		if _, err := s.TrashBackingtrack("Blues.mp3"); err != nil {
			t.Fatal(err)
		}
		if err := s.ForgetTrackSettings("Blues.mp3"); err != nil {
			t.Fatal(err)
		}
		writeFile(t, dir, "Blues.mp3")
		if got := settingsOf(t, s, "Blues.mp3"); !reflect.DeepEqual(got, defaultTrackSettings) {
			t.Errorf("%s: forgotten: %+v", how, got)
		}
	}
}

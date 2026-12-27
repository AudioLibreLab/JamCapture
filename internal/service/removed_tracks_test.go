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

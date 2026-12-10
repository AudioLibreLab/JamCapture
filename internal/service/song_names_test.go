package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/audio"
)

func TestDatedSongName(t *testing.T) {
	at := time.Date(2026, 12, 10, 11, 22, 0, 0, time.Local)
	for name, want := range map[string]string{
		"cours251":               "cours251_20261210_112200",
		"Jam_20261209_195837":    "Jam_20261210_112200", // never two dates
		strings.Repeat("a", 100): strings.Repeat("a", 84) + "_20261210_112200",
		" ":                      " ", // still refused by StartReady
	} {
		got := DatedSongName(name, at)
		if got != want {
			t.Errorf("DatedSongName(%q) = %q, want %q", name, got, want)
		}
		if name != " " && validateFileName(got) != "" {
			t.Errorf("DatedSongName(%q) = %q is refused: %s", name, got, validateFileName(got))
		}
	}
}

const songNameConfig = `version: 2
active_config: p
definitions:
  channels:
    - {id: guitar, name: guitar, type: hardware, sources: ["in"], audio_mode: mono, volume: 1}
configs:
  p:
    channels: [{ref: guitar}]
supported_audio_extensions: [.flac]
`

// The name comes back after STOP and after a restart.
func TestSongNameRemembered(t *testing.T) {
	file := filepath.Join(t.TempDir(), "jamcapture.yaml")
	if err := os.WriteFile(file, []byte(songNameConfig), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := newTestConfig(t)
	jcs := New(cfg, file, nil).(*JamCaptureService)
	jcs.recorder = &fakeRecorder{}
	if got := jcs.SuggestedSongName(); got != "Jam" {
		t.Errorf("first suggestion = %q, want Jam", got)
	}
	if err := jcs.SetSongName("Blues"); err != nil {
		t.Fatal(err)
	}
	// A take named after its backing track does not replace it.
	if _, err := jcs.StartReady("cours251"); err != nil {
		t.Fatal(err)
	}
	if err := jcs.StopRecording(); err != nil {
		t.Fatal(err)
	}
	if got := jcs.SuggestedSongName(); got != "Blues" {
		t.Errorf("suggestion after STOP = %q, want Blues", got)
	}
	if got := New(cfg, file, nil).SuggestedSongName(); got != "Blues" {
		t.Errorf("suggestion after a restart = %q, want Blues", got)
	}
	if err := jcs.SetSongName("../etc"); err == nil {
		t.Error("invalid name accepted")
	}
	if err := jcs.SetSongName(""); err != nil || jcs.SuggestedSongName() != "Jam" {
		t.Errorf("cleared name: %v, suggestion %q, want Jam", err, jcs.SuggestedSongName())
	}
}

func listDir(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return strings.Join(names, ",")
}

func TestRenameRecordingMovesSongAndTakes(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)
	dir := cfg.Output.Directory
	for _, f := range []string{"Jam.mkv", "Jam.flac", "Jam-take01.flac", "Jam-take02.mkv", "Jamming.flac", "Jam.txt"} {
		writeFile(t, dir, f)
	}
	if err := jcs.RenameRecording("Jam", "Blues in A"); err != nil {
		t.Fatal(err)
	}
	want := "Blues in A-take01.flac,Blues in A-take02.mkv,Blues in A.flac,Blues in A.mkv,Jam.txt,Jamming.flac"
	if got := listDir(t, dir); got != want {
		t.Errorf("files = %s\nwant    %s", got, want)
	}
}

func TestRenameRecordingRefused(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)
	dir := cfg.Output.Directory
	for _, f := range []string{"Jam.mkv", "Jam-take01.flac", "Mixed.flac", "Split-take01.flac"} {
		writeFile(t, dir, f)
	}
	before := listDir(t, dir)
	for _, c := range [][2]string{
		{"Jam", "Mixed"},        // used by a mix
		{"Jam", "Split"},        // used by takes only
		{"Jam", ""},             // empty
		{"Jam", "a/b"},          // path
		{"Jam", "New-take01"},   // would turn into a take of New
		{"Jam-take01", "Other"}, // a take follows its song
		{"Missing", "Other"},
		{"../x", "Other"},
	} {
		if err := jcs.RenameRecording(c[0], c[1]); err == nil {
			t.Errorf("RenameRecording(%q, %q) accepted", c[0], c[1])
		}
	}
	if got := listDir(t, dir); got != before {
		t.Errorf("a refused rename changed the files: %s, want %s", got, before)
	}
	if err := jcs.RenameRecording("Jam", "Jam"); err != nil {
		t.Errorf("same name: %v, want nothing to do", err)
	}
}

func TestRenameRefusesSongInUse(t *testing.T) {
	jcs, cfg, rec := newSessionServiceRec(t)
	song, err := jcs.StartReady("Blues")
	if err != nil {
		t.Fatal(err)
	}
	rec.status = audio.StatusRecording
	writeFile(t, cfg.Output.Directory, song+".mkv")
	writeFile(t, cfg.Output.Directory, "Old.mkv")
	if err := jcs.RenameRecording(song, "Other"); !errors.Is(err, ErrSongInSession) {
		t.Errorf("rename while recording = %v, want ErrSongInSession", err)
	}

	done := jcs.mixing("Old-take01")
	if err := jcs.RenameRecording("Old", "Other"); !errors.Is(err, ErrSongMixing) {
		t.Errorf("rename while a take is mixed = %v, want ErrSongMixing", err)
	}
	done()
	if err := jcs.RenameRecording("Old", "Other"); err != nil {
		t.Errorf("rename after the mix = %v, want nil", err)
	}
}

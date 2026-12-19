package service

import (
	"encoding/json"
	"errors"
	"github.com/audiolibrelab/jamcapture/internal/audio"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGroupRecordingsSongsAndTakes(t *testing.T) {
	at := func(min int) time.Time { return time.Date(2026, 12, 9, 20, min, 0, 0, time.UTC) }
	files := map[string]time.Time{
		"Blues.mkv":                       at(1),
		"Blues.flac":                      at(2),
		"Jam_20261209_195837-take01.mkv":  at(10),
		"Jam_20261209_195837-take01.flac": at(11),
		"Jam_20261209_195837-take02.flac": at(12),
		"Solo_take2.mkv":                  at(5),
		"Old.wav":                         at(0),
		"notes.txt":                       at(30),
	}
	got := GroupRecordings(files)
	js, _ := json.Marshal(got)
	want := `[` +
		`{"name":"Jam_20261209_195837","mixed":"","mkv":"","mod_time":"2026-12-09T20:12:00Z","takes":[` +
		`{"name":"Jam_20261209_195837-take01","mixed":"Jam_20261209_195837-take01.flac","mkv":"Jam_20261209_195837-take01.mkv","mod_time":"2026-12-09T20:11:00Z"},` +
		`{"name":"Jam_20261209_195837-take02","mixed":"Jam_20261209_195837-take02.flac","mkv":"","mod_time":"2026-12-09T20:12:00Z"}]},` +
		`{"name":"Solo_take2","mixed":"","mkv":"Solo_take2.mkv","mod_time":"2026-12-09T20:05:00Z"},` +
		`{"name":"Blues","mixed":"Blues.flac","mkv":"Blues.mkv","mod_time":"2026-12-09T20:02:00Z"},` +
		`{"name":"Old","mixed":"Old.wav","mkv":"","mod_time":"2026-12-09T20:00:00Z"}]`
	if string(js) != want {
		t.Errorf("GroupRecordings =\n%s\nwant\n%s", js, want)
	}
}

// After a change of output.format, a song has a mix in each format: the last
// one made is shown.
func TestGroupRecordingsShowsTheNewestMix(t *testing.T) {
	at := func(min int) time.Time { return time.Date(2026, 12, 9, 20, min, 0, 0, time.UTC) }
	for _, c := range []struct {
		flac, wav, mp3 int
		want           string
	}{
		{1, 2, 0, "Blues.wav"},
		{1, 2, 3, "Blues.mp3"},
		{3, 2, 1, "Blues.flac"},
		{1, 1, 1, "Blues.flac"}, // same date: always the same answer
	} {
		for range 20 { // maps are read in random order
			got := GroupRecordings(map[string]time.Time{
				"Blues.flac": at(c.flac), "Blues.wav": at(c.wav), "Blues.mp3": at(c.mp3), "Blues.mkv": at(9)})
			if len(got) != 1 || got[0].Mixed != c.want {
				t.Fatalf("flac %d, wav %d, mp3 %d: %+v, want %s", c.flac, c.wav, c.mp3, got, c.want)
			}
		}
	}
}

func TestListRecordingsReadsOutputDirectory(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)
	writeFile(t, cfg.Output.Directory, "Blues.mkv")
	writeFile(t, cfg.Output.Directory, "Blues.flac")
	got, err := jcs.ListRecordings()
	if err != nil || len(got) != 1 || got[0].Name != "Blues" || got[0].Mixed != "Blues.flac" {
		t.Fatalf("ListRecordings = %+v, %v", got, err)
	}
}

func writeFile(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0644); err != nil {
		t.Fatal(err)
	}
}

func trashed(t *testing.T, dir string) []string {
	t.Helper()
	entries, _ := os.ReadDir(filepath.Join(dir, ".trash"))
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestTrashRecordingMovesSongAndTakes(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)
	dir := cfg.Output.Directory
	for _, f := range []string{"Jam.mkv", "Jam.flac", "Jam-take01.flac", "Jam-take02.mkv", "Jam-take02.flac", "Jamming.flac"} {
		writeFile(t, dir, f)
	}
	files, err := jcs.TrashRecording("Jam")
	if err != nil || len(files) != 5 {
		t.Fatalf("TrashRecording = %v, %v; want 5 files", files, err)
	}
	if got := strings.Join(trashed(t, dir), ","); got != "Jam-take01.flac,Jam-take02.flac,Jam-take02.mkv,Jam.flac,Jam.mkv" {
		t.Errorf("trash holds %s", got)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, ".trash", "Jam.mkv")); string(data) != "Jam.mkv" {
		t.Errorf("trashed content changed: %q", data)
	}
	list, _ := jcs.ListRecordings()
	if len(list) != 1 || list[0].Name != "Jamming" {
		t.Errorf("after trash, recordings = %+v, want only Jamming", list)
	}
}

func TestTrashTakeOnly(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)
	dir := cfg.Output.Directory
	for _, f := range []string{"Jam-take01.flac", "Jam-take02.flac"} {
		writeFile(t, dir, f)
	}
	if _, err := jcs.TrashRecording("Jam-take01"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(trashed(t, dir), ","); got != "Jam-take01.flac" {
		t.Errorf("trash holds %s, want only take 1", got)
	}
}

func TestTrashKeepsOlderTrashedFile(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)
	dir := cfg.Output.Directory
	for i := 0; i < 2; i++ {
		writeFile(t, dir, "Blues.flac")
		if _, err := jcs.TrashRecording("Blues"); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(trashed(t, dir), ","); got != "Blues-2.flac,Blues.flac" {
		t.Errorf("trash holds %s, want both versions", got)
	}
}

func TestTrashRejectsPathTraversal(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)
	for _, name := range []string{"", "../x", "a/b", `a\b`, ".trash", ".."} {
		if _, err := jcs.TrashRecording(name); err == nil {
			t.Errorf("TrashRecording(%q) accepted", name)
		}
		if _, err := jcs.TrashBackingtrack(name); err == nil {
			t.Errorf("TrashBackingtrack(%q) accepted", name)
		}
	}
	if _, err := jcs.TrashRecording("missing"); err == nil {
		t.Error("TrashRecording of a missing song accepted")
	}
}

func TestTrashBackingtrack(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)
	dir := cfg.BackingtracksDir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "Blues backing.mp3")
	path, err := jcs.TrashBackingtrack("Blues backing.mp3")
	if err != nil || path != filepath.Join(dir, ".trash", "Blues backing.mp3") {
		t.Fatalf("TrashBackingtrack = %q, %v", path, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "Blues backing.mp3")); !os.IsNotExist(err) {
		t.Error("backing track still in the library")
	}
}

// Trashed files stay 30 days, counted from when they were trashed (not
// from when they were recorded), then go at the next delete.
func TestTrashKeepsFilesThirtyDays(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)
	dir := cfg.Output.Directory
	trash := filepath.Join(dir, ".trash")
	os.MkdirAll(trash, 0755)
	age := func(name string, days int) {
		mod := time.Now().AddDate(0, 0, -days)
		os.Chtimes(filepath.Join(trash, name), mod, mod)
	}
	writeFile(t, trash, "Old.flac")
	age("Old.flac", 31)
	writeFile(t, trash, "Recent.flac")
	age("Recent.flac", 29)

	writeFile(t, dir, "Ancient.flac") // recorded long ago, trashed now
	mod := time.Now().AddDate(-1, 0, 0)
	os.Chtimes(filepath.Join(dir, "Ancient.flac"), mod, mod)
	if _, err := jcs.TrashRecording("Ancient"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(trashed(t, dir), ","); got != "Ancient.flac,Recent.flac" {
		t.Errorf("trash holds %s, want Ancient and Recent only", got)
	}
}

// The song being recorded, or split into takes after STOP, cannot be
// trashed: FFmpeg would keep writing into the trash and the split would fail.
func TestTrashRefusesSongInSession(t *testing.T) {
	jcs, cfg, rec := newSessionServiceRec(t)
	dir := cfg.Output.Directory
	song, err := jcs.StartReady("Blues")
	if err != nil {
		t.Fatal(err)
	}
	rec.status = audio.StatusRecording
	for _, f := range []string{song + ".mkv", "Other.flac"} {
		writeFile(t, dir, f)
	}
	for _, name := range []string{song, song + "-take01"} {
		if _, err := jcs.TrashRecording(name); !errors.Is(err, ErrSongInSession) {
			t.Errorf("TrashRecording(%q) while recording = %v, want ErrSongInSession", name, err)
		}
	}
	if _, err := jcs.TrashRecording("Other"); err != nil {
		t.Errorf("TrashRecording(Other) while recording Blues = %v, want nil", err)
	}

	// STOP: the recorder is back to STANDBY but the takes are not split yet.
	var duringStop error
	rec.onStop = func() {
		rec.status = audio.StatusStandby
		_, duringStop = jcs.TrashRecording(song)
	}
	if _, err := jcs.StopSession(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(duringStop, ErrSongInSession) {
		t.Errorf("TrashRecording during STOP = %v, want ErrSongInSession", duringStop)
	}
	if _, err := jcs.TrashRecording(song); err != nil {
		t.Errorf("TrashRecording after the session = %v, want nil", err)
	}
}

// A song deleted during its mix would come back when the mix is saved.
func TestTrashRefusesSongBeingMixed(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)
	writeFile(t, cfg.Output.Directory, "Jam-take01.mkv")
	done := jcs.mixing("Jam-take01")
	for _, name := range []string{"Jam", "Jam-take01"} {
		if _, err := jcs.TrashRecording(name); !errors.Is(err, ErrSongMixing) {
			t.Errorf("TrashRecording(%q) while mixing = %v, want ErrSongMixing", name, err)
		}
	}
	done()
	if _, err := jcs.TrashRecording("Jam"); err != nil {
		t.Errorf("TrashRecording after the mix = %v, want nil", err)
	}
}

// Before the first recording the folder does not exist yet: no recording, no error.
func TestListRecordingsBeforeTheFirstRecording(t *testing.T) {
	cfg := newTestConfig(t)
	cfg.Output.Directory = filepath.Join(t.TempDir(), "not-created-yet")
	jcs := New(cfg, "", nil).(*JamCaptureService)
	recs, err := jcs.ListRecordings()
	if err != nil || len(recs) != 0 {
		t.Errorf("ListRecordings() = %v, %v; want no recording and no error", recs, err)
	}
}

// currentBacking is the name of the backing track REC plays, "" for none.
func currentBacking(t *testing.T, jcs *JamCaptureService) string {
	t.Helper()
	bt, err := jcs.GetSelectedBackingtrack()
	if err != nil {
		t.Fatal(err)
	}
	if bt == nil {
		return ""
	}
	return bt.Name
}

// When the current backing track goes, the most recent other one takes over.
func TestTrashCurrentBackingtrackFallsBack(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)
	dir := cfg.BackingtracksDir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"New.flac", "Mid.flac", "Old.flac"} {
		writeFile(t, dir, name)
		at := time.Now().Add(-time.Duration(i+1) * time.Hour)
		if err := os.Chtimes(filepath.Join(dir, name), at, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct{ current, trash, want string }{
		{"New.flac", "New.flac", "Mid.flac"},
		{"Old.flac", "Mid.flac", "Old.flac"}, // not the current one: nothing changes
		{"Old.flac", "Old.flac", ""},
	} {
		if err := jcs.SetSelectedBackingtrack(step.current); err != nil {
			t.Fatal(err)
		}
		if _, err := jcs.TrashBackingtrack(step.trash); err != nil {
			t.Fatal(err)
		}
		if got := currentBacking(t, jcs); got != step.want {
			t.Errorf("current %s, %s trashed: now %q, want %q", step.current, step.trash, got, step.want)
		}
	}
}

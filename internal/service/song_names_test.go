package service

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/audio"
	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/testutil"
)

func TestDatedSongName(t *testing.T) {
	at := time.Date(2026, 12, 10, 11, 22, 0, 0, time.Local)
	for name, want := range map[string]string{
		"cours251":               "cours251_20261210_112200",
		"Jam_20261209_195837":    "Jam_20261210_112200", // never two dates
		" My Song ":              "My Song_20261210_112200",
		strings.Repeat("a", 100): strings.Repeat("a", 84) + "_20261210_112200",
		" ":                      " ", // still refused by StartReady
		strings.Repeat("é", 100): strings.Repeat("é", 84) + "_20261210_112200",
		strings.Repeat("上", 100): strings.Repeat("上", 61) + "_20261210_112200", // 200 bytes at most, no letter cut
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

func TestSongPrefix(t *testing.T) {
	for name, want := range map[string]string{
		"Blues in A_20261210_112200":       "Blues in A",
		"Blues in A_20261210_112200_take2": "Blues in A", // used twice in a second
		"cours251_take2":                   "cours251",
		"Split-take01":                     "Split",
		"Blues":                            "Blues",
		"_20261210_112200":                 "_20261210_112200", // nothing left
	} {
		if got := SongPrefix(name); got != want {
			t.Errorf("SongPrefix(%q) = %q, want %q", name, got, want)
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

// A name with spaces is the same on disk, in the session and for the mixer:
// the song in use is recognised, and a renamed song can be mixed again.
func TestSongNameWithSpaces(t *testing.T) {
	jcs, cfg, rec := newSessionServiceRec(t)
	dir := cfg.Output.Directory
	song, err := jcs.StartReady(" My Song ")
	if err != nil || song != "My Song" {
		t.Fatalf("StartReady = %q, %v; want My Song", song, err)
	}
	info, err := jcs.GetSongInfo(song)
	if err != nil || info.OutputMKV != filepath.Join(dir, "My Song.mkv") {
		t.Fatalf("MKV = %+v, %v; want My Song.mkv", info, err)
	}
	writeFile(t, dir, "My Song.mkv")
	rec.status = audio.StatusRecording
	if err := jcs.RenameRecording("My Song", "Other"); !errors.Is(err, ErrSongInSession) {
		t.Errorf("rename while recording = %v, want ErrSongInSession", err)
	}
	if _, err := jcs.TrashRecording("My Song"); !errors.Is(err, ErrSongInSession) {
		t.Errorf("delete while recording = %v, want ErrSongInSession", err)
	}
	rec.status = audio.StatusStandby

	done := jcs.mixing(" My Song ") // as the mixer, which trims it
	if err := jcs.RenameRecording("My Song", "Other"); !errors.Is(err, ErrSongMixing) {
		t.Errorf("rename while mixing = %v, want ErrSongMixing", err)
	}
	done()
}

// From the name typed to the mix, the rename and the trash.
func TestSongNameWithAccents(t *testing.T) {
	jcs, cfg, _ := newSessionServiceRec(t)
	dir := cfg.Output.Directory
	cfg.Channels = []config.Channel{
		{Name: "guitar", Type: "hardware", AudioMode: "mono", Volume: 1, Sources: []string{"in"}},
		{Name: config.BackingTrackName, Type: "software", Role: "backing", Volume: 1},
	}
	song, err := jcs.StartReady("Été à la plage")
	if err != nil || song != "Été à la plage" {
		t.Fatalf("StartReady = %q, %v", song, err)
	}
	if err := jcs.SetSongName("Don't stop"); err != nil {
		t.Errorf("SetSongName: %v", err)
	}
	testutil.BackingMKV(t, dir, testutil.TwoSongs)
	if err := jcs.RenameRecording("song", "L'été indien"); err != nil {
		t.Fatal(err)
	}
	if err := jcs.MixWithTrackAndGlobalVolumes("L'été indien.mkv", map[string]float64{"guitar": 1, "backingtrack": 1}, 1); err != nil {
		t.Fatal(err)
	}
	if got, want := listDir(t, dir), "L'été indien.flac,L'été indien.mkv,mixes.yaml"; got != want {
		t.Errorf("files = %s, want %s", got, want)
	}
	if _, err := jcs.SplitTakes("L'été indien", false); err != nil {
		t.Errorf("SplitTakes: %v", err)
	}
	if _, err := jcs.TrashRecording("L'été indien"); err != nil {
		t.Errorf("TrashRecording: %v", err)
	}
	for _, bad := range []string{"AC/DC", "a..b", "a\\b", "a:b", "x?", "a\nb", "a\u202eb", strings.Repeat("a", 101), strings.Repeat("上", 67), "\xff"} {
		if validateFileName(bad) == "" {
			t.Errorf("%q is accepted", bad)
		}
	}
}

func TestMixAfterRenameWithSpaces(t *testing.T) {
	jcs, cfg, _ := newSessionServiceRec(t)
	dir := cfg.Output.Directory
	cfg.Channels = []config.Channel{
		{Name: "guitar", Type: "hardware", AudioMode: "mono", Volume: 1, Sources: []string{"in"}},
		{Name: config.BackingTrackName, Type: "software", Role: "backing", Volume: 1},
	}
	testutil.BackingMKV(t, dir, testutil.TwoSongs)
	writeFile(t, dir, "Blues_in_A.flac") // another song
	if err := jcs.RenameRecording("song", "Blues in A"); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(backingDir(t, cfg, "Blues in A.flac"), "Blues in A.flac")
	volumes := map[string]float64{"guitar": 1, "backingtrack": 1}
	if err := jcs.MixWithTrackAndGlobalVolumes("Blues in A.mkv", volumes, 1); err != nil {
		t.Fatal(err)
	}
	// The song is a backing track: REC must play the new mix.
	mixed, _ := os.ReadFile(filepath.Join(dir, "Blues in A.flac"))
	if copied, _ := os.ReadFile(stale); len(mixed) == 0 || !bytes.Equal(copied, mixed) {
		t.Errorf("backing copy (%d bytes) is not the new mix (%d bytes)", len(copied), len(mixed))
	}
	if got, want := listDir(t, dir), "Blues in A.flac,Blues in A.mkv,Blues_in_A.flac,mixes.yaml"; got != want {
		t.Errorf("files = %s, want %s", got, want)
	}
}

// A name that could not be saved is not reported as saved by the next try.
func TestSetSongNameFailureNotRemembered(t *testing.T) {
	file := filepath.Join(t.TempDir(), "missing.yaml")
	jcs := New(newTestConfig(t), file, nil).(*JamCaptureService)
	for range 2 {
		if err := jcs.SetSongName("Blues"); err == nil {
			t.Error("SetSongName succeeded without a configuration file")
		}
	}
	if got := jcs.SuggestedSongName(); got != "Jam" {
		t.Errorf("suggestion = %q, want Jam", got)
	}
}

// Two devices saving at once: the name suggested is the one in the file.
func TestSetSongNameConcurrent(t *testing.T) {
	file := filepath.Join(t.TempDir(), "jamcapture.yaml")
	if err := os.WriteFile(file, []byte(songNameConfig), 0644); err != nil {
		t.Fatal(err)
	}
	jcs := New(newTestConfig(t), file, nil).(*JamCaptureService)
	var wg sync.WaitGroup
	for _, name := range []string{"A", "B", "C", "D"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 5 {
				if err := jcs.SetSongName(name); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	if got, saved := jcs.SuggestedSongName(), loadSongName(file); got != saved {
		t.Errorf("suggestion %q, saved %q", got, saved)
	}
}

// A session starting while a rename takes its name gets another one: FFmpeg
// would overwrite the renamed file.
func TestStartReadyWaitsForRename(t *testing.T) {
	jcs, cfg, _ := newSessionServiceRec(t)
	jcs.lifecycleMu.Lock() // a rename to Blues is running
	got := make(chan string)
	go func() {
		song, _ := jcs.StartReady("Blues")
		got <- song
	}()
	time.Sleep(50 * time.Millisecond)
	writeFile(t, cfg.Output.Directory, "Blues.mkv")
	jcs.lifecycleMu.Unlock()
	if song := <-got; song != "Blues_take2" {
		t.Errorf("session named %q, want Blues_take2", song)
	}
}

func TestRenameConcurrentWithSessionNoRace(t *testing.T) {
	jcs, cfg, _ := newSessionServiceRec(t)
	writeFile(t, cfg.Output.Directory, "A.flac")
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for range 50 {
			jcs.RenameRecording("A", "B")
			jcs.RenameRecording("B", "A")
		}
	}()
	go func() {
		defer wg.Done()
		for range 50 {
			jcs.mixing("A")()
		}
	}()
	go func() {
		defer wg.Done()
		for range 50 {
			jcs.StartReady("B")
			jcs.StopSession()
		}
	}()
	wg.Wait()
	if got := listDir(t, cfg.Output.Directory); got != "A.flac" && got != "B.flac" {
		t.Errorf("files = %s, want one song", got)
	}
}

// backingDir creates the backing tracks folder with files.
func backingDir(t *testing.T, cfg *config.Config, files ...string) string {
	t.Helper()
	dir := cfg.BackingtracksDir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		writeFile(t, dir, f)
	}
	return dir
}

// A renamed song stays a backing track, and the current one stays current.
func TestRenameRecordingRenamesBackingCopies(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)
	for _, f := range []string{"Jam.mkv", "Jam.flac", "Jam-take01.flac"} {
		writeFile(t, cfg.Output.Directory, f)
	}
	dir := backingDir(t, cfg, "Jam.flac", "Jam-take01.flac", "Other.mp3")
	if err := jcs.SetSelectedBackingtrack("Jam-take01.flac"); err != nil {
		t.Fatal(err)
	}
	if err := jcs.RenameRecording("Jam", "Blues"); err != nil {
		t.Fatal(err)
	}
	if got, want := listDir(t, dir), "Blues-take01.flac,Blues.flac,Other.mp3,conf.yaml"; got != want {
		t.Errorf("backing tracks = %s, want %s", got, want)
	}
	if got := currentBacking(t, jcs); got != "Blues-take01.flac" {
		t.Errorf("current = %q, want Blues-take01.flac", got)
	}
}

// A new name that a backing track has would make the song look like one.
func TestRenameRecordingRefusedByBackingtrack(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)
	writeFile(t, cfg.Output.Directory, "Jam.flac")
	dir := backingDir(t, cfg, "Used.mp3", "Alone.mp3")
	if err := jcs.RenameRecording("Jam", "Used"); err == nil {
		t.Error("rename to the name of a backing track accepted")
	}
	if err := jcs.RenameRecording("Alone", "Other"); err == nil {
		t.Error("a backing track without recording was renamed")
	}
	if got := listDir(t, cfg.Output.Directory); got != "Jam.flac" {
		t.Errorf("recordings = %s", got)
	}
	if got := listDir(t, dir); got != "Alone.mp3,Used.mp3" {
		t.Errorf("backing tracks = %s", got)
	}
}

// A remixed song that is a backing track: REC plays the new mix.
func TestRefreshBackingCopy(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)
	dir := backingDir(t, cfg, "Jam.flac", "Other.flac")
	if err := os.WriteFile(filepath.Join(cfg.Output.Directory, "Jam.flac"), []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}
	writeFile(t, cfg.Output.Directory, "Absent.flac")
	if err := jcs.SetSelectedBackingtrack("Other.flac"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"Jam.flac", "Absent.flac"} {
		if err := jcs.refreshBackingCopy(f); err != nil {
			t.Fatal(err)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "Jam.flac")); string(data) != "new" {
		t.Errorf("copy = %q, want the new mix", data)
	}
	if got := listDir(t, dir); got != "Jam.flac,Other.flac,conf.yaml" {
		t.Errorf("backing tracks = %s", got)
	}
	if got := currentBacking(t, jcs); got != "Other.flac" {
		t.Errorf("current = %q, want Other.flac", got)
	}
}

// However a song is mixed again, REC plays the new mix.
func TestEveryMixRefreshesTheBackingCopy(t *testing.T) {
	volumes := map[string]float64{"guitar": 1, "backingtrack": 1}
	for name, mixAgain := range map[string]func(*JamCaptureService) error{
		"Mix":                 func(s *JamCaptureService) error { return s.Mix("song") },
		"MixWithOptions":      func(s *JamCaptureService) error { return s.MixWithOptions("song", 1, 1, 0) },
		"MixWithTrackVolumes": func(s *JamCaptureService) error { return s.MixWithTrackVolumes("song.mkv", volumes) },
	} {
		t.Run(name, func(t *testing.T) {
			jcs, cfg, _ := newSessionServiceRec(t)
			cfg.Channels = []config.Channel{
				{Name: "guitar", Type: "hardware", AudioMode: "mono", Volume: 1, Sources: []string{"in"}},
				{Name: config.BackingTrackName, Type: "software", Role: "backing", Volume: 1},
			}
			testutil.BackingMKV(t, cfg.Output.Directory, testutil.TwoSongs)
			dir := backingDir(t, cfg, "song.flac")
			if err := mixAgain(jcs); err != nil {
				t.Fatal(err)
			}
			mixed, _ := os.ReadFile(filepath.Join(cfg.Output.Directory, "song.flac"))
			copied, _ := os.ReadFile(filepath.Join(dir, "song.flac"))
			if len(mixed) == 0 || !bytes.Equal(copied, mixed) {
				t.Errorf("backing copy (%d bytes) is not the new mix (%d bytes)", len(copied), len(mixed))
			}
		})
	}
}

// After a change of output format, the copy in the old format goes to the
// trash and the new mix takes its place. A file of the same name that was not
// copied from the song stays.
func TestRefreshBackingCopyAfterFormatChange(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)
	for _, f := range []string{"Jam.flac", "Jam.wav", "Solo.wav"} {
		writeFile(t, cfg.Output.Directory, f)
	}
	dir := backingDir(t, cfg, "Jam.flac", "Solo.mp3") // Solo.mp3: added by hand
	if err := jcs.SetSelectedBackingtrack("Jam.flac"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"Jam.wav", "Solo.wav"} {
		if err := jcs.refreshBackingCopy(f); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := listDir(t, dir), "Jam.wav,Solo.mp3,conf.yaml"; got != want {
		t.Errorf("backing tracks = %s, want %s", got, want)
	}
	if got := listDir(t, filepath.Join(dir, trashDir)); got != "Jam.flac" {
		t.Errorf("trash = %q, want Jam.flac", got)
	}
	if got := currentBacking(t, jcs); got != "Jam.wav" {
		t.Errorf("current = %q, want Jam.wav", got)
	}
}

// The backing copy of a deleted song may be all that is left of it: a new
// recording must not take its name, its mix would replace the copy.
func TestNewRecordingKeepsClearOfBackingtracks(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)
	if err := os.MkdirAll(cfg.Output.Directory, 0755); err != nil {
		t.Fatal(err)
	}
	backingDir(t, cfg, "Blues.flac", "Split-take01.flac")
	for name, want := range map[string]string{"Blues": "Blues_take2", "Split": "Split_take2", "New": "New"} {
		if got := jcs.uniqueSongName(name); got != want {
			t.Errorf("uniqueSongName(%q) = %q, want %q", name, got, want)
		}
	}
}

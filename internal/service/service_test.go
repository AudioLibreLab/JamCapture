package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/audio"
	"github.com/audiolibrelab/jamcapture/internal/config"
)

func newTestConfig(t *testing.T) *config.Config {
	t.Helper()
	return &config.Config{
		Output: config.OutputConfig{
			Directory: t.TempDir(),
			Format:    "flac",
		},
	}
}

func TestValidateSafeFilename(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{"simple name", "song.mkv", false},
		{"with spaces and dashes", "My Song-1.flac", false},
		{"parent dir traversal", "../etc/passwd", true},
		{"nested traversal", "foo/../../etc/passwd", true},
		{"forward slash", "sub/song.flac", true},
		{"backslash", "sub\\song.flac", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateSafeFilename(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateSafeFilename(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
		})
	}
}

func TestSetSelectedBackingtrack(t *testing.T) {
	cfg := newTestConfig(t)
	svc := New(cfg, "", nil)

	backingDir := cfg.BackingtracksDir()
	if err := os.MkdirAll(backingDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backingDir, "track.flac"), []byte("data"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := svc.SetSelectedBackingtrack("track.flac"); err != nil {
		t.Fatalf("SetSelectedBackingtrack failed: %v", err)
	}

	selected, err := svc.GetSelectedBackingtrack()
	if err != nil {
		t.Fatalf("GetSelectedBackingtrack failed: %v", err)
	}
	if selected == nil || selected.Name != "track.flac" {
		t.Errorf("expected track.flac to be selected, got %+v", selected)
	}
}

func TestSetSelectedBackingtrackRejectsPathTraversal(t *testing.T) {
	cfg := newTestConfig(t)
	svc := New(cfg, "", nil)

	if err := svc.SetSelectedBackingtrack("../evil.flac"); err == nil {
		t.Error("expected error for path traversal filename, got nil")
	}
}

func TestConvertRecordingToBackingtrack(t *testing.T) {
	cfg := newTestConfig(t)
	svc := New(cfg, "", nil)

	recordingPath := filepath.Join(cfg.Output.Directory, "session.mkv")
	if err := os.WriteFile(recordingPath, []byte("data"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := svc.ConvertRecordingToBackingtrack("session.mkv"); err != nil {
		t.Fatalf("ConvertRecordingToBackingtrack failed: %v", err)
	}

	destPath := filepath.Join(cfg.BackingtracksDir(), "session.mkv")
	if _, err := os.Stat(destPath); err != nil {
		t.Errorf("expected converted file at %s: %v", destPath, err)
	}
	// A copy: the song keeps its mix.
	if data, err := os.ReadFile(recordingPath); err != nil || string(data) != "data" {
		t.Errorf("source recording should stay: %q, %v", data, err)
	}
	if data, _ := os.ReadFile(destPath); string(data) != "data" {
		t.Errorf("backing track content = %q, want the recording's", data)
	}

	// .mkv is not a "supported" backing track extension, so it won't show up
	// via ListBackingtracks/GetSelectedBackingtrack, but it should still be
	// recorded as the selection in conf.yaml.
	jcs := svc.(*JamCaptureService)
	selectedName, err := jcs.getSelectedBackingtrackName()
	if err != nil {
		t.Fatalf("getSelectedBackingtrackName failed: %v", err)
	}
	if selectedName != "session.mkv" {
		t.Errorf("expected session.mkv to be recorded as selected, got %q", selectedName)
	}
}

func TestConvertRecordingToBackingtrackRejectsPathTraversal(t *testing.T) {
	cfg := newTestConfig(t)
	svc := New(cfg, "", nil)

	if err := svc.ConvertRecordingToBackingtrack("../../etc/passwd"); err == nil {
		t.Error("expected error for path traversal recording name, got nil")
	}
}

func TestLatestAudioFilePrefersPriorityExtension(t *testing.T) {
	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "old.mkv"), []byte("mkv"), 0644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(dir, "new.flac"), []byte("flac"), 0644); err != nil {
		t.Fatal(err)
	}

	got, err := LatestAudioFile(dir)
	if err != nil {
		t.Fatalf("LatestAudioFile failed: %v", err)
	}
	if filepath.Base(got) != "new.flac" {
		t.Errorf("expected new.flac (higher priority extension), got %s", got)
	}
}

func TestLatestAudioFilePrefersNewerWithinSamePriority(t *testing.T) {
	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "a.flac"), []byte("a"), 0644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(dir, "b.flac"), []byte("b"), 0644); err != nil {
		t.Fatal(err)
	}

	got, err := LatestAudioFile(dir)
	if err != nil {
		t.Fatalf("LatestAudioFile failed: %v", err)
	}
	if filepath.Base(got) != "b.flac" {
		t.Errorf("expected b.flac (most recently modified), got %s", got)
	}
}

func TestLatestAudioFileNoFiles(t *testing.T) {
	dir := t.TempDir()
	if _, err := LatestAudioFile(dir); err == nil {
		t.Error("expected error for directory with no audio files")
	}
}

func TestGetLatestMixedFile(t *testing.T) {
	cfg := newTestConfig(t)
	svc := New(cfg, "", nil)

	if err := os.WriteFile(filepath.Join(cfg.Output.Directory, "song.flac"), []byte("data"), 0644); err != nil {
		t.Fatal(err)
	}

	if got := svc.GetLatestMixedFile(); got != "song.flac" {
		t.Errorf("GetLatestMixedFile() = %q, want %q", got, "song.flac")
	}
}

func TestAnalyzeMKVFile(t *testing.T) {
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Fatalf("%s is required for these tests: %v", bin, err)
		}
	}

	cfg := newTestConfig(t)
	svc := New(cfg, "", nil)

	mkvPath := filepath.Join(cfg.Output.Directory, "session.mkv")
	cmd := exec.Command("ffmpeg",
		"-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "anullsrc=r=48000:cl=mono",
		"-t", "0.1",
		"-c:a", "flac",
		"-metadata:s:a:0", "title=guitar",
		"-y", mkvPath,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg failed: %v\n%s", err, out)
	}

	analysis, err := svc.AnalyzeMKVFile("session.mkv")
	if err != nil {
		t.Fatalf("AnalyzeMKVFile failed: %v", err)
	}

	if analysis.TrackCount != 1 {
		t.Fatalf("expected 1 track, got %d", analysis.TrackCount)
	}
	if analysis.Tracks[0].Title != "guitar" {
		t.Errorf("expected track title 'guitar', got %q", analysis.Tracks[0].Title)
	}
	if analysis.Tracks[0].Channels != 1 {
		t.Errorf("expected 1 channel, got %d", analysis.Tracks[0].Channels)
	}
}

func TestAnalyzeMKVFileRejectsPathTraversal(t *testing.T) {
	cfg := newTestConfig(t)
	svc := New(cfg, "", nil)

	if _, err := svc.AnalyzeMKVFile("../../etc/passwd"); err == nil {
		t.Error("expected error for path traversal filename, got nil")
	}
}

func TestUniqueSongNameAvoidsOverwritingExistingTakes(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)

	writeTake := func(songName string) {
		t.Helper()
		path := filepath.Join(cfg.Output.Directory, songName+".mkv")
		if err := os.WriteFile(path, []byte("take"), 0644); err != nil {
			t.Fatalf("failed to write %s: %v", path, err)
		}
	}

	// Free name: kept as-is.
	if got := jcs.uniqueSongName("MySong_20260729_005950"); got != "MySong_20260729_005950" {
		t.Errorf("expected the requested name to be kept, got %q", got)
	}

	// Name already recorded: must not be reused, FFmpeg records with -y.
	writeTake("MySong_20260729_005950")
	if got := jcs.uniqueSongName("MySong_20260729_005950"); got != "MySong_20260729_005950_take2" {
		t.Errorf("expected _take2 suffix, got %q", got)
	}

	// Suffixed name already taken too: move on to the next free one.
	writeTake("MySong_20260729_005950_take2")
	writeTake("MySong_20260729_005950_take3")
	if got := jcs.uniqueSongName("MySong_20260729_005950"); got != "MySong_20260729_005950_take4" {
		t.Errorf("expected _take4 suffix, got %q", got)
	}

	// The chosen name must survive the validation applied by StartReady.
	if errMsg := validateFileName("MySong_20260729_005950_take4"); errMsg != "" {
		t.Errorf("generated name rejected by validateFileName: %s", errMsg)
	}
}

func TestDefaultSongNameIsJam(t *testing.T) {
	if got := GenerateDefaultSongName(); got != "Jam" {
		t.Errorf("GenerateDefaultSongName() = %q, want %q", got, "Jam")
	}
}

// The default name shows as "Jam"; the file gets the date and time so two
// takes never share it. A typed name is used as typed.
func TestStartReadyDatesTheDefaultNameOnly(t *testing.T) {
	jcs, _, _ := newSessionServiceRec(t)
	song, err := jcs.StartReady(GenerateDefaultSongName())
	if err != nil {
		t.Fatalf("StartReady: %v", err)
	}
	if !regexp.MustCompile(`^Jam_\d{8}_\d{6}$`).MatchString(song) {
		t.Errorf("default name recorded as %q, want Jam_YYYYMMDD_HHMMSS", song)
	}

	jcs, _, _ = newSessionServiceRec(t)
	if song, err = jcs.StartReady("Blues"); err != nil || song != "Blues" {
		t.Errorf("StartReady(Blues) = %q, %v; want Blues", song, err)
	}
}

// A mix being written is in a hidden subdirectory: it is not the latest one yet.
func TestLatestAudioFileIgnoresSubdirectories(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "old.flac")
	sub := filepath.Join(dir, ".mix-123")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, sub, "new.flac")
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(sub, "new.flac"), later, later); err != nil {
		t.Fatal(err)
	}
	if got, err := LatestAudioFile(dir); err != nil || got != filepath.Join(dir, "old.flac") {
		t.Errorf("LatestAudioFile = %q, %v; want old.flac", got, err)
	}
}

// After a change of output.format, the newest mix wins whatever its format; a
// multitrack only counts when there is no mix.
func TestLatestAudioFileNewestMixOfAnyFormat(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		age  map[string]time.Duration
		want string
	}{
		{map[string]time.Duration{"old.flac": time.Hour, "new.wav": time.Minute}, "new.wav"},
		{map[string]time.Duration{"old.flac": time.Hour, "new.mp3": time.Minute}, "new.mp3"},
		{map[string]time.Duration{"old.wav": time.Hour, "new.flac": time.Minute}, "new.flac"},
		{map[string]time.Duration{"song.flac": time.Hour, "song.mkv": time.Minute}, "song.flac"},
		{map[string]time.Duration{"a.mkv": time.Hour, "b.mkv": time.Minute}, "b.mkv"},
		{map[string]time.Duration{"song.flac": time.Hour, "song.mp3": time.Hour, "song.wav": time.Hour}, "song.flac"},
	} {
		dir := t.TempDir()
		for name, age := range c.age {
			writeFile(t, dir, name)
			if err := os.Chtimes(filepath.Join(dir, name), now.Add(-age), now.Add(-age)); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := LatestAudioFile(dir); err != nil || filepath.Base(got) != c.want {
			t.Errorf("%v: %q, %v; want %s", c.age, got, err, c.want)
		}
	}
}

// A program the recording needs is missing: REC refuses at once and names the
// package to install, instead of failing later with a generic error.
func TestStartReadyNamesAMissingProgram(t *testing.T) {
	for program, pkg := range map[string]string{"pw-jack": "pipewire-jack", "ffmpeg": "ffmpeg", "pw-link": "pipewire-bin"} {
		jcs, _, _ := newSessionServiceRec(t)
		jcs.lookPath = func(name string) (string, error) {
			if name == program {
				return "", exec.ErrNotFound
			}
			return "/usr/bin/" + name, nil
		}
		_, err := jcs.StartReady("Blues")
		if err == nil {
			t.Fatalf("%s missing: StartReady accepted", program)
		}
		for _, want := range []string{program, pkg, "#install"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s missing: error %q does not mention %q", program, err, want)
			}
		}
		if got := jcs.GetLastError(); got != err.Error() {
			t.Errorf("%s missing: status error %q, want %q", program, got, err)
		}
	}
}

// The recorder fails on its own, after REC: the status shows why.
func TestRecorderFailureReachesTheStatus(t *testing.T) {
	jcs, _, rec := newSessionServiceRec(t)
	rec.status = audio.StatusError
	rec.failure = "failed to start FFmpeg: exec: \"pw-jack\": executable file not found in $PATH"
	if status, _ := jcs.GetRecordingStatus(); status != StatusError {
		t.Fatalf("status %s, want ERROR", status)
	}
	if got := jcs.GetLastError(); got != "Recording failed: "+rec.failure {
		t.Errorf("status error %q, want the recorder's reason", got)
	}
}

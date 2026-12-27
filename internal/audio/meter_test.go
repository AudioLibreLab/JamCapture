package audio

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/audiolibrelab/jamcapture/internal/config"
)

func TestMeterFiltersOneBranchPerChannel(t *testing.T) {
	parts, rec, levels := meterFilters([]string{"[ch0]", "[ch1]", "[stereo_0]"}, "/tmp/x", 48000)
	if got := strings.Join(rec, ","); got != "[rec0],[rec1],[rec2]" {
		t.Fatalf("recLabels = %s", got)
	}
	graph := strings.Join(parts, ";")
	for _, want := range []string{"asetnsamples=n=4800", "file=/tmp/x/level_2.txt", "[stereo_0]asplit=2[rec2]"} {
		if !strings.Contains(graph, want) {
			t.Errorf("graph misses %q: %s", want, graph)
		}
	}
	if got := strings.Join(levels, ","); got != "[level0],[level1],[level2]" {
		t.Errorf("meterLabels = %s", got)
	}
}

func needFFmpeg(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
}

// record runs the recording filter graph on a 2-channel input (440 Hz sine on
// input 1, silence on input 2) instead of JACK; meterDir "" records without
// metering. It returns the output file.
func recordTwoInputs(t *testing.T, channels []config.Channel, meterDir string) string {
	t.Helper()
	parts, maps := buildFilterComplex(channels, []int{0, 1}, []int{1, 1}, 2)
	var discarded []string
	if meterDir != "" {
		var mparts, levels []string
		mparts, maps, levels = meterFilters(maps, meterDir, 48000)
		parts = append(parts, mparts...)
		discarded = nullOutput(levels)
	}
	out := filepath.Join(t.TempDir(), "take.mkv")
	args := []string{"-v", "error", "-f", "lavfi", "-i", "aevalsrc=sin(440*2*PI*t)|0:d=2:s=48000",
		"-filter_complex", strings.Join(parts, ";")}
	for i, ch := range channels {
		args = append(args, "-map", maps[i], "-metadata:s:a:"+strconv.Itoa(i), "title="+ch.Name)
	}
	args = append(args, "-c:a", "flac", "-y", out)
	args = append(args, discarded...)
	if b, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, b)
	}
	return out
}

func maxVolume(t *testing.T, file string, track int) string {
	t.Helper()
	b, _ := exec.Command("ffmpeg", "-nostats", "-i", file, "-map", "0:a:"+strconv.Itoa(track),
		"-af", "volumedetect", "-f", "null", "-").CombinedOutput()
	for _, line := range strings.Split(string(b), "\n") {
		if i := strings.Index(line, "max_volume:"); i >= 0 {
			return strings.TrimSpace(line[i+len("max_volume:"):])
		}
	}
	t.Fatalf("no max_volume for track %d", track)
	return ""
}

// The metering branch leaves the recorded tracks as they are and writes one
// level file per channel: loud on the sine input, silent on the other.
func TestMeterGraphKeepsTracksAndWritesLevels(t *testing.T) {
	needFFmpeg(t)
	channels := []config.Channel{{Name: "guitar", AudioMode: "mono"}, {Name: "mic", AudioMode: "mono"}}
	dir := t.TempDir()
	metered := recordTwoInputs(t, channels, dir)
	plain := recordTwoInputs(t, channels, "")

	titles, _ := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream_tags=title", "-of", "csv=p=0", metered).Output()
	if got := strings.TrimSpace(string(titles)); got != "guitar\nmic" {
		t.Fatalf("titles = %q, want guitar,mic", got)
	}
	if a, b := maxVolume(t, metered, 0), maxVolume(t, plain, 0); a != b {
		t.Fatalf("guitar max_volume with metering %s, without %s", a, b)
	}

	loud, err := os.ReadFile(levelFile(dir, 0))
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := lastLevel(string(loud)); !ok || v <= signalThresholdDB {
		t.Fatalf("guitar level = %v (%v), want above %v:\n%s", v, ok, signalThresholdDB, loud)
	}
	silent, err := os.ReadFile(levelFile(dir, 1))
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := lastLevel(string(silent)); ok && v > signalThresholdDB {
		t.Fatalf("mic level = %v, want silent:\n%s", v, silent)
	}
}

// A metering branch FFmpeg can't run must not stop the recording: it starts
// without metering instead.
func TestRecordingArgsWithoutMeterWhenCheckFails(t *testing.T) {
	r, _ := backingRecorder(t, nil)
	r.cfg.Audio.SampleRate = 48000
	old := checkGraph
	checkGraph = func(int, int, string, []string) error { return errors.New("bad filter") }
	t.Cleanup(func() { checkGraph = old })

	args, dir := r.recordingArgs(r.cfg.Channels, "/tmp/out.mkv")
	if dir != "" {
		t.Fatalf("levels dir = %q, want none", dir)
	}
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "astats") || !strings.Contains(joined, "-map [ch0]") {
		t.Fatalf("args should record without metering: %s", joined)
	}
}

func TestRecordingArgsWithMeter(t *testing.T) {
	needFFmpeg(t)
	r, _ := backingRecorder(t, nil)
	r.cfg.Audio.SampleRate = 48000
	args, dir := r.recordingArgs(r.cfg.Channels, "/tmp/out.mkv")
	if dir == "" {
		t.Fatalf("no levels dir: %v", args)
	}
	defer os.RemoveAll(dir)
	joined := strings.Join(args, " ")
	for _, want := range []string{"astats", "-map [rec0]", "-map [rec2]", "title=" + config.BackingTrackName} {
		if !strings.Contains(joined, want) {
			t.Errorf("args miss %q: %s", want, joined)
		}
	}
}

// The multitrack stays lossless, and FFmpeg has no "wav" encoder: the format
// of the mix does not apply to the recording.
func TestRecordingIsFlacWhateverTheMixFormat(t *testing.T) {
	for _, format := range []string{"flac", "wav", "mp3"} {
		r, _ := backingRecorder(t, nil)
		r.cfg.Audio.SampleRate = 48000
		r.cfg.Output.Format = format
		args, dir := r.recordingArgs(r.cfg.Channels, "/tmp/out.mkv")
		if dir != "" {
			defer os.RemoveAll(dir)
		}
		if joined := strings.Join(args, " "); !strings.Contains(joined, "-c:a flac ") {
			t.Errorf("format %s: not recorded in FLAC: %s", format, joined)
		}
	}
}

func writeLevel(t *testing.T, dir string, i int, text string) {
	t.Helper()
	f, err := os.OpenFile(levelFile(dir, i), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func TestSignalFromLevelLines(t *testing.T) {
	dir := t.TempDir()
	writeLevel(t, dir, 0, "frame:3    pts:14400   pts_time:0.3\nlavfi.astats.Overall.RMS_level=-23.5\n")
	writeLevel(t, dir, 1, "frame:3    pts:14400   pts_time:0.3\nlavfi.astats.Overall.RMS_level=-inf\n")
	m := newLevelMeter(dir, []string{"guitar", "mic"})
	t0 := time.Now()
	m.poll(t0)
	if got := m.signal(t0.Add(500 * time.Millisecond)); !got["guitar"] || got["mic"] {
		t.Fatalf("signal = %v, want guitar only", got)
	}
	if got := m.signal(t0.Add(1500 * time.Millisecond)); got["guitar"] {
		t.Fatalf("signal after the window = %v, want grey", got)
	}
}

func TestSignalUnknownChannelIsGrey(t *testing.T) {
	m := newLevelMeter(t.TempDir(), []string{"guitar", "mic"})
	m.poll(time.Now())
	got := m.signal(time.Now())
	if len(got) != 2 || got["guitar"] || got["mic"] {
		t.Fatalf("signal = %v, want both channels grey", got)
	}
}

func TestSignalReadsOnlyNewLines(t *testing.T) {
	dir := t.TempDir()
	writeLevel(t, dir, 0, "lavfi.astats.Overall.RMS_level=-20.0\n")
	m := newLevelMeter(dir, []string{"guitar"})
	t0 := time.Now()
	m.poll(t0)
	// Only silence since: the loud line already read must not count again
	writeLevel(t, dir, 0, "lavfi.astats.Overall.RMS_level=-90.0\n")
	m.poll(t0.Add(2 * time.Second))
	if m.signal(t0.Add(2 * time.Second))["guitar"] {
		t.Fatal("an old loud line was read again")
	}
	writeLevel(t, dir, 0, "lavfi.astats.Overall.RMS_level=-12.0\n")
	m.poll(t0.Add(3 * time.Second))
	if !m.signal(t0.Add(3 * time.Second))["guitar"] {
		t.Fatal("the new loud line was not read")
	}
}

// A line still being written (no newline yet) is read once complete.
func TestSignalWaitsForCompleteLine(t *testing.T) {
	dir := t.TempDir()
	writeLevel(t, dir, 0, "lavfi.astats.Overall.RMS_level=-1")
	m := newLevelMeter(dir, []string{"guitar"})
	t0 := time.Now()
	m.poll(t0)
	writeLevel(t, dir, 0, "5.0\n")
	m.poll(t0)
	if !m.signal(t0)["guitar"] {
		t.Fatal("the line split across two polls was lost")
	}
}

// An instrument still retrying its links must not keep the other lights grey.
func TestSignalWhileInstrumentsStillLinking(t *testing.T) {
	r, _ := backingRecorder(t, nil)
	dir := t.TempDir()
	writeLevel(t, dir, 0, "lavfi.astats.Overall.RMS_level=-20.0\n")
	m := newLevelMeter(dir, []string{"guitar"})
	r.mutex.Lock()
	r.meter = m
	r.mutex.Unlock()
	release := make(chan struct{})
	r.connectInstruments = func([]portLink, <-chan struct{}) { <-release }
	stop := make(chan struct{})
	defer close(stop)
	defer close(release)

	go r.linkAndMeter(r.sessionChannels(), stop)

	deadline := time.Now().Add(2 * time.Second)
	for !m.signal(time.Now())["guitar"] {
		if time.Now().After(deadline) {
			t.Fatal("guitar light grey while another instrument is still linking")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// STOP interrupts FFmpeg, which must finish the file: FFmpeg 7.1 (Debian 13)
// aborted on a metering branch ending in anullsink, and the take was lost.
func TestRecordingWithMeterStopsCleanly(t *testing.T) {
	needFFmpeg(t)
	r, _ := backingRecorder(t, nil)
	r.cfg.Audio.SampleRate = 48000
	out := filepath.Join(t.TempDir(), "take.mkv")
	args, dir := r.recordingArgs(r.cfg.Channels, out)
	if dir == "" {
		t.Fatalf("no levels dir: %v", args)
	}
	defer os.RemoveAll(dir)

	// The same command on a silent live input instead of JACK.
	input := slices.Index(args, "jamcapture_rec")
	inputs, err := strconv.Atoi(args[input-2])
	if err != nil {
		t.Fatal(err)
	}
	silence := strings.TrimSuffix(strings.Repeat("0|", inputs), "|")
	live := append([]string{"-re", "-f", "lavfi", "-i", "aevalsrc=" + silence + ":s=48000"}, args[input+1:]...)
	// Written by the check of the graph; the next one means FFmpeg is recording.
	if err := os.Remove(levelFile(dir, 0)); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("ffmpeg", live...)
	var log strings.Builder
	cmd.Stderr = &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if b, _ := os.ReadFile(levelFile(dir, 0)); len(b) > 0 {
			break
		}
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	cmd.Wait() // FFmpeg answers 255 to an interrupt
	if code := cmd.ProcessState.ExitCode(); code != 255 && code != 0 {
		t.Fatalf("FFmpeg ended with %v:\n%s", cmd.ProcessState, log.String())
	}
	codecs, _ := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_name", "-of", "csv=p=0", out).Output()
	if got := strings.Fields(string(codecs)); len(got) != len(r.cfg.Channels) {
		t.Errorf("tracks = %v, want %d", got, len(r.cfg.Channels))
	}
}

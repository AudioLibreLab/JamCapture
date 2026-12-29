package mix

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/config"
	"github.com/audiolibrelab/jamcapture/internal/testutil"
)

var meanVolume = regexp.MustCompile(`mean_volume: (-?[\d.]+) dB`)

// hears tells whether a note is in a file.
func hears(t *testing.T, file, hertz string) bool {
	t.Helper()
	narrow := "bandpass=f=" + hertz + ":width_type=h:w=20"
	out, err := exec.Command("ffmpeg", "-hide_banner", "-nostats", "-i", file,
		"-af", narrow+","+narrow+",volumedetect", "-f", "null", "-").CombinedOutput()
	m := meanVolume.FindSubmatch(out)
	if err != nil || m == nil {
		t.Fatalf("no level in %s: %v\n%s", file, err, out)
	}
	level, _ := strconv.ParseFloat(string(m[1]), 64)
	return level > -45
}

// A recording is remixed by the names of its tracks, whatever the profile that
// is active now: another order, fewer channels, or none of them.
func TestRemixUnderAnotherProfile(t *testing.T) {
	guitar := config.Channel{Name: "guitar", Sources: []string{"in:FL"}, AudioMode: "mono", Volume: 1}
	mic := config.Channel{Name: "mic", Sources: []string{"in:FR"}, AudioMode: "mono", Volume: 1}
	backing := config.Channel{Name: config.BackingTrackName, Role: "backing", AudioMode: "stereo", Volume: 1}
	profiles := map[string][]config.Channel{
		"the same":     {mic, guitar, backing},
		"other order":  {guitar, mic, backing},
		"guitar only":  {guitar},
		"backing only": {backing},
	}
	notes := map[string]string{"mic": "2500", "guitar": "440", config.BackingTrackName: "900"}
	for name, channels := range profiles {
		for muted := range notes {
			t.Run(name+", without "+muted, func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				testutil.MKV(t, filepath.Join(dir, "song.mkv"), 1,
					testutil.Track{Title: "mic", Expr: "0.3*sin(2*PI*2500*t)"},
					testutil.Track{Title: "guitar", Expr: "0.3*sin(2*PI*440*t)"},
					testutil.Track{Title: config.BackingTrackName, Expr: "0.3*sin(2*PI*900*t)|0.3*sin(2*PI*900*t)"})
				cfg := &config.Config{Channels: channels}
				cfg.Audio.SampleRate = 48000
				cfg.Output = config.OutputConfig{Directory: dir, Format: "flac"}
				volumes := map[string]float64{"mic": 1, "guitar": 1, config.BackingTrackName: 1}
				volumes[muted] = 0
				if err := New(cfg).MixWithChannelAndGlobalVolumes("song", volumes, 1.5); err != nil {
					t.Fatal(err)
				}
				for track, hertz := range notes {
					if got := hears(t, filepath.Join(dir, "song.flac"), hertz); got != (track != muted) {
						t.Errorf("%s in the mix: %v", track, got)
					}
				}
			})
		}
	}
}

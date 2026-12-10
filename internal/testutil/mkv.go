// Package testutil holds helpers shared by the tests of several packages.
package testutil

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/config"
)

// TwoSongs is an aevalsrc expression: two 15 s songs separated by 8 s of
// silence, in a 46 s recording.
const TwoSongs = "if(between(t,0,15)+between(t,23,38),0.5*sin(2*PI*220*t),0)"

// Tone is an aevalsrc expression: a constant sound.
const Tone = "0.5*sin(2*PI*440*t)"

// Track is one track of a test MKV. Expr is an aevalsrc expression, with one
// value per channel ("left|right" for stereo).
type Track struct{ Title, Expr string }

// RequireFFmpeg fails the test when FFmpeg is missing.
func RequireFFmpeg(t *testing.T) {
	t.Helper()
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Fatalf("%s is required for these tests: %v", bin, err)
		}
	}
}

// MKV writes a multitrack recording to file, as the recorder does: one FLAC
// track per channel, with its name as title.
func MKV(t *testing.T, file string, seconds float64, tracks ...Track) {
	t.Helper()
	RequireFFmpeg(t)
	args := []string{"-hide_banner", "-loglevel", "error"}
	for _, track := range tracks {
		args = append(args, "-f", "lavfi", "-i", fmt.Sprintf("aevalsrc='%s':d=%g:s=48000", track.Expr, seconds))
	}
	for i, track := range tracks {
		args = append(args, "-map", fmt.Sprint(i), fmt.Sprintf("-metadata:s:a:%d", i), "title="+track.Title)
	}
	// Sparse seek points, like a long live recording: a cut must not snap
	// back to the previous one.
	args = append(args, "-c:a", "flac", "-cluster_time_limit", "10000", "-y", file)
	if b, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatalf("building test MKV: %v\n%s", err, b)
	}
}

// BackingMKV writes dir/song.mkv, 46 s: a guitar playing all along and a
// backing track playing expr. It returns the path.
func BackingMKV(t *testing.T, dir, expr string) string {
	t.Helper()
	file := filepath.Join(dir, "song.mkv")
	MKV(t, file, 46, Track{"guitar", Tone}, Track{config.BackingTrackName, expr})
	return file
}

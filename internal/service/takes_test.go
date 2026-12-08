package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/config"
)

// makeTwoSongsMKV writes <dir>/song.mkv: track "guitar" (constant sine) and
// track "backing" with two 15 s songs separated by 8 s of silence.
func makeTwoSongsMKV(t *testing.T, dir string) string {
	t.Helper()
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Fatalf("%s is required for these tests: %v", bin, err)
		}
	}
	out := filepath.Join(dir, "song.mkv")
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "sine=f=440:d=46:sample_rate=48000",
		"-f", "lavfi", "-i", "aevalsrc='if(between(t,0,15)+between(t,23,38),0.5*sin(2*PI*220*t),0)':d=46:s=48000",
		"-map", "0", "-map", "1", "-c:a", "flac",
		"-metadata:s:a:0", "title=guitar", "-metadata:s:a:1", "title=backing",
		"-y", out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building test MKV: %v\n%s", err, b)
	}
	return out
}

func TestSplitTakesNoSoftwareChannel(t *testing.T) {
	cfg := newTestConfig(t)
	cfg.Channels = []config.Channel{{Name: "guitar", Type: "hardware"}}
	in := makeTwoSongsMKV(t, cfg.Output.Directory)
	svc := New(cfg, "", nil)

	if _, err := svc.SplitTakes("song", false); err == nil {
		t.Fatal("expected an error without a software channel")
	}
	if _, err := os.Stat(in); err != nil {
		t.Fatal("original recording should be kept")
	}
	if !strings.Contains(svc.GetLastError(), "Auto takes failed") {
		t.Fatalf("last error = %q, want it to mention Auto takes failed", svc.GetLastError())
	}
}

func TestSplitTakesReturnsSongNames(t *testing.T) {
	cfg := newTestConfig(t)
	cfg.Channels = []config.Channel{
		{Name: "guitar", Type: "hardware"},
		{Name: "backing", Type: "software"},
	}
	makeTwoSongsMKV(t, cfg.Output.Directory)
	svc := New(cfg, "", nil)

	got, err := svc.SplitTakes("song", false)
	if err != nil {
		t.Fatalf("SplitTakes: %v", err)
	}
	if strings.Join(got, ",") != "song-take01,song-take02" {
		t.Fatalf("takes = %v, want [song-take01 song-take02]", got)
	}
}

// A name whose full recording was split away still has takes on disk: it must
// not be handed out again, or the next split fails on <name>-take01.mkv.
func TestUniqueSongNameSkipsNamesWithTakes(t *testing.T) {
	cfg := newTestConfig(t)
	jcs := New(cfg, "", nil).(*JamCaptureService)
	if err := os.WriteFile(filepath.Join(cfg.Output.Directory, "jam-take01.mkv"), []byte("take"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := jcs.uniqueSongName("jam"); got != "jam_take2" {
		t.Fatalf("uniqueSongName(jam) = %q, want jam_take2", got)
	}
}

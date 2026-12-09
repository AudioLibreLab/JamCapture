package takes

import (
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Backing patterns for makeMKV (aevalsrc expressions over 46 s).
const (
	twoSongsBacking = "if(between(t,0,15)+between(t,23,38),0.5*sin(2*PI*220*t),0)"
	constantBacking = "0.5*sin(2*PI*220*t)"
)

func requireFFmpeg(t *testing.T) {
	t.Helper()
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Fatalf("%s is required for these tests: %v", bin, err)
		}
	}
}

// makeMKV writes dir/song.mkv: track 0 "guitar" (constant sine), track 1
// "backingtrack" (the given aevalsrc expression), 46 s, FLAC.
func makeMKV(t *testing.T, dir, backing string) string {
	t.Helper()
	out := filepath.Join(dir, "song.mkv")
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "sine=f=440:d=46:sample_rate=48000",
		"-f", "lavfi", "-i", "aevalsrc='"+backing+"':d=46:s=48000",
		"-map", "0", "-map", "1", "-c:a", "flac",
		"-metadata:s:a:0", "title=guitar", "-metadata:s:a:1", "title=backingtrack",
		// Sparse seek points, like a long live recording: a cut must not
		// snap back to the previous one.
		"-cluster_time_limit", "10000",
		"-y", out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building test MKV: %v\n%s", err, b)
	}
	return out
}

func probe(t *testing.T, file string, args ...string) string {
	t.Helper()
	full := append([]string{"-v", "error"}, args...)
	b, err := exec.Command("ffprobe", append(full, file)...).Output()
	if err != nil {
		t.Fatalf("ffprobe %s: %v", file, err)
	}
	return strings.TrimSpace(string(b))
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestSplitTwoTakes(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	in := makeMKV(t, dir, twoSongsBacking)

	got, err := Split(in, []int{1}, false)
	if err != nil {
		t.Fatalf("Split: %v", err)
	}
	want := []string{filepath.Join(dir, "song-take01.mkv"), filepath.Join(dir, "song-take02.mkv")}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("takes = %v, want %v", got, want)
	}
	if exists(in) {
		t.Fatal("original recording should be removed")
	}
	for _, f := range got {
		titles := probe(t, f, "-show_entries", "stream_tags=title", "-of", "csv=p=0")
		if titles != "guitar\nbackingtrack" {
			t.Fatalf("%s titles = %q, want guitar,backingtrack", f, titles)
		}
	}
	d, _ := strconv.ParseFloat(probe(t, got[0], "-show_entries", "format=duration", "-of", "csv=p=0"), 64)
	if math.Abs(d-20) > 0.5 {
		t.Fatalf("take01 duration = %.2f s, want 20 ± 0.5", d)
	}
}

func TestSplitTakeStartIsAccurate(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	in := makeMKV(t, dir, twoSongsBacking)

	got, err := Split(in, []int{1}, false)
	if err != nil {
		t.Fatalf("Split: %v", err)
	}
	// Second song plays 23–38 s: take 21 → 43 s.
	d, _ := strconv.ParseFloat(probe(t, got[1], "-show_entries", "format=duration", "-of", "csv=p=0"), 64)
	if math.Abs(d-22) > 0.5 {
		t.Fatalf("take02 duration = %.2f s, want 22 ± 0.5", d)
	}
}

func TestSplitKeepOriginal(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	in := makeMKV(t, dir, twoSongsBacking)

	got, err := Split(in, []int{1}, true)
	if err != nil {
		t.Fatalf("Split: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("takes = %v, want 2", got)
	}
	if !exists(in) {
		t.Fatal("original recording should be kept")
	}
}

func TestSplitNoBackingTracks(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	in := makeMKV(t, dir, twoSongsBacking)

	if _, err := Split(in, nil, false); err == nil {
		t.Fatal("expected an error without backing tracks")
	}
	if !exists(in) {
		t.Fatal("original recording should be kept")
	}
	if exists(filepath.Join(dir, "song-take01.mkv")) {
		t.Fatal("no take should be written")
	}
}

func TestSplitExistingTakeNotOverwritten(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	in := makeMKV(t, dir, twoSongsBacking)
	existing := filepath.Join(dir, "song-take01.mkv")
	if err := os.WriteFile(existing, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Split(in, []int{1}, false); err == nil {
		t.Fatal("expected an error when a take file already exists")
	}
	if !exists(in) {
		t.Fatal("original recording should be kept")
	}
	if b, _ := os.ReadFile(existing); string(b) != "keep me" {
		t.Fatal("existing take file was overwritten")
	}
	if exists(filepath.Join(dir, "song-take02.mkv")) {
		t.Fatal("no take should be written")
	}
}

func TestSplitSingleTakeKeepsOriginal(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	in := makeMKV(t, dir, constantBacking)

	got, err := Split(in, []int{1}, false)
	if err != nil {
		t.Fatalf("Split: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("takes = %v, want none", got)
	}
	if !exists(in) {
		t.Fatal("original recording should be kept")
	}
}

// Two backing channels, only one playing, quietly but above the -40 dB
// threshold: amix must not lower it (by 1/N) under the threshold and lose the takes.
func TestSplitQuietBackingWithSilentSecondChannel(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	in := filepath.Join(dir, "song.mkv")
	quiet := "if(between(t,0,15)+between(t,23,38),0.014*sin(2*PI*220*t),0)" // ~ -37 dB peak
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "sine=f=440:d=46:sample_rate=48000",
		"-f", "lavfi", "-i", "aevalsrc='"+quiet+"':d=46:s=48000",
		"-f", "lavfi", "-i", "anullsrc=r=48000:cl=mono:d=46",
		"-map", "0", "-map", "1", "-map", "2", "-c:a", "flac",
		"-y", in)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building test MKV: %v\n%s", err, b)
	}

	got, err := Split(in, []int{1, 2}, false)
	if err != nil {
		t.Fatalf("Split: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("takes = %v, want 2", got)
	}
}

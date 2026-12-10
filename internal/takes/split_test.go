package takes

import (
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/testutil"
)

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
	dir := t.TempDir()
	in := testutil.BackingMKV(t, dir, testutil.TwoSongs)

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
	dir := t.TempDir()
	in := testutil.BackingMKV(t, dir, testutil.TwoSongs)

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
	dir := t.TempDir()
	in := testutil.BackingMKV(t, dir, testutil.TwoSongs)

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
	dir := t.TempDir()
	in := testutil.BackingMKV(t, dir, testutil.TwoSongs)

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
	dir := t.TempDir()
	in := testutil.BackingMKV(t, dir, testutil.TwoSongs)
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
	dir := t.TempDir()
	in := testutil.BackingMKV(t, dir, testutil.Tone)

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
	dir := t.TempDir()
	in := filepath.Join(dir, "song.mkv")
	quiet := "if(between(t,0,15)+between(t,23,38),0.014*sin(2*PI*220*t),0)" // ~ -37 dB peak
	testutil.MKV(t, in, 46, testutil.Track{Title: "guitar", Expr: testutil.Tone},
		testutil.Track{Title: "backing", Expr: quiet}, testutil.Track{Title: "silent", Expr: "0"})

	got, err := Split(in, []int{1, 2}, false)
	if err != nil {
		t.Fatalf("Split: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("takes = %v, want 2", got)
	}
}

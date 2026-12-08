package takes

import (
	"math"
	"testing"
)

const eps = 1e-9

func near(a, b float64) bool { return math.Abs(a-b) < eps }

func assertIntervals(t *testing.T, got, want []Interval) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d takes %v, want %d %v", len(got), got, len(want), want)
	}
	for i := range want {
		if !near(got[i].Start, want[i].Start) || !near(got[i].End, want[i].End) {
			t.Fatalf("take %d: got %v, want %v (all: %v)", i, got[i], want[i], got)
		}
	}
}

const twoSongsOutput = `  Duration: 00:01:05.50, start: 0.000000, bitrate: 1411 kb/s
[silencedetect @ 0x1] silence_start: 0
[silencedetect @ 0x1] silence_end: 6.2 | silence_duration: 6.2
[silencedetect @ 0x1] silence_start: 30.5
[silencedetect @ 0x1] silence_end: 40 | silence_duration: 9.5
[silencedetect @ 0x1] silence_start: 60.1`

var twoSongsSilences = []Silence{{0, 6.2}, {30.5, 40}, {60.1, -1}}

func TestParseSilenceDetect(t *testing.T) {
	s, d, err := ParseSilenceDetect(twoSongsOutput)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !near(d, 65.5) {
		t.Fatalf("duration = %v, want 65.5", d)
	}
	if len(s) != len(twoSongsSilences) {
		t.Fatalf("silences = %v, want %v", s, twoSongsSilences)
	}
	for i, w := range twoSongsSilences {
		if !near(s[i].Start, w.Start) || !near(s[i].End, w.End) {
			t.Fatalf("silence %d = %v, want %v", i, s[i], w)
		}
	}
}

func TestParseSilenceDetectNoDuration(t *testing.T) {
	if _, _, err := ParseSilenceDetect("[silencedetect @ 0x1] silence_start: 0"); err == nil {
		t.Fatal("expected an error when Duration is missing")
	}
}

func TestComputeTakesTwoSongs(t *testing.T) {
	assertIntervals(t, ComputeTakes(twoSongsSilences, 65.5), []Interval{{4.2, 35.5}, {38, 65.1}})
}

func TestComputeTakesNoSilence(t *testing.T) {
	assertIntervals(t, ComputeTakes(nil, 120), []Interval{{0, 120}})
}

func TestComputeTakesSoundUntilEOF(t *testing.T) {
	assertIntervals(t, ComputeTakes([]Silence{{0, 5}}, 50), []Interval{{3, 50}})
}

func TestComputeTakesDropsShort(t *testing.T) {
	assertIntervals(t, ComputeTakes([]Silence{{0, 20}, {28, 90}}, 95), nil)
}

func TestComputeTakesKeepsExactlyMin(t *testing.T) {
	assertIntervals(t, ComputeTakes([]Silence{{0, 5}, {15, -1}}, 40), []Interval{{3, 20}})
}

func TestComputeTakesAllSilence(t *testing.T) {
	assertIntervals(t, ComputeTakes([]Silence{{0, -1}}, 30), nil)
}
